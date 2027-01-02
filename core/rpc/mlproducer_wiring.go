package rpc

// mlproducer_wiring.go — the harness ML producer's composition
// (ml-producer-01MLPRD01 WP03; the fleet_usage_wiring.go pattern).
//
// core/mlproducer is fleet-free (scripts/ci/check-no-fleet-imports.sh):
// consent reaches it through mlproducer.ConsentSource and batches leave
// through mlproducer.Poster. This file implements both over core/fleet and
// the settings-owned fleet session, builds the one Recorder + ConsentGate
// + Shipper the process has, and hands their observer halves to the
// kernel (EnvDeps.ToolCalls), the chat runner (Config.TurnUsage), the
// session manager (delete observer), the subagent spawner (MLParent) and
// the bash tool (EnvProvider: the KENAZ_ACTOR / KENAZ_SESSION markers).
//
// Local-first (WP11, spec §12 A-16): the recorder also writes the local
// activity store <dataDir>/ml/activity.db (core/mlproducer/activity;
// activityDBPath for the non-standard-profile exception)
// whatever the Fleet state; the gate decides only what is copied to the
// ship outbox, at record time. The store's retention pruner reads
// Settings.MLLocalActivityRetentionDays on every pass. The local ML
// engine is handed the store's path (KENAZ_ML_ACTIVITY_DB, see
// sidecar_wiring.go). "Delete local activity data" is
// API.DeleteMLLocalActivity.
//
// Lifecycle:
//   - New:        construct (opening activity.db); register observers + invalidation hooks; write
//                 <dataDir>/fleet/agent_pids.
//   - SetContext: start the gate's refresher; the shipper runs whenever the
//                 gate is open (gate OnChange → reconcile).
//   - sign-in / sign-out / node_removed (settings OnFleetSessionReset):
//                 purge the outbox (records never cross a fleet session —
//                 contract "do not cache across sessions"; a new session may
//                 be another account), bump the enrolment generation,
//                 re-read the gate. A closed gate pauses the shipper.
//   - any successful enroll (settings OnFleetEnrolled): re-read the gate.
//   - org pause change / unpause / capability change: re-read the gate.
//   - Shutdown:   flush the recorder, stop the shipper, one final ship
//                 attempt bounded to 5 s, close the recorder, remove
//                 agent_pids.
//
// Served mode does the same as the desktop: the audit archiver is
// constructed whenever a non-nop fleet client exists and is started from
// SetContext / stopped from Shutdown, which cmd/harness-served calls too;
// this producer follows it. It records and ships only when a fleet
// identity is enrolled in that process and every gate condition holds.
//
// Tool names (counsel D43/C3): agent.tool carries a first-party tool by
// its exact name only when it is in mlproducer.BuiltinToolNames; every
// MCP tool, whatever its recipe's source, ships as mcp:h("<server>__<tool>"),
// so no recipe classification is needed here.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kameas-ai/kenaz-harness/core"
	coreag "github.com/kameas-ai/kenaz-harness/core/agentgraph"
	corefleet "github.com/kameas-ai/kenaz-harness/core/fleet"
	"github.com/kameas-ai/kenaz-harness/core/logging"
	"github.com/kameas-ai/kenaz-harness/core/mlproducer"
	"github.com/kameas-ai/kenaz-harness/core/mlproducer/activity"
	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/agentgraph/chat"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/settings"
)

// Shutdown bounds.
const (
	mlShutdownFlush = 2 * time.Second
	mlShutdownShip  = 5 * time.Second
)

// mlProducerWiring owns the process's ML producer.
type mlProducerWiring struct {
	dataDir  string
	settings *settings.API

	store  *mlstore.Store
	pruner *activity.Pruner
	// retention is the one fail-safe reader of the local retention
	// setting: the pruner, the status readout and the engine's spawn env
	// share its last good value and failure state.
	retention *activity.Retention
	rec       *mlproducer.Recorder
	gate      *mlproducer.ConsentGate
	shipper   *mlproducer.Shipper
	source    *fleetMLConsentSource

	// enrollGen moves whenever enrolment may have changed (a session
	// reset, a successful re-enroll after ml_node_not_enrolled).
	enrollGen atomic.Uint64

	lifeMu sync.Mutex
	appCtx context.Context
	shut   bool
}

// newMLProducerWiring builds the producer over c's database and data dir.
// nil (every accessor nil-safe) when there is no real DataDir, database or
// settings API — the rpc.New(nil) chassis.
func newMLProducerWiring(c *core.Core, settingsImpl *settings.API) *mlProducerWiring {
	if c == nil || settingsImpl == nil || c.DataDir() == "" {
		return nil
	}
	db := c.Storage()
	if db == nil {
		return nil
	}
	h, ok := db.(interface{ SQL() *sql.DB })
	if !ok {
		logging.L().Warn("mlproducer.wiring.no_sql_handle")
		return nil
	}
	w := &mlProducerWiring{dataDir: c.DataDir(), settings: settingsImpl}
	w.store = mlstore.New(h.SQL())
	// The local store: opened now when possible; a failed first open (a
	// busy file, a full disk) is retried lazily by the recorder on later
	// records (OpenLocal) instead of leaving the process without local
	// recording.
	localPath := activityDBPath(c.DataDir())
	local, err := activity.Open(localPath)
	if err != nil {
		logging.L().Warn("mlproducer.activity.open_failed", "err", err.Error())
		local = nil
	}
	w.source = &fleetMLConsentSource{settings: settingsImpl}
	w.gate = mlproducer.NewConsentGate(mlproducer.GateConfig{
		Source: w.source,
		Purge:  w.purge,
		// Never block the evaluating goroutine (it may be the shipper's
		// own loop): reconcile runs on its own goroutine and re-reads the
		// gate's latest decision under a lock.
		OnChange: func(mlproducer.Decision) { go w.reconcile() },
		// WP05: every /me/ml read hands the org's newest exclusions to the
		// recorder before the decision is stored (DPA §4, on-device
		// matching). w.rec is assigned below, before anything can start
		// a gate read (Start runs from SetContext).
		OnExclusions: func(s *mlproducer.ExclusionSet) { w.rec.SetExclusions(s) },
		// The exclusions version the outbox was last purged for, beside
		// activity.db, so a version change across a restart still purges
		// rows recorded under the previous lists (gate.go, "Purge on an
		// exclusions change").
		ExclusionsVersion: mlproducer.NewFileExclusionsVersion(exclusionsVersionPath(c.DataDir())),
	})
	w.source.invalidate = w.gate.Invalidate
	w.rec = mlproducer.NewRecorder(mlproducer.Config{
		Store:     w.store,
		Local:     local,
		OpenLocal: func() (*activity.Store, error) { return activity.Open(localPath) },
		Hasher:    mlproducer.NewHasher(c.DataDir()),
		Gate:      w.gate,
		Workspace: c.WorkspaceDir,
		// WP07: tasks.branch = "x"×len(current branch of the workspace).
		GitBranch: mlproducer.ReadGitBranch,
	})
	w.shipper = mlproducer.NewShipper(mlproducer.ShipperConfig{
		Store:     w.store,
		Poster:    fleetMLPoster{settings: settingsImpl},
		Gate:      w.gate,
		ReEnroll:  w.reEnroll,
		EnrollGen: w.enrollGen.Load,
	})

	// A missing settings.json is handed to Retention as ErrSettingMissing,
	// and the member's choice is recorded in activity.db (WithChoiceStore):
	// a deleted or rewritten settings.json keeps the recorded choice; a
	// genuine first run (nothing recorded) reads the default.
	w.retention = activity.NewRetention(func() (int, error) {
		days, err := settingsImpl.MLLocalActivityRetentionDays()
		if errors.Is(err, settings.ErrSettingsMissing) {
			return 0, activity.ErrSettingMissing
		}
		return days, err
	}, nil).WithChoiceStore(w.rec.LocalStore)
	w.pruner = activity.NewRetentionPruner(w.rec.LocalStore, w.retention, nil, logging.L())

	settingsImpl.OnFleetSessionReset(w.onSessionReset)
	// Every successful enroll (boot, periodic, sign-in) re-reads the gate
	// now. Without this the boot enroll — which runs no session-reset hook
	// — left the gate on its pre-enroll not_enrolled decision until the
	// refresher's next tick (TTL·5/6 = 50 s): the dev log's ~40 s gap
	// between fleet.rpc.enroll.success and mlproducer.gate.changed open.
	settingsImpl.OnFleetEnrolled(w.gate.Invalidate)
	settingsImpl.OnOrgUnpaused(w.gate.Invalidate)
	if cl := settingsImpl.FleetClientForBootstrap(); cl != nil {
		cl.OnOrgPauseChange(func(corefleet.OrgPauseStatus) { w.gate.Invalidate() })
	}
	if sm := c.SessionManager(); sm != nil {
		sm.AddDeleteObserver(w.rec.SessionDeleted)
	}
	settingsImpl.SetMLShippingStatusProvider(settings.MLShippingStatusFunc(w.shippingStatus))

	if err := mlproducer.WriteAgentPIDs(w.dataDir, os.Getpid()); err != nil {
		logging.L().Warn("mlproducer.agent_pids.write_failed", "err", err.Error())
	}
	return w
}

// ---- observer halves handed to the rest of New (all nil-safe) ----

// toolCallObserver is EnvDeps.ToolCalls (never a typed nil).
func (w *mlProducerWiring) toolCallObserver() coreag.ToolCallObserver {
	if w == nil || w.rec == nil {
		return nil
	}
	return w.rec
}

// turnObserver is the recorder's chat.TurnUsageObserver half.
func (w *mlProducerWiring) turnObserver() chat.TurnUsageObserver {
	if w == nil || w.rec == nil {
		return nil
	}
	return w.rec
}

// parentLinker is SubagentRunSpawnerDeps.MLParent.
func (w *mlProducerWiring) parentLinker() mlproducer.ParentLinker {
	if w == nil || w.rec == nil {
		return nil
	}
	return w.rec
}

// bashEnvProvider is bash.Options.EnvProvider: KENAZ_ACTOR=agent always,
// KENAZ_SESSION=h(root session) when the dispatch ctx names a session.
// The markers are set whatever the consent state: they tell the daemon
// what the AGENT did, which matters most when nothing is shipped from
// here. nil without a producer (no data dir).
func (w *mlProducerWiring) bashEnvProvider(sessionFromCtx func(context.Context) string) func(context.Context) []string {
	if w == nil || w.rec == nil {
		return nil
	}
	return w.rec.EnvProvider(sessionFromCtx)
}

// backgroundEnded is the recorder's half of bash.BackgroundEndFunc
// (WP07): a background kenaz__bash job's exit becomes a follow-up
// `terminal` for the spawning call. nil without a producer.
func (w *mlProducerWiring) backgroundEnded() func(ctx context.Context, taskID string, exitCode int) {
	if w == nil || w.rec == nil {
		return nil
	}
	return w.rec.BackgroundEnded
}

// ---- lifecycle ----

// start runs the gate refresher on the app context; the shipper follows
// the gate. Idempotent.
func (w *mlProducerWiring) start(ctx context.Context) {
	if w == nil {
		return
	}
	w.lifeMu.Lock()
	if w.shut || w.appCtx != nil {
		w.lifeMu.Unlock()
		return
	}
	w.appCtx = ctx
	w.lifeMu.Unlock()
	w.pruner.Start()
	w.gate.Start(ctx)
	logging.L().Info("mlproducer.started")
}

// reconcile starts the shipper when the gate is open and pauses it (with
// the gate's reason as the stop reason) when it is not.
func (w *mlProducerWiring) reconcile() {
	if w == nil {
		return
	}
	w.lifeMu.Lock()
	defer w.lifeMu.Unlock()
	if w.appCtx == nil || w.shut {
		return
	}
	if d := w.gate.Last(); d.Open {
		w.shipper.Start(w.appCtx)
	} else {
		w.shipper.Pause(d.Reason)
	}
}

// onSessionReset runs after sign-in, sign-out and node_removed.
func (w *mlProducerWiring) onSessionReset() {
	w.enrollGen.Add(1)
	if err := w.purge(context.Background()); err != nil {
		logging.L().Warn("mlproducer.session_reset.purge_failed", "err", err.Error())
	}
	w.gate.Invalidate()
}

// exclusionsVersionPath is the gate's applied-exclusions-version marker:
// in the harness-owned ML directory that holds activity.db
// (activityDBPath), never in the engine root.
func exclusionsVersionPath(dataDir string) string {
	return filepath.Join(filepath.Dir(activityDBPath(dataDir)), mlproducer.ExclusionsVersionFileName)
}

func (w *mlProducerWiring) purge(ctx context.Context) error {
	if w == nil || w.rec == nil {
		return nil
	}
	return w.rec.Purge(ctx)
}

// reEnroll answers 403 ml_node_not_enrolled: the normal enroll path
// (POST /api/v1/nodes via FleetRefreshIdentity). Success moves the
// enrolment generation, which releases the shipper's hold.
func (w *mlProducerWiring) reEnroll(ctx context.Context) error {
	if _, err := w.settings.FleetRefreshIdentity(ctx); err != nil {
		return err
	}
	w.enrollGen.Add(1)
	w.gate.Invalidate()
	return nil
}

// shutdown drains: flush the recorder, stop the shipper, one bounded final
// ship, close the recorder, remove agent_pids. Idempotent.
func (w *mlProducerWiring) shutdown() {
	if w == nil {
		return
	}
	w.lifeMu.Lock()
	if w.shut {
		w.lifeMu.Unlock()
		return
	}
	w.shut = true
	w.lifeMu.Unlock()

	w.gate.Stop()
	fctx, fcancel := context.WithTimeout(context.Background(), mlShutdownFlush)
	_ = w.rec.Flush(fctx)
	// Trailing upserts: a session whose last activity fell inside the 60 s
	// throttle window still ships its final counters.
	_ = w.rec.FlushTasks(fctx)
	fcancel()
	w.shipper.Stop()
	if w.gate.Last().Open {
		sctx, scancel := context.WithTimeout(context.Background(), mlShutdownShip)
		if err := w.shipper.ShipNow(sctx); err != nil {
			logging.L().Info("mlproducer.shutdown.final_ship_incomplete", "err", err.Error())
		}
		scancel()
	}
	w.rec.Close()
	w.pruner.Stop()
	if local := w.rec.LocalStore(); local != nil {
		if err := local.Close(); err != nil {
			logging.L().Warn("mlproducer.activity.close_failed", "err", err.Error())
		}
	}
	if err := mlproducer.RemoveAgentPIDs(w.dataDir); err != nil {
		logging.L().Warn("mlproducer.agent_pids.remove_failed", "err", err.Error())
	}
}

// shippingStatus feeds Settings → Sync → Cloud ML. Never blocks on I/O.
func (w *mlProducerWiring) shippingStatus() settings.MLShippingStatusView {
	st := w.shipper.Status()
	v := settings.MLShippingStatusView{
		Accepted:   st.Accepted,
		Duplicates: st.Duplicates,
		Rejected:   st.Rejected,
		StopReason: st.StopReason,
	}
	if !st.LastBatchAt.IsZero() {
		v.LastBatchAt = st.LastBatchAt.UTC().Format(time.RFC3339)
	}
	if v.StopReason == "" && !st.Running {
		if d := w.gate.Last(); !d.Open && d.Reason != "" {
			v.StopReason = d.Reason
		}
	}
	return v
}

// ---- local activity (WP11) ----

// MLLocalActivityView is Settings › Sync › Cloud ML › "Local activity".
type MLLocalActivityView struct {
	// Available is false when the local store could not be opened (or in
	// a chassis with no data dir); the other fields are then zero.
	Available bool  `json:"available"`
	Events    int64 `json:"events"`
	Tasks     int64 `json:"tasks"`
	SizeBytes int64 `json:"sizeBytes"`
	// RetentionDays is the stored setting (0 = default);
	// EffectiveRetentionDays what the pruner applies.
	RetentionDays          int `json:"retentionDays"`
	EffectiveRetentionDays int `json:"effectiveRetentionDays"`
	// SharingWithFleet: the ship gate is open right now, so new activity
	// is also copied to the Fleet outbox.
	SharingWithFleet bool `json:"sharingWithFleet"`
	// RetentionBlocked: the retention setting has kept failing to read
	// (activity.BlockedPasses consecutive prune passes, or more than
	// activity.BlockedAfter since the last good read). The pruner keeps
	// pruning to the last good value, or deletes nothing without one.
	RetentionBlocked bool `json:"retentionBlocked"`
	// LastGoodRetentionDays (with RetentionBlocked) is the EFFECTIVE
	// window of the last good read the pruner is still applying; 0 when
	// there has been no good read, so nothing is being deleted.
	LastGoodRetentionDays int `json:"lastGoodRetentionDays"`
}

// errRetentionUnreadable is the status readout's answer when the
// retention setting cannot be read (and the failures have not yet
// reached the visible guard). Generic on purpose: a settings read error
// can quote the file.
var errRetentionUnreadable = errors.New("local activity retention setting could not be read")

// errRetentionChoiceNotRecorded: SetMLLocalActivityRetention saved the
// setting (and this session applies it) but could not record its durable
// copy in the activity store, so a lost settings.json would not keep it.
var errRetentionChoiceNotRecorded = errors.New("local activity retention was saved to settings, but its durable copy in the activity store could not be written; it applies now, and saving again retries the copy")

// retentionReader is the engine's spawn-time retention read, through the
// shared fail-safe Retention: the fresh value, else the last good one,
// else an error (the spawn env then sends activity.RetentionHold). nil without a
// producer.
func (w *mlProducerWiring) retentionReader() func() (int, error) {
	if w == nil || w.retention == nil {
		return nil
	}
	return func() (int, error) {
		days, _, ok := w.retention.Read()
		if !ok {
			return 0, errRetentionUnreadable
		}
		return days, nil
	}
}

func (w *mlProducerWiring) localActivity(ctx context.Context) (MLLocalActivityView, error) {
	v := MLLocalActivityView{EffectiveRetentionDays: activity.EffectiveRetentionDays(0)}
	if w == nil {
		return v, nil
	}
	days, fresh, ok := w.retention.Read()
	if !fresh {
		if !w.retention.Health().Blocked {
			return v, errRetentionUnreadable
		}
		v.RetentionBlocked = true
	}
	if ok {
		v.RetentionDays = days
		if v.RetentionBlocked {
			v.LastGoodRetentionDays = activity.EffectiveRetentionDays(days)
		}
	}
	v.EffectiveRetentionDays = activity.EffectiveRetentionDays(v.RetentionDays)
	v.SharingWithFleet = w.gate.Last().Open
	local := w.rec.LocalStore()
	if local == nil {
		return v, nil
	}
	st, err := local.Stats(ctx)
	if err != nil {
		return v, err
	}
	v.Available, v.Events, v.Tasks, v.SizeBytes = true, st.Events, st.Tasks, st.SizeBytes
	return v, nil
}

// MLLocalActivity returns the local activity store's status.
func (a *API) MLLocalActivity(ctx context.Context) (MLLocalActivityView, error) {
	if a == nil {
		return MLLocalActivityView{}, nil
	}
	return a.mlProducer.localActivity(ctx)
}

// DeleteMLLocalActivity is "Delete local activity data": it wipes the
// local activity store, the unsent Fleet outbox and the task state
// (Recorder.DeleteLocal), then returns the fresh status.
func (a *API) DeleteMLLocalActivity(ctx context.Context) (MLLocalActivityView, error) {
	if a == nil || a.mlProducer == nil {
		return MLLocalActivityView{}, nil
	}
	if err := a.mlProducer.rec.DeleteLocal(ctx); err != nil {
		return MLLocalActivityView{}, err
	}
	return a.mlProducer.localActivity(ctx)
}

// SetMLLocalActivityRetention persists the local retention (0 = 90-day
// default; 1..3650) and returns the fresh status. The pruner applies it on
// its next pass.
func (a *API) SetMLLocalActivityRetention(ctx context.Context, days int) (MLLocalActivityView, error) {
	if a == nil || a.mlProducer == nil {
		return MLLocalActivityView{}, nil
	}
	if err := a.mlProducer.settings.SetMLLocalActivityRetentionDays(ctx, days); err != nil {
		return MLLocalActivityView{}, err
	}
	// The member's explicit choice, recorded next to the data it governs
	// (activity.Retention): a lost or rewritten settings.json then cannot
	// change it.
	if err := a.mlProducer.retention.Chose(days); err != nil {
		// Counts only: never the error text (it can quote the file).
		logging.L().Warn("mlproducer.activity.retention_choice_record_failed")
		return MLLocalActivityView{}, errRetentionChoiceNotRecorded
	}
	return a.mlProducer.localActivity(ctx)
}

// ---- ConsentSource over core/fleet ----

// fleetMLConsentSource implements mlproducer.ConsentSource.
type fleetMLConsentSource struct {
	settings   *settings.API
	invalidate func()

	mu     sync.Mutex
	hooked *corefleet.CapabilityPoller
}

var _ mlproducer.ConsentSource = (*fleetMLConsentSource)(nil)

func (s *fleetMLConsentSource) client() *corefleet.Client {
	if s == nil || s.settings == nil || corefleet.Disabled() {
		return nil
	}
	c := s.settings.FleetClientForBootstrap()
	if c == nil || c.IsNop() {
		return nil
	}
	return c
}

// Identity: the enrolled identity first (in memory — a not-enrolled
// install never reaches the keychain here), then the token.
func (s *fleetMLConsentSource) Identity(ctx context.Context) (mlproducer.Identity, error) {
	c := s.client()
	if c == nil {
		return mlproducer.Identity{}, nil
	}
	_, nodeID, enrolled := s.settings.FleetEnrolledIdentity()
	if !enrolled {
		// Reported as signed in but not enrolled: before the boot enroll
		// lands we cannot tell signed-out from not-yet-enrolled without
		// the keychain, and both are transient closures.
		return mlproducer.Identity{SignedIn: true}, nil
	}
	signedIn, err := c.SignedIn(ctx)
	if err != nil {
		return mlproducer.Identity{}, err
	}
	id := mlproducer.Identity{SignedIn: signedIn, Enrolled: true, NodeID: nodeID}
	if signedIn {
		if tid, err := corefleet.TokenIdentityFromAccessToken(); err == nil {
			id.ResourceOrgID = tid.OrgID
		}
	}
	return id, nil
}

// capabilityFresh mirrors fleet.Capabilities.Has's 24 h TTL.
const capabilityFresh = 24 * time.Hour

// Capabilities reads the live poller's snapshot (no network) and the
// client's observed org pause. A missing or stale snapshot is unknown.
func (s *fleetMLConsentSource) Capabilities(context.Context) (mlproducer.CapabilityState, error) {
	p := s.settings.CapabilityPoller()
	if p == nil {
		return mlproducer.CapabilityState{}, mlproducer.ErrCapabilitiesUnknown
	}
	s.hookPoller(p)
	caps := p.Current()
	paused := caps.Paused
	if c := s.client(); c != nil && c.OrgPause().Paused {
		paused = true
	}
	if paused {
		return mlproducer.CapabilityState{Paused: true}, nil
	}
	if caps.FetchedAt.IsZero() || time.Since(caps.FetchedAt) >= capabilityFresh {
		return mlproducer.CapabilityState{}, mlproducer.ErrCapabilitiesUnknown
	}
	return mlproducer.CapabilityState{HostedInference: caps.Has(corefleet.CapHostedInference)}, nil
}

// hookPoller registers the gate's invalidation on the CURRENT poller. The
// settings API replaces its poller on sign-in, so this re-registers on
// each new instance (once per instance).
func (s *fleetMLConsentSource) hookPoller(p *corefleet.CapabilityPoller) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hooked == p || s.invalidate == nil {
		return
	}
	s.hooked = p
	inv := s.invalidate
	p.OnChange(func(corefleet.Capabilities) { inv() })
}

// MLConsent is a fresh GET /api/v1/me/ml folded through IsEffective (and
// AIUsageEffective for the rev-2 kinds), plus the org's typed exclusions from the same read (WP05). A malformed
// exclusions value fails GetMeML's strict decode, so the gate closes.
// legacy_exclusion_notes are deliberately not passed on: free text, never
// patterns (contract "Producers ignore them").
func (s *fleetMLConsentSource) MLConsent(ctx context.Context) (mlproducer.MLConsent, error) {
	c := s.client()
	if c == nil {
		return mlproducer.MLConsent{}, corefleet.ErrFleetDisabled
	}
	m, err := c.GetMeML(ctx)
	if err != nil {
		return mlproducer.MLConsent{}, err
	}
	return mlproducer.MLConsent{
		Effective: m.IsEffective(),
		// Fleet's derived ai_usage_allowed (absent = false), folded with
		// IsEffective: gates the rev-2 kinds (agent.turn).
		AIUsageAllowed: m.AIUsageEffective(),
		Exclusions: mlproducer.Exclusions{
			Paths:          m.Exclusions.Paths,
			Commands:       m.Exclusions.Commands,
			ExcludeBrowser: m.Exclusions.ExcludeBrowser,
			Version:        m.ExclusionsVersion,
		},
	}, nil
}

// ---- Poster over fleet.Client.Post ----

// fleetMLPoster implements mlproducer.Poster. fleet.Client.Post brings
// token injection, the one-refresh 401 retry, 5xx retries and org_paused
// conversion.
type fleetMLPoster struct {
	settings *settings.API
}

var _ mlproducer.Poster = fleetMLPoster{}

func (p fleetMLPoster) PostLogs(ctx context.Context, body []byte) (mlproducer.PostResult, error) {
	if p.settings == nil || corefleet.Disabled() {
		return mlproducer.PostResult{}, corefleet.ErrFleetDisabled
	}
	c := p.settings.FleetClientForBootstrap()
	if c == nil || c.IsNop() {
		return mlproducer.PostResult{}, corefleet.ErrFleetDisabled
	}
	resp, err := c.Post(ctx, mlproducer.OTLPLogsPath, mlproducer.OTLPContentType, bytes.NewReader(body))
	if err != nil {
		if corefleet.IsOrgPaused(err) {
			return mlproducer.PostResult{}, fmt.Errorf("%w: %w", mlproducer.ErrOrgPaused, err)
		}
		return mlproducer.PostResult{}, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return mlproducer.PostResult{}, fmt.Errorf("mlproducer: read ingest response: %w", err)
	}
	return mlproducer.PostResult{Status: resp.StatusCode, RetryAfter: resp.Header.Get("Retry-After"), Body: raw}, nil
}

// ---- chat.TurnUsageObserver fan-out ----

// fanOutTurnUsage composes turn observers (fleet usage telemetry + the ML
// recorder). nil entries are dropped; nil when none remain, so the chat
// runner's `!= nil` guard holds (never a typed nil).
func fanOutTurnUsage(obs ...chat.TurnUsageObserver) chat.TurnUsageObserver {
	var live turnUsageFanOut
	for _, o := range obs {
		if o != nil {
			live = append(live, o)
		}
	}
	switch len(live) {
	case 0:
		return nil
	case 1:
		return live[0]
	}
	return live
}

type turnUsageFanOut []chat.TurnUsageObserver

func (f turnUsageFanOut) TurnStarted(ctx context.Context, sessionID, providerKind string) {
	for _, o := range f {
		o.TurnStarted(ctx, sessionID, providerKind)
	}
}

func (f turnUsageFanOut) TurnFailed(ctx context.Context, sessionID, failureKind string, recoverable bool) {
	for _, o := range f {
		o.TurnFailed(ctx, sessionID, failureKind, recoverable)
	}
}

func (f turnUsageFanOut) TurnEnded(ctx context.Context, sessionID, outcome string, modelCalls, toolCalls int, dur time.Duration) {
	for _, o := range f {
		o.TurnEnded(ctx, sessionID, outcome, modelCalls, toolCalls, dur)
	}
}
