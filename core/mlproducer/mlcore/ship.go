package mlcore

// ship.go — the ML-lane shipper (spec §6; ml-producer-01MLPRD01 WP03).
// Drains the durable outbox (mlstore) to Fleet's OTLP logs endpoint
// (kenaz-fleet docs/contract-harness-ml.md, "Ingest (phase 2C)").
//
// Encoding: OTLP **protobuf**, not JSON. Fleet's receiver decodes an
// `application/json` body with encoding/json straight into the generated
// proto structs (service/telemetry/receiver.go unmarshalOTLP), which
// matches neither the OTLP JSON field names nor the AnyValue oneof: a
// standard OTLP-JSON request decodes to ZERO resource logs and Fleet
// answers 200 with nothing routed to the ML lane. The contract allows
// "protobuf or JSON"; protobuf is the only one that arrives today. The
// spec's "body as string-encoded JSON" is kept: each record's body is the
// JSON object as an AnyValue string.
//
// Loop shape mirrors core/fleet/audit_archive.go (Start idempotent, Stop
// terminal, wake channel, 30 s → 15 m backoff, Retry-After honoured), plus
// Pause (restartable: sign-out, node_removed, org pause) and the 413 split
// audit_archive does not have (spec §12 A-8).
//
// Never logs a record body, a row id or an attribute value.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1 "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

// Wire constants.
const (
	// OTLPLogsPath is Fleet's OTLP logs route.
	OTLPLogsPath = "/otlp/v1/logs"
	// OTLPContentType is the request encoding (see the file comment).
	OTLPContentType = "application/x-protobuf"
	// ServiceName is the harness's service.name resource attribute (the
	// default for ShipperConfig.ServiceName / EncodeOptions.ServiceName).
	ServiceName = "kenaz-harness"
	// ScopeName is the harness's instrumentation scope name for every
	// record (the default for ShipperConfig.ScopeName /
	// EncodeOptions.ScopeName).
	ScopeName = "kenaz-harness/mlproducer"
)

// Batch caps (spec §6; Fleet's are 500 ML records, 256 KiB JSON / 1 MiB
// protobuf, 64 KiB per record body).
const (
	MaxBatchRecords = 500
	MaxBatchBytes   = 200 << 10
	MaxRecordBytes  = 64 << 10
)

// Cadence defaults.
const (
	DefaultShipInterval = 30 * time.Second
	DefaultWakePending  = 100
	defaultPollEvery    = 5 * time.Second
	shipBackoffBase     = 30 * time.Second
	shipBackoffMax      = 15 * time.Minute
	// maxRetryAfter bounds a Retry-After (the daily cap's runs to UTC
	// midnight; nothing legitimate is longer than a day).
	maxRetryAfter   = 24 * time.Hour
	reEnrollTimeout = 60 * time.Second
)

// Fleet ML-lane error codes (contract "Responses").
const (
	CodeMLNotEffective    = "ml_not_effective"
	CodeMLNodeNotEnrolled = "ml_node_not_enrolled"
	CodeUnsupportedSchema = "unsupported_schema_version"
	CodeMLInvalidTable    = "ml_invalid_table"
	CodeMLBatchTooLarge   = "ml_batch_too_large"
	codeOrgPaused         = "org_paused"
)

// ShipStatus.Rejections keys the shipper adds on its own.
const (
	// RejectionRecordTooLarge: a single record Fleet refused with 413.
	RejectionRecordTooLarge = "record_too_large"
	// RejectionLocalOversize: a record over MaxRecordBytes, dropped unsent.
	RejectionLocalOversize = "local_record_too_large"
	// RejectionAIUsageWithheld counts Rev2Kinds records dropped unsent
	// because the decision they would ship under lacks AIUsageAllowed.
	RejectionAIUsageWithheld = "local_ai_usage_withheld"
)

// StopUpdateHarness is the stop reason for a batch Fleet refuses as
// unsupported_schema_version / ml_invalid_table: a newer harness is
// needed; nothing more is sent by this process. It is the default for
// ShipperConfig.UpdateHint; the status stop reason is
// "<UpdateHint> (<code>)".
const StopUpdateHarness = "update the harness"

// CodeRecordAttrsInvalid is the local code in StopRecordAttrsInvalid.
const CodeRecordAttrsInvalid = "record_attrs_invalid"

// StopRecordAttrsInvalid is the stop reason when the RecordAttrs hook
// emits an attribute outside AllowedRecordAttrKeys or a bad value: the
// producer is misconfigured, so the Shipper latches (nothing more is sent
// by this Shipper) rather than retry the same batch forever.
const StopRecordAttrsInvalid = "record attributes rejected (" + CodeRecordAttrsInvalid + ")"

// ErrOrgPaused is what a Poster returns (wrapped) for a 403 org_paused —
// fleet.Client converts that refusal into an error before the body is
// seen. A hold, not a withdrawal.
var ErrOrgPaused = errors.New("mlproducer: fleet org paused")

// PostResult is one HTTP answer to a batch.
type PostResult struct {
	Status     int
	RetryAfter string
	Body       []byte
}

// Poster sends one encoded batch (protobuf, OTLPContentType) to
// OTLPLogsPath. core/rpc implements it over fleet.Client.Post, which
// refreshes the token once on 401 and retries 5xx internally (so a 503
// usually arrives as an error, without its Retry-After).
type Poster interface {
	PostLogs(ctx context.Context, body []byte) (PostResult, error)
}

// ShipGate is the gate surface the shipper needs; *ConsentGate has it.
type ShipGate interface {
	Shipping(ctx context.Context) Decision
	NotEffective(ctx context.Context)
}

// ShipperConfig wires a Shipper.
type ShipperConfig struct {
	Store  *mlstore.Store
	Poster Poster
	Gate   ShipGate
	// ReEnroll re-registers the node after 403 ml_node_not_enrolled
	// (core/rpc: settings.API.FleetRefreshIdentity). nil = hold until
	// the enrolment generation changes on its own (a sign-in).
	ReEnroll func(ctx context.Context) error
	// EnrollGen is a counter core/rpc bumps whenever enrolment may have
	// changed (session reset, a successful re-enroll). A batch refused
	// ml_node_not_enrolled is not resent until it moves. nil = never
	// resend in this process.
	EnrollGen func() uint64
	// Interval is the idle ship cadence. 0 = 30 s.
	Interval time.Duration
	// WakePending ships early once this many records are pending. 0 = 100.
	WakePending int
	// PollEvery is how often an idle loop checks the pending count. 0 = 5 s.
	PollEvery time.Duration
	// BackoffBase / BackoffMax: the error ladder. 0 = 30 s / 15 m.
	BackoffBase time.Duration
	BackoffMax  time.Duration
	// Now is the clock. nil = time.Now.
	Now func() time.Time

	// Producer identity (see EncodeOptions). Empty = the harness's values:
	// ProducerSource, ServiceName, ScopeName.
	Source      string
	ServiceName string
	ScopeName   string
	// UpdateHint begins the stop reason when Fleet refuses a batch as
	// unsupported_schema_version / ml_invalid_table ("<hint> (<code>)").
	// Empty = StopUpdateHarness.
	UpdateHint string
	// RecordAttrs adds per-record log attributes (see
	// EncodeOptions.RecordAttrs). nil = none.
	RecordAttrs func(rec mlstore.Record) []RecordAttr
}

// encodeOptions is the identity half of the config.
func (c ShipperConfig) encodeOptions() EncodeOptions {
	return EncodeOptions{Source: c.Source, ServiceName: c.ServiceName, ScopeName: c.ScopeName, RecordAttrs: c.RecordAttrs}
}

// ShipStatus is the shipper's health (Settings → Sync → Cloud ML).
type ShipStatus struct {
	Running     bool
	LastBatchAt time.Time
	Batches     int64
	Accepted    int64
	Duplicates  int64
	Rejected    int64
	// Rejections counts rejected records by Fleet's reason, plus
	// local_record_too_large for records over MaxRecordBytes that were
	// dropped without being sent.
	Rejections map[string]int64
	// StopReason is why nothing is being shipped ("" = shipping or idle).
	StopReason string
}

// Shipper drains the outbox. Safe for concurrent use.
type Shipper struct {
	cfg ShipperConfig

	// shipMu serialises cycles (the loop and ShipNow).
	shipMu     sync.Mutex
	enrollHold *uint64 // gen at the ml_node_not_enrolled refusal; guarded by shipMu

	reEnrolling atomic.Bool
	latched     atomic.Bool
	running     atomic.Bool
	wake        chan struct{}

	lifeMu  sync.Mutex
	stopped bool
	cancel  context.CancelFunc
	done    chan struct{}

	stMu sync.Mutex
	st   ShipStatus

	// testBeforePostCheck runs just before the purge-generation re-check
	// that precedes every PostLogs (tests only: a deterministic seam for
	// a purge landing between ReadBatch and the send). nil in production.
	testBeforePostCheck func()
}

// NewShipper returns a stopped shipper; Start runs it.
func NewShipper(cfg ShipperConfig) *Shipper {
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultShipInterval
	}
	if cfg.WakePending <= 0 {
		cfg.WakePending = DefaultWakePending
	}
	if cfg.PollEvery <= 0 {
		cfg.PollEvery = defaultPollEvery
	}
	if cfg.BackoffBase <= 0 {
		cfg.BackoffBase = shipBackoffBase
	}
	if cfg.BackoffMax <= 0 {
		cfg.BackoffMax = shipBackoffMax
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.UpdateHint == "" {
		cfg.UpdateHint = StopUpdateHarness
	}
	return &Shipper{cfg: cfg, wake: make(chan struct{}, 1), st: ShipStatus{Rejections: map[string]int64{}}}
}

// ---- lifecycle ----

// Start runs the loop on ctx. Idempotent; a no-op after Stop or after a
// permanent refusal (StopUpdateHarness). Restartable after Pause.
func (s *Shipper) Start(ctx context.Context) {
	if s == nil {
		return
	}
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()
	if s.stopped || s.latched.Load() || s.cancel != nil {
		return
	}
	lctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.cancel, s.done = cancel, done
	s.running.Store(true)
	go func() {
		defer close(done)
		defer s.running.Store(false)
		s.loop(lctx)
	}()
}

// Pause stops the loop and waits for it; Start may run it again. reason
// becomes the status stop reason ("" leaves it). Must not be called from
// the shipper's own goroutine (gate OnChange runs there: core/rpc hands it
// to a goroutine).
func (s *Shipper) Pause(reason string) {
	if s == nil {
		return
	}
	s.halt()
	if reason != "" {
		s.setStop(reason)
	}
}

// Stop ends the loop for good and waits for it.
func (s *Shipper) Stop() {
	if s == nil {
		return
	}
	s.lifeMu.Lock()
	s.stopped = true
	s.lifeMu.Unlock()
	s.halt()
}

func (s *Shipper) halt() {
	s.lifeMu.Lock()
	cancel, done := s.cancel, s.done
	s.cancel, s.done = nil, nil
	s.lifeMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Running reports whether the loop goroutine is alive.
func (s *Shipper) Running() bool { return s != nil && s.running.Load() }

// Nudge wakes an idle loop now.
func (s *Shipper) Nudge() {
	if s == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// ShipOutcome is what one ShipOnce attempt did.
type ShipOutcome struct {
	// Progressed: a batch settled (shipped or dropped), or the outbox was
	// purged mid-cycle and the batch was dropped unsent; more may be
	// pending.
	Progressed bool
	// Empty: nothing was pending.
	Empty bool
	// Held: the gate is closed, the config is incomplete, or an
	// enrolment hold is in place.
	Held bool
	// Backoff: an error; the loop would wait on its backoff ladder.
	Backoff bool
	// Wait is a Retry-After Fleet asked for (0 = none).
	Wait time.Duration
	// Latched: a permanent refusal; nothing more ships from this Shipper.
	Latched bool
	// StopReason is the status stop reason when Latched (for example
	// StopRecordAttrsInvalid, or "<UpdateHint> (<code>)"); "" otherwise.
	StopReason string
}

// ShipOnce ships at most one batch now and reports what happened — for a
// short-lived producer (a hook process) that cannot run the loop. Safe to
// call with the loop stopped.
func (s *Shipper) ShipOnce(ctx context.Context) ShipOutcome {
	if s == nil {
		return ShipOutcome{Held: true}
	}
	r := s.cycle(ctx)
	out := ShipOutcome{Progressed: r.progressed, Empty: r.empty, Held: r.held,
		Backoff: r.backoff, Wait: r.wait, Latched: r.latched}
	if r.latched {
		out.StopReason = s.Status().StopReason
	}
	return out
}

// ShipNow ships until the outbox is empty, the gate closes, a batch fails
// or ctx ends — the shutdown drain (bounded by ctx). Safe to call with the
// loop stopped.
func (s *Shipper) ShipNow(ctx context.Context) error {
	if s == nil {
		return nil
	}
	for ctx.Err() == nil {
		if r := s.cycle(ctx); !r.progressed {
			return nil
		}
	}
	return ctx.Err()
}

// Status returns a copy of the shipping status. Cheap; never blocks on
// I/O (the settings panel reads it on every render).
func (s *Shipper) Status() ShipStatus {
	if s == nil {
		return ShipStatus{}
	}
	s.stMu.Lock()
	defer s.stMu.Unlock()
	out := s.st
	out.Rejections = make(map[string]int64, len(s.st.Rejections))
	for k, v := range s.st.Rejections {
		out.Rejections[k] = v
	}
	out.Running = s.running.Load()
	return out
}

func (s *Shipper) setStop(reason string) {
	s.stMu.Lock()
	changed := s.st.StopReason != reason
	s.st.StopReason = reason
	s.stMu.Unlock()
	if changed && reason != "" {
		log().Info("mlproducer.ship.stopped", "reason", reason)
	}
}

// ---- loop ----

type cycleResult struct {
	progressed bool          // a batch settled (or was dropped by a purge); more may be pending
	empty      bool          // nothing pending: idle, waking early on a pile-up
	held       bool          // gate closed / enrolment hold: idle
	backoff    bool          // an error: next backoff tier
	wait       time.Duration // a Retry-After
	latched    bool          // permanent stop
}

func (s *Shipper) loop(ctx context.Context) {
	backoff := s.cfg.BackoffBase
	for {
		r := s.cycle(ctx)
		if ctx.Err() != nil || r.latched {
			return
		}
		var wait time.Duration
		pollPending := false
		switch {
		case r.progressed:
			backoff = s.cfg.BackoffBase
			continue
		case r.wait > 0:
			wait = r.wait
		case r.backoff:
			wait = backoff
			if backoff < s.cfg.BackoffMax {
				backoff *= 2
				if backoff > s.cfg.BackoffMax {
					backoff = s.cfg.BackoffMax
				}
			}
		default:
			backoff = s.cfg.BackoffBase
			wait = s.cfg.Interval
			pollPending = r.empty
		}
		if !s.sleep(ctx, wait, pollPending) {
			return
		}
	}
}

// sleep waits d, a Nudge, or (pollPending) a pending count reaching
// WakePending. false = ctx ended.
func (s *Shipper) sleep(ctx context.Context, d time.Duration, pollPending bool) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	var poll <-chan time.Time
	if pollPending && s.cfg.Store != nil {
		pt := time.NewTicker(s.cfg.PollEvery)
		defer pt.Stop()
		poll = pt.C
	}
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		case <-s.wake:
			return true
		case <-poll:
			if n, err := s.cfg.Store.Pending(ctx); err == nil && n >= s.cfg.WakePending {
				return true
			}
		}
	}
}

// cycle ships at most one batch.
func (s *Shipper) cycle(ctx context.Context) cycleResult {
	s.shipMu.Lock()
	defer s.shipMu.Unlock()
	if s.latched.Load() {
		return cycleResult{latched: true}
	}
	if s.cfg.Store == nil || s.cfg.Poster == nil || s.cfg.Gate == nil {
		return cycleResult{held: true}
	}
	pending, err := s.cfg.Store.Pending(ctx)
	if err != nil {
		log().Warn("mlproducer.ship.pending_failed", "err", err.Error())
		return cycleResult{backoff: true}
	}
	if pending == 0 {
		return cycleResult{empty: true}
	}
	if s.enrollHold != nil {
		if s.cfg.EnrollGen == nil || s.cfg.EnrollGen() == *s.enrollHold {
			return cycleResult{held: true}
		}
		s.enrollHold = nil // enrolment changed: the batch may go again
	}
	d := s.cfg.Gate.Shipping(ctx)
	if !d.Open {
		s.setStop(d.Reason)
		return cycleResult{held: true}
	}
	// The purge generation, captured before the rows are read and
	// re-checked before every send (ship): a purge that lands in between
	// (a background gate read seeing a new exclusions version, a
	// withdrawal, a session reset) drops the batch unsent.
	gen := s.cfg.Store.PurgeGen()
	if gen%2 == 1 {
		// A purge is running: read again once it has ended.
		return cycleResult{progressed: true}
	}
	recs, err := s.cfg.Store.ReadBatch(ctx, 0, MaxBatchRecords)
	if err != nil {
		log().Warn("mlproducer.ship.read_failed", "err", err.Error())
		return cycleResult{backoff: true}
	}
	if len(recs) == 0 {
		return cycleResult{empty: true}
	}
	return s.ship(ctx, d, recs, gen)
}

// ship sends the longest prefix of recs that fits the caps, splitting on
// 413, and settles the outbox on a 2xx.
//
// gen is the outbox purge generation captured before recs were read. It is
// re-checked immediately before every PostLogs, including each 413 split;
// a change drops the batch without sending, settling or counting anything
// and ends the cycle (progressed, so the loop re-reads the purged outbox
// at once). Residual window, accepted: a purge that starts after that
// check, while the one request is in flight, does not stop it. Closing it
// would mean Purge waiting for the POST (an RWMutex held across network
// I/O); that would stall the gate's serialised Refresh for the length of
// a Fleet request with retries, and a session reset fired from inside the
// POST's own token refresh could deadlock on it. At most one batch
// (MaxBatchRecords) is exposed, and only when the purge lands during its
// send.
func (s *Shipper) ship(ctx context.Context, d Decision, recs []mlstore.Record, gen uint64) cycleResult {
	n := len(recs)
	for {
		window := recs[:n]
		last := window[n-1].Seq
		send, oversize, withheld := prepareBatch(window, d.AIUsageAllowed)
		if len(send) == 0 {
			// Every record in the window is over the per-record cap or a
			// withheld Rev2Kinds event: drop them (they can never be sent)
			// and move on.
			if err := s.settle(ctx, last); err != nil {
				return cycleResult{backoff: true}
			}
			s.countLocal(oversize, withheld)
			return cycleResult{progressed: true}
		}
		body, err := EncodeBatchWith(d.ResourceOrgID, d.NodeID, send, s.cfg.encodeOptions())
		if errors.Is(err, ErrRecordAttrNotAllowed) {
			// The producer's RecordAttrs hook is wrong, and it would be
			// wrong on every retry: latch with a visible reason instead of
			// a silent backoff loop. Nothing is sent or settled.
			s.latched.Store(true)
			s.setStop(StopRecordAttrsInvalid)
			return cycleResult{latched: true}
		}
		if err != nil {
			log().Warn("mlproducer.ship.encode_failed", "err", err.Error())
			return cycleResult{backoff: true}
		}
		if len(body) > MaxBatchBytes && n > 1 {
			n /= 2
			continue
		}
		if s.testBeforePostCheck != nil {
			s.testBeforePostCheck()
		}
		if s.cfg.Store.PurgeGen() != gen {
			log().Info("mlproducer.ship.purged_mid_cycle", "records", len(send))
			return cycleResult{progressed: true}
		}
		res, err := s.cfg.Poster.PostLogs(ctx, body)
		if err != nil {
			if errors.Is(err, ErrOrgPaused) {
				s.setStop(ReasonOrgPaused)
			} else if ctx.Err() == nil {
				log().Warn("mlproducer.ship.post_failed", "err", err.Error(), "records", len(send))
			}
			return cycleResult{backoff: true}
		}
		code := errorCode(res.Body)
		switch {
		case res.Status >= 200 && res.Status < 300:
			if err := s.settle(ctx, last); err != nil {
				return cycleResult{backoff: true}
			}
			s.countLocal(oversize, withheld)
			acc, dup, rej := s.countAccepted(res.Body, len(send))
			// One summary line per shipped batch: counts and sizes only —
			// never record content, ids or paths.
			log().Info("mlproducer.ship.batch",
				"sent", len(send),
				"accepted", acc,
				"duplicates", dup,
				"rejected", rej,
				"dropped_local", oversize+withheld,
				"bytes", len(body),
			)
			s.setStop("")
			return cycleResult{progressed: true}

		case res.Status == http.StatusForbidden && code == CodeMLNotEffective:
			// THE stop signal: purge (inside the gate), re-read later.
			s.cfg.Gate.NotEffective(ctx)
			s.setStop(ReasonNotEffective)
			return cycleResult{held: true}

		case res.Status == http.StatusForbidden && code == CodeMLNodeNotEnrolled:
			gen := uint64(0)
			if s.cfg.EnrollGen != nil {
				gen = s.cfg.EnrollGen()
			}
			s.enrollHold = &gen
			s.setStop(CodeMLNodeNotEnrolled)
			s.triggerReEnroll()
			return cycleResult{held: true}

		case res.Status == http.StatusForbidden && code == codeOrgPaused:
			s.setStop(ReasonOrgPaused)
			return cycleResult{backoff: true}

		case res.Status == http.StatusBadRequest && (code == CodeUnsupportedSchema || code == CodeMLInvalidTable):
			s.latched.Store(true)
			s.setStop(s.cfg.UpdateHint + " (" + code + ")")
			return cycleResult{latched: true}

		case res.Status == http.StatusRequestEntityTooLarge:
			if n > 1 {
				n /= 2
				continue
			}
			// One record Fleet will not take: drop it rather than wedge.
			if err := s.settle(ctx, last); err != nil {
				return cycleResult{backoff: true}
			}
			s.countLocal(oversize, withheld)
			s.countRejected(RejectionRecordTooLarge, 1)
			return cycleResult{progressed: true}

		case res.Status == http.StatusTooManyRequests || res.Status == http.StatusServiceUnavailable:
			if w, ok := parseRetryAfter(res.RetryAfter, s.cfg.Now()); ok && w > 0 {
				return cycleResult{wait: w}
			}
			return cycleResult{backoff: true}

		default:
			log().Warn("mlproducer.ship.refused", "status", res.Status, "code", code, "records", len(send))
			return cycleResult{backoff: true}
		}
	}
}

func (s *Shipper) settle(ctx context.Context, last int64) error {
	if _, err := s.cfg.Store.DeleteThrough(ctx, last); err != nil {
		log().Warn("mlproducer.ship.settle_failed", "err", err.Error())
		return err
	}
	return nil
}

func (s *Shipper) triggerReEnroll() {
	if s.cfg.ReEnroll == nil || !s.reEnrolling.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.reEnrolling.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), reEnrollTimeout)
		defer cancel()
		if err := s.cfg.ReEnroll(ctx); err != nil {
			log().Warn("mlproducer.ship.reenroll_failed", "err", err.Error())
			return
		}
		s.Nudge()
	}()
}

// ---- status counters ----

// ingestResponse is Fleet's 2xx body (contract "Responses").
type ingestResponse struct {
	Accepted int `json:"accepted"`
	ML       *struct {
		Accepted   int            `json:"accepted"`
		Duplicates int            `json:"duplicates"`
		Rejected   int            `json:"rejected"`
		Rejections map[string]int `json:"rejections"`
	} `json:"ml"`
}

// countAccepted folds a 2xx body into the status counters and returns this
// batch's accepted / duplicate / rejected counts (for the batch log line).
func (s *Shipper) countAccepted(body []byte, sent int) (accepted, duplicates, rejected int) {
	var r ingestResponse
	_ = json.Unmarshal(body, &r)
	s.stMu.Lock()
	defer s.stMu.Unlock()
	s.st.Batches++
	s.st.LastBatchAt = s.cfg.Now()
	if r.ML == nil {
		// A 2xx without the ML block: Fleet routed nothing to the lane.
		// Count it so the panel does not report success it did not see.
		s.st.Rejected += int64(sent)
		s.st.Rejections["no_ml_result"] += int64(sent)
		return 0, 0, sent
	}
	s.st.Accepted += int64(r.ML.Accepted)
	s.st.Duplicates += int64(r.ML.Duplicates)
	s.st.Rejected += int64(r.ML.Rejected)
	for reason, n := range r.ML.Rejections {
		s.st.Rejections[reason] += int64(n)
	}
	return r.ML.Accepted, r.ML.Duplicates, r.ML.Rejected
}

func (s *Shipper) countRejected(reason string, n int) {
	s.stMu.Lock()
	s.st.Rejected += int64(n)
	s.st.Rejections[reason] += int64(n)
	s.stMu.Unlock()
}

func (s *Shipper) countLocal(oversize, withheld int) {
	if oversize > 0 {
		s.countRejected(RejectionLocalOversize, oversize)
	}
	if withheld > 0 {
		s.countRejected(RejectionAIUsageWithheld, withheld)
	}
}

// ---- batch construction ----

// prepareBatch drops records over MaxRecordBytes (never sent), drops
// Rev2Kinds events when aiUsage is false (the AI-usage instruction was
// withdrawn, or never given, between record and ship: they settle with
// the batch and are never sent), and coalesces task upserts to the newest
// per row id (task upserts are separate outbox rows; Fleet ignores an
// update older than the stored last_active anyway). Order is by seq.
func prepareBatch(window []mlstore.Record, aiUsage bool) (send []mlstore.Record, oversize, withheld int) {
	newestTask := map[string]int64{}
	for _, r := range window {
		if r.Table == mlstore.TableTasks {
			newestTask[r.RowID] = r.Seq
		}
	}
	for _, r := range window {
		if len(r.Body) > MaxRecordBytes {
			oversize++
			continue
		}
		if r.Table == mlstore.TableTasks && newestTask[r.RowID] != r.Seq {
			continue
		}
		if !aiUsage && r.Table == mlstore.TableEvents && IsRev2Kind(eventKind(r.Body)) {
			withheld++
			continue
		}
		send = append(send, r)
	}
	return send, oversize, withheld
}

// eventKind reads an event body's kind ("" when unreadable).
func eventKind(body []byte) string {
	var ev struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(body, &ev) != nil {
		return ""
	}
	return ev.Kind
}

func strKV(k, v string) *commonv1.KeyValue {
	return &commonv1.KeyValue{Key: k, Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: v}}}
}

// RecordAttr is one extra string log attribute on a record.
type RecordAttr struct {
	Key   string
	Value string
}

// EncodeOptions is the producer identity a batch is encoded under. Every
// empty field takes the harness's value, so the zero EncodeOptions
// encodes exactly what the harness ships.
type EncodeOptions struct {
	// Source is kameas.ml.source on every record. "" = ProducerSource.
	Source string
	// ServiceName is the service.name resource attribute. "" = ServiceName.
	ServiceName string
	// ScopeName is the instrumentation scope name. "" = ScopeName.
	ScopeName string
	// RecordAttrs, when set, returns extra log attributes for one record
	// (kameas.ml.host when one batch mixes hosts). They are appended after
	// the encoder's own attributes. It must derive them from the stored
	// record. The keys are a CLOSED allowlist (AllowedRecordAttrKeys),
	// each with a value rule: any other key, a value that breaks its
	// rule, or a key repeated within one record makes EncodeBatchWith
	// return ErrRecordAttrNotAllowed, and the batch is not sent (the
	// Shipper latches with StopRecordAttrsInvalid).
	RecordAttrs func(rec mlstore.Record) []RecordAttr
}

// RecordAttrHost is the one per-record attribute a producer may add: the
// agent host a record came from (for example "claude-code", "codex").
const RecordAttrHost = "kameas.ml.host"

// RecordAttrHostPattern is the value rule for RecordAttrHost.
const RecordAttrHostPattern = `^[a-z0-9-]{1,32}$`

// AllowedRecordAttrKeys is the closed allowlist of keys RecordAttrs may
// emit. Nothing else — not service.name, kameas.org.id, the encoder's own
// kameas.ml.* attributes (ReservedRecordAttrKeys) or any other kameas.*
// key — is accepted.
var AllowedRecordAttrKeys = []string{RecordAttrHost}

// recordAttrValueRules holds the value rule for each allowed key.
var recordAttrValueRules = map[string]*regexp.Regexp{
	RecordAttrHost: regexp.MustCompile(RecordAttrHostPattern),
}

// ReservedRecordAttrKeys are the log attributes the encoder sets on every
// record. They are outside AllowedRecordAttrKeys, so RecordAttrs cannot
// emit them.
var ReservedRecordAttrKeys = []string{
	"kameas.ml.table",
	"kameas.ml.op",
	"kameas.ml.row_id",
	"kameas.ml.source",
	"kameas.ml.schema_version",
}

// ErrRecordAttrNotAllowed is returned (wrapped) when RecordAttrs emits a
// key outside AllowedRecordAttrKeys, a value that breaks its key's rule,
// or a repeated key. The wrapped message names the key, never the value.
var ErrRecordAttrNotAllowed = errors.New("mlproducer: encode: record attribute not allowed (key outside the allowlist, bad value, or repeated)")

// ErrReservedRecordAttr is the earlier name of ErrRecordAttrNotAllowed
// (the same error value).
var ErrReservedRecordAttr = ErrRecordAttrNotAllowed

// checkRecordAttr validates one RecordAttrs entry against the allowlist.
func checkRecordAttr(kv RecordAttr, seen map[string]bool) error {
	rule, ok := recordAttrValueRules[kv.Key]
	if !ok || !containsName(AllowedRecordAttrKeys, kv.Key) {
		return fmt.Errorf("%w: key %q is not in AllowedRecordAttrKeys", ErrRecordAttrNotAllowed, kv.Key)
	}
	if seen[kv.Key] {
		return fmt.Errorf("%w: key %q repeated", ErrRecordAttrNotAllowed, kv.Key)
	}
	if !rule.MatchString(kv.Value) {
		return fmt.Errorf("%w: key %q value does not match %s", ErrRecordAttrNotAllowed, kv.Key, rule.String())
	}
	return nil
}

// EncodeBatch builds the OTLP ExportLogsServiceRequest for recs (protobuf)
// under the harness's identity: EncodeBatchWith with zero EncodeOptions.
func EncodeBatch(resourceOrgID, nodeID string, recs []mlstore.Record) ([]byte, error) {
	return EncodeBatchWith(resourceOrgID, nodeID, recs, EncodeOptions{})
}

// EncodeBatchWith builds the OTLP ExportLogsServiceRequest for recs
// (protobuf). One resource carries kameas.org.id (the token's
// resource-owner org), kameas.node.id (the enrolled node id) and
// service.name; every record carries exactly the five kameas.ml.*
// attributes (plus any opts.RecordAttrs) and its JSON body as a string.
func EncodeBatchWith(resourceOrgID, nodeID string, recs []mlstore.Record, opts EncodeOptions) ([]byte, error) {
	if resourceOrgID == "" || nodeID == "" {
		return nil, fmt.Errorf("mlproducer: encode: missing org or node id")
	}
	source, service, scope := opts.Source, opts.ServiceName, opts.ScopeName
	if source == "" {
		source = ProducerSource
	}
	if service == "" {
		service = ServiceName
	}
	if scope == "" {
		scope = ScopeName
	}
	lrs := make([]*logsv1.LogRecord, 0, len(recs))
	for _, r := range recs {
		ts := uint64(0)
		if r.CreatedAt > 0 {
			ts = uint64(r.CreatedAt) * uint64(time.Millisecond)
		}
		attrs := []*commonv1.KeyValue{
			strKV("kameas.ml.table", r.Table),
			strKV("kameas.ml.op", r.Op),
			strKV("kameas.ml.row_id", r.RowID),
			strKV("kameas.ml.source", source),
			{Key: "kameas.ml.schema_version", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_IntValue{IntValue: SchemaVersion}}},
		}
		if opts.RecordAttrs != nil {
			extra := opts.RecordAttrs(r)
			seen := make(map[string]bool, len(extra))
			for _, kv := range extra {
				if err := checkRecordAttr(kv, seen); err != nil {
					return nil, err
				}
				seen[kv.Key] = true
				attrs = append(attrs, strKV(kv.Key, kv.Value))
			}
		}
		lrs = append(lrs, &logsv1.LogRecord{
			TimeUnixNano:         ts,
			ObservedTimeUnixNano: ts,
			Attributes:           attrs,
			Body:                 &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: string(r.Body)}},
		})
	}
	// logsv1.LogsData is wire-identical to the collector's
	// ExportLogsServiceRequest (both are `repeated ResourceLogs
	// resource_logs = 1`); using it keeps gRPC out of this package's
	// dependency closure. The golden test pins the bytes.
	req := &logsv1.LogsData{ResourceLogs: []*logsv1.ResourceLogs{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{
			strKV("service.name", service),
			strKV("kameas.org.id", resourceOrgID),
			strKV("kameas.node.id", nodeID),
		}},
		ScopeLogs: []*logsv1.ScopeLogs{{
			Scope:      &commonv1.InstrumentationScope{Name: scope},
			LogRecords: lrs,
		}},
	}}}
	return proto.Marshal(req)
}

// errorCode reads Fleet's {code,message} envelope ("" when absent).
func errorCode(body []byte) string {
	var env struct {
		Code string `json:"code"`
	}
	if len(body) == 0 || json.Unmarshal(body, &env) != nil {
		return ""
	}
	return env.Code
}

// parseRetryAfter reads delta-seconds or an HTTP date, capped at a day.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	var d time.Duration
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
		if d < 0 {
			d = 0
		}
	} else {
		return 0, false
	}
	if d > maxRetryAfter {
		d = maxRetryAfter
	}
	return d, true
}
