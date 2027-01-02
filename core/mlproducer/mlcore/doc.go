// Package mlcore is the import surface for ML-lane producers OUTSIDE the
// harness (the Kenaz plugin shipping hosted-ML records from Claude Code
// and Codex): the producer rules the harness itself uses, with none of
// the harness's agent graph, tools or storage behind them.
//
// What is here: the consent gate (ConsentGate, Gate, ShipGate), the typed
// exclusions (CompileExclusions), the per-install keyed hash (Hasher),
// the kind allowlist and payload bounds (KindTable, PayloadBounds,
// ClampPayload, Rev2Kinds), the shared minimisation rules (Minimiser),
// the wire record bodies (EventBody, TaskBody, EncodeEvent), and the
// shipper (Shipper, EncodeBatch, EncodeBatchWith). The outbox is
// core/mlproducer/mlstore; a standalone SQLite file gets its tables from
// mlstore.EnsureSchema.
//
// Dependencies are limited to the standard library,
// core/mlproducer/mlstore and the OTLP proto modules (with the protobuf
// runtime); deps_test.go enforces that allowlist. core/mlproducer
// re-exports everything here under its historical names for the harness.
//
// mlcore logs through SetLogger and discards by default; it never opens a
// log file or writes to stderr. core/mlproducer installs the harness's
// process logger.
//
// # Producer identity
//
// ShipperConfig (and EncodeOptions, for EncodeBatchWith) carry the
// producer's identity. Every empty field is the harness's value, so the
// harness's wire output is unchanged:
//
//   - Source: kameas.ml.source on every record (default ProducerSource,
//     "harness").
//   - ServiceName: the service.name resource attribute (default
//     ServiceName, "kenaz-harness").
//   - ScopeName: the instrumentation scope name (default ScopeName,
//     "kenaz-harness/mlproducer").
//   - UpdateHint (ShipperConfig only): the start of the stop reason when
//     Fleet refuses a batch's schema (default StopUpdateHarness, "update
//     the harness").
//   - RecordAttrs: optional per-record string attributes derived from the
//     stored record. The keys are a closed allowlist
//     (AllowedRecordAttrKeys): only kameas.ml.host, whose value must match
//     RecordAttrHostPattern (^[a-z0-9-]{1,32}$). Any other key, a bad
//     value or a repeated key fails the encode (ErrRecordAttrNotAllowed,
//     also named ErrReservedRecordAttr), and the Shipper latches with
//     StopRecordAttrsInvalid, visible in Status and in ShipOnce's outcome.
//
// Agent.tool's clear-tool vocabulary is data: Minimiser.ClearToolNames is
// the caller's own closed list, and nil or empty hashes every tool name.
// BuiltinToolNames is the harness's list; only HarnessMinimiser uses it.
package mlcore
