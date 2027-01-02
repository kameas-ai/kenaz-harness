// Package mlproducer is the harness ML producer (ml-producer-01MLPRD01):
// it turns what the AGENT does inside a harness session — tool dispatch,
// turn ends, session deletion — into minimised events and task
// rows in a durable outbox (core/mlproducer/mlstore) that WP03's shipper
// drains to Fleet's ML lane.
//
// Boundaries (spec §1, §2, §12):
//   - It never observes the person: its only inputs are the agentgraph
//     ToolCallObserver seam, the chat TurnUsageObserver.TurnEnded seam and
//     the session delete observer.
//   - It emits only the six kinds in KindTable (spec §12 A-10).
//   - It is fleet-free (scripts/ci/check-no-fleet-imports.sh): consent
//     arrives through the Gate interface, which WP03 implements over
//     core/fleet in core/rpc.
//   - Nothing it records may be logged: record bodies, raw arguments and
//     tool output never reach a log line.
//
// The producer rules every producer shares — the consent gate, typed
// exclusions, the keyed hash, the kind allowlist and payload bounds,
// minimisation and the shipper — live in core/mlproducer/mlcore, which
// imports nothing from the agent graph, the tools or storage, so a
// non-harness producer can import it. This file re-exports them under
// their historical names; the harness keeps using this package.
package mlproducer

import (
	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlcore"
	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

// ---- gate (mlcore/gate.go) ----

type (
	Gate                   = mlcore.Gate
	GateFunc               = mlcore.GateFunc
	AIUsageGate            = mlcore.AIUsageGate
	KindGateFunc           = mlcore.KindGateFunc
	Identity               = mlcore.Identity
	CapabilityState        = mlcore.CapabilityState
	ConsentSource          = mlcore.ConsentSource
	MLConsent              = mlcore.MLConsent
	Decision               = mlcore.Decision
	GateConfig             = mlcore.GateConfig
	ExclusionsVersionStore = mlcore.ExclusionsVersionStore
	ConsentGate            = mlcore.ConsentGate
)

// ErrCapabilitiesUnknown: see mlcore.ErrCapabilitiesUnknown.
var ErrCapabilitiesUnknown = mlcore.ErrCapabilitiesUnknown

const (
	ReasonSignedOut             = mlcore.ReasonSignedOut
	ReasonNotEnrolled           = mlcore.ReasonNotEnrolled
	ReasonNoNodeID              = mlcore.ReasonNoNodeID
	ReasonNoOrgClaim            = mlcore.ReasonNoOrgClaim
	ReasonCapsUnknown           = mlcore.ReasonCapsUnknown
	ReasonOrgPaused             = mlcore.ReasonOrgPaused
	ReasonNotEntitled           = mlcore.ReasonNotEntitled
	ReasonNotEffective          = mlcore.ReasonNotEffective
	ReasonConsentReadError      = mlcore.ReasonConsentReadError
	ReasonExclusionsInvalid     = mlcore.ReasonExclusionsInvalid
	ReasonExclusionsPurgeFailed = mlcore.ReasonExclusionsPurgeFailed
	DefaultGateTTL              = mlcore.DefaultGateTTL
)

// NewConsentGate: see mlcore.NewConsentGate.
func NewConsentGate(cfg GateConfig) *ConsentGate { return mlcore.NewConsentGate(cfg) }

// ---- exclusions (mlcore/exclusions.go) ----

type (
	Exclusions   = mlcore.Exclusions
	ExclusionSet = mlcore.ExclusionSet
)

// ErrInvalidExclusion: see mlcore.ErrInvalidExclusion.
var ErrInvalidExclusion = mlcore.ErrInvalidExclusion

// CompileExclusions: see mlcore.CompileExclusions.
func CompileExclusions(e Exclusions, home string) (*ExclusionSet, error) {
	return mlcore.CompileExclusions(e, home)
}

// ---- hash (mlcore/hash.go) ----

type Hasher = mlcore.Hasher

// HashKeyPath: see mlcore.HashKeyPath.
func HashKeyPath(dataDir string) string { return mlcore.HashKeyPath(dataDir) }

// NewHasher: see mlcore.NewHasher.
func NewHasher(dataDir string) *Hasher { return mlcore.NewHasher(dataDir) }

// NewHasherWithKey: see mlcore.NewHasherWithKey.
func NewHasherWithKey(key []byte) *Hasher { return mlcore.NewHasherWithKey(key) }

// ---- record (mlcore/record.go) ----

const (
	KindFile        = mlcore.KindFile
	KindTerminal    = mlcore.KindTerminal
	KindCommit      = mlcore.KindCommit
	KindPhaseChange = mlcore.KindPhaseChange
	KindTool        = mlcore.KindTool
	KindTurn        = mlcore.KindTurn

	MCPToolPrefix  = mlcore.MCPToolPrefix
	ProducerSource = mlcore.ProducerSource
	SchemaVersion  = mlcore.SchemaVersion
	EventSource    = mlcore.EventSource
	TaskIDPrefix   = mlcore.TaskIDPrefix
)

// These share their backing arrays / map with mlcore's: they are the same
// tables, not copies.
var (
	KindTable        = mlcore.KindTable
	BuiltinToolNames = mlcore.BuiltinToolNames
	Rev2Kinds        = mlcore.Rev2Kinds
	PayloadBounds    = mlcore.PayloadBounds
)

type (
	Bound = mlcore.Bound
	Phase = mlcore.Phase
)

const (
	PhaseIdle      = mlcore.PhaseIdle
	PhaseExploring = mlcore.PhaseExploring
	PhaseCoding    = mlcore.PhaseCoding
	PhaseTesting   = mlcore.PhaseTesting
	PhaseReviewing = mlcore.PhaseReviewing
)

// IsBuiltinToolName: see mlcore.IsBuiltinToolName.
func IsBuiltinToolName(name string) bool { return mlcore.IsBuiltinToolName(name) }

// IsRev2Kind: see mlcore.IsRev2Kind.
func IsRev2Kind(kind string) bool { return mlcore.IsRev2Kind(kind) }

// ClampPayload: see mlcore.ClampPayload.
func ClampPayload(kind string, payload map[string]any) map[string]any {
	return mlcore.ClampPayload(kind, payload)
}

// Kinds: see mlcore.Kinds.
func Kinds() []string { return mlcore.Kinds() }

// PayloadKeys: see mlcore.PayloadKeys.
func PayloadKeys(kind string) []string { return mlcore.PayloadKeys(kind) }

// taskBody is the wire task body (mlcore.TaskBody). Tests read events
// through eventBody (test_shims_test.go).
type taskBody = mlcore.TaskBody

// encodeEvent marshals a harness event body (source EventSource).
func encodeEvent(seq int64, kind string, ts int64, payload map[string]any) ([]byte, error) {
	return mlcore.EncodeEvent(seq, kind, EventSource, ts, payload)
}

// ---- shipper (mlcore/ship.go) ----

const (
	OTLPLogsPath          = mlcore.OTLPLogsPath
	OTLPContentType       = mlcore.OTLPContentType
	ServiceName           = mlcore.ServiceName
	MaxBatchRecords       = mlcore.MaxBatchRecords
	MaxBatchBytes         = mlcore.MaxBatchBytes
	MaxRecordBytes        = mlcore.MaxRecordBytes
	DefaultShipInterval   = mlcore.DefaultShipInterval
	DefaultWakePending    = mlcore.DefaultWakePending
	CodeMLNotEffective    = mlcore.CodeMLNotEffective
	CodeMLNodeNotEnrolled = mlcore.CodeMLNodeNotEnrolled
	CodeUnsupportedSchema = mlcore.CodeUnsupportedSchema
	CodeMLInvalidTable    = mlcore.CodeMLInvalidTable
	CodeMLBatchTooLarge   = mlcore.CodeMLBatchTooLarge
	StopUpdateHarness     = mlcore.StopUpdateHarness
)

// ErrOrgPaused: see mlcore.ErrOrgPaused.
var ErrOrgPaused = mlcore.ErrOrgPaused

type (
	PostResult    = mlcore.PostResult
	Poster        = mlcore.Poster
	ShipGate      = mlcore.ShipGate
	ShipperConfig = mlcore.ShipperConfig
	ShipStatus    = mlcore.ShipStatus
	Shipper       = mlcore.Shipper
)

// NewShipper: see mlcore.NewShipper.
func NewShipper(cfg ShipperConfig) *Shipper { return mlcore.NewShipper(cfg) }

// EncodeBatch encodes recs under the harness's identity: see
// mlcore.EncodeBatch.
func EncodeBatch(resourceOrgID, nodeID string, recs []mlstore.Record) ([]byte, error) {
	return mlcore.EncodeBatch(resourceOrgID, nodeID, recs)
}
