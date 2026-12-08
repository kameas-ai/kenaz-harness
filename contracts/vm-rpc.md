# kenaz-harness-vm Wire-Format Contract (Phase 1 Draft)

**Status:** DRAFT (Phase 1)
**Owner:** Phase 1 (`golang`); Phase 8 supersedes the implementation
**Last updated:** 2026-05-16

This document defines the wire format between the host orchestrator
(`kenaz-workbench/internal/orchestrator/`) and the in-VM harness service
(`kenaz-harness/cmd/harness-vm/`). It is a Phase 1 draft — Phase 8 replaces
the stub implementation while preserving this framing so the upgrade is additive.

---

## Transport

### Phase 1 (stub)

- **Protocol:** TCP over Tart NAT (macOS) / loopback (WSL2).
- **Port:** 7881 (default); overridable via `HARNESS_VM_PORT` env var.
- **Connection model:** one task per connection. The client opens a TCP
  connection, sends one request, reads one response, and closes.

### Phase 8 (target)

- **Protocol:** vsock (`AF_VSOCK`).
  - macOS (Tart): vsock CID assigned by the hypervisor; host dials
    `{cid, port=7881}`. The Tart substrate driver exposes the CID via
    `tart get <vmname> --format json`.
  - Windows (WSL2): vsock via `AF_HYPERV` (Hyper-V socket).
    `VMADDR_CID_ANY` on the guest side; host uses the WSL2 vmId GUID.
- **Connection model:** long-lived per-workbench connection with
  multiplexed task streams. Phase 8 will define stream framing.

The port number (7881) is stable across the TCP → vsock transition.

---

## Wire Format

### Encoding

Newline-delimited JSON (NDJSON). Each message is a single JSON object
terminated by `\n`. Neither side sends a binary length prefix at the Phase 1
layer (contrast with `kenaz-workbench/internal/hostapi/`, which uses a 4-byte
big-endian length prefix — that protocol is host↔guest sigild; this one is
host↔in-VM harness).

**Rationale:** NDJSON is simpler to implement in stub form and easier to
probe with `socat` / `nc` during integration testing. Phase 8 may upgrade to
a binary-framed protocol if streaming task output requires it; the port and
the JSON schema shape will be preserved.

---

### Task Request (host → guest)

```json
{
  "command": "<string>",
  "args": { ... }
}
```

| Field     | Type             | Required | Description |
|-----------|------------------|----------|-------------|
| `command` | string           | yes      | Logical task name. Phase 1 stub accepts any value. Phase 8 routes on this to the harness graph kernel. |
| `args`    | JSON object/null | no       | Task-specific payload. Opaque to the transport layer; the harness adapter interprets it. |

**Phase 1 behaviour:** the stub accepts any `command` value and ignores `args`.

**Phase 8 examples:**
- `{"command":"noop"}` — liveness check (preserved from Phase 1).
- `{"command":"exec","args":{"argv":["ls","-la","/workspace"]}}` — shell exec.
- `{"command":"agent.task","args":{"task":"summarize /workspace/notes.md","model":"claude-3-5-sonnet"}}` — agent task dispatch.

---

### Task Response (guest → host)

```json
{
  "status": "ok" | "error",
  "stub": true,
  "error": "<string>"
}
```

| Field    | Type   | Required | Description |
|----------|--------|----------|-------------|
| `status` | string | yes      | `"ok"` on success; `"error"` on failure. |
| `stub`   | bool   | Phase 1 only | Present and `true` in Phase 1 stub responses. Phase 8 removes this field. Callers can use its presence to distinguish stub from real harness. |
| `error`  | string | no       | Human-readable error message. Only present when `status == "error"`. |

**Phase 8 additions** (not in Phase 1):
- `"result"`: task-specific result payload.
- `"stream_id"`: identifier for a follow-on streaming result channel (long-lived connection model).
- `"events"`: inline array of `harness.task.*` ledger events for callers that don't want to poll the host ledger.

---

## Ledger emission (criterion #5 / M1 finding #11)

In addition to the per-connection RPC stream above (which is consumed by the
host orchestrator), the in-VM harness pushes **task lifecycle records to the
reporter ingest endpoint** so the host audit ledger (`reporter_events`) shows
agent activity attributed to the correct workbench.

This is a *side channel*, independent of the RPC connection: the RPC stream is
for the live UI; the ledger records are for the durable audit timeline.

- **Endpoint:** the Unix socket named by `SIGIL_INGEST_SOCKET` (the in-VM
  sigil reporter's terminal-ingest socket). When the env var is unset, ledger
  emission is disabled and the task surface runs unchanged (dev / no-reporter
  path).
- **Encoding:** NDJSON, one record per connection. Each `emit` dials, writes
  one line, and closes — fire-and-forget with bounded dial/write deadlines so a
  slow or absent reporter never stalls a task.
- **Record shape** (matches `sigil internal/event.Event` so the reporter's
  `TerminalSource` ingests it without translation):

  ```json
  {
    "kind": "ai",
    "source": "harness",
    "payload": {
      "phase": "task.start",            // task.start | tool_call | task.complete | task.cancelled
      "task_id": "<id>",
      "workbench_id": "<id>",           // from SIGIL_WORKBENCH_ID
      "tool": "<name>",                 // tool_call only
      "prompt_len": 42,                 // task.start only — length, NOT the prompt text
      "exit_code": 0,                   // task.complete only — 0 ok, 1 failed
      "reason": "host_disconnected"     // task.cancelled only — cancel_requested | host_disconnected
    },
    "timestamp": "2026-06-07T12:00:00Z"
  }
  ```

- **Lifecycle emitted per task:** one `task.start`, zero-or-more `tool_call`,
  and exactly one terminal record (`task.complete` or `task.cancelled`).
- **Cancel reason** (additive key, like `exit_code`): `task.cancelled` carries
  `reason` — `cancel_requested` when the host sent `task.cancel`, and
  `host_disconnected` when the connection that started the task closed (EOF,
  reset, or a failed write) and the harness cancelled the task because nobody
  was left to receive its result. Work the task had already done (a finished
  model call, the `tool_call` records of nodes that ran) is not rolled back.
  The phase vocabulary is unchanged; a consumer that ignores `reason` sees the
  record it always saw. The audit line-protocol
  (`harness-audit-events.md`) is unchanged: a cancelled task is still
  `task.complete` with `exit_code` 1 there.
- **Privacy:** records carry only structural metadata. Prompt text, tool
  arguments, and task output are NEVER written to the ledger. `task.start`
  carries `prompt_len` (a count), never `prompt`.

**Deferred (downstream hops, not in this repo):** the in-VM
`sigild-vm-reporter` must register a terminal-ingest source listening on
`SIGIL_INGEST_SOCKET` (sigil finding #1), and the host `kenaz` ingest must
accept and persist the reporter's spooled events. Until those land, the harness
emits to the socket but no `reporter_events` row appears — that end-to-end close
is a human-witnessed operator smoke.

---

## Phase G — read-only view surfaces

**Status:** IN-PROGRESS (read paths). **Owner:** Phase G (`kenaz-harness` server adapter + `kenaz` host client).

Phase G adds **read-only** query RPCs that let the kenaz host render its
IDE-merger views (Sessions / Tools / Memory / Workflows / Providers) from the
data the in-VM harness already owns. They are additive to the Phase 8 task
surface: same NDJSON framing, same auth handshake, same long-lived connection.
A read RPC is request/response and runs independently of the task busy-guard —
a read can be served while a task streams `task.running` chunks on the same
connection.

Server implementation: `cmd/harness-vm/readservice.go` wraps the in-process
`rpc.API` view accessors (the same surface the harness's own Wails app binds)
via `rpc.New(core.New(Options{DataDir}))`. Only read accessors are called;
write paths are deferred (and would fail headless — harness mutations emit Wails
runtime events that need a lifecycle context the in-VM service lacks).

### Common shape

```jsonc
C→S: {"kind":"<surface>.<verb>","req_id":"<id>", ...args}
S→C: {"kind":"<surface>.<verb>.ok","req_id":"<id>", ...payload}
S→C: {"kind":"<surface>.<verb>.error","req_id":"<id>","code":"...","message_truncated":"..."}
```

`req_id` is echoed so the host correlates the response on the shared
connection. Error `code` values: `bad_request` (missing/invalid arg),
`server_error` (the in-process API returned an error), `unavailable` (the read
surface failed to bootstrap — e.g. locked/absent data dir; the task surface
still works).

### Caps

Result sets are bounded server-side (no cursor pagination in v1 — the host
shows the most-recent N): `maxListItems=200`, `maxMessageItems=500`,
per-message content `maxMessageBytes=4096`, memory chunk summary
`maxChunkSummaryByte=256`, per-unit body preview `maxUnitBodyPreviewBy=4096`.
Content fields truncated at a UTF-8 rune boundary carry `"truncated":true`.

### Surfaces

```jsonc
// Sessions
C→S: {"kind":"sessions.list","req_id":"<id>"}
S→C: {"kind":"sessions.list.ok","req_id":"<id>","sessions":[{"id","name","createdAt","updatedAt","kind?","projectId?"}]}
C→S: {"kind":"sessions.get","req_id":"<id>","sessionID":"<id>"}
S→C: {"kind":"sessions.get.ok","req_id":"<id>","session":{...}}
C→S: {"kind":"sessions.list_messages","req_id":"<id>","sessionID":"<id>"}
S→C: {"kind":"sessions.list_messages.ok","req_id":"<id>","messages":[{"id","role","content","truncated?","createdAt"}]}

// Tools (MCP recipe registry)
C→S: {"kind":"tools.list","req_id":"<id>"}
S→C: {"kind":"tools.list.ok","req_id":"<id>","tools":[{"name","kind":"mcp","enabled"}]}

// Memory
C→S: {"kind":"memory.list_chunks","req_id":"<id>"}
S→C: {"kind":"memory.list_chunks.ok","req_id":"<id>","chunks":[{"id","scopeKind","scopeId?","summary","createdAt","pinned?"}]}

// Providers (LLM)
C→S: {"kind":"providers.list","req_id":"<id>"}
S→C: {"kind":"providers.list.ok","req_id":"<id>","providers":[{"id","name","kind?","present","sourceTag?"}]}

// Workflows
C→S: {"kind":"workflows.list","req_id":"<id>"}
S→C: {"kind":"workflows.list.ok","req_id":"<id>","workflows":[{"id","name","description?","stepCount","source"}]}

// Units (unified context+artifacts store — Spec 056 kenaz.harness.run-control)
C→S: {"kind":"units.list","req_id":"<id>"}
S→C: {"kind":"units.list.ok","req_id":"<id>","units":[{"id","kind","scope","scopeId?","classification","version","title","bodyPreview","truncated?","createdAt","updatedAt"}]}

// Artifacts (units.list narrowed to kind=="artifact" — the run "review artifacts" path)
C→S: {"kind":"artifacts.list","req_id":"<id>"}
S→C: {"kind":"artifacts.list.ok","req_id":"<id>","artifacts":[{...same wireUnit shape as units.list}]}
```

### Privacy (load-bearing — enforced by `readservice_test.go`)

- **Memory:** the `summary` is the chunk *title* bounded to 256 UTF-8 bytes.
  The response NEVER carries `Chunk.Content` (raw chunk text), `FilesRead`, or
  `FilesModified`. Full-chunk fetch (`memory.get_chunk`) is a deferred RPC that
  will require a per-fetch audit ledger entry.
- **Providers:** the response carries only `present` (is a credential
  configured?) and `sourceTag` (the credential-reference *kind* — e.g.
  `keychain` / `aws-profile`). It NEVER carries the credential value, a redacted
  preview, the locator string, or the byte length of any of those.
- **Sessions / Workflows:** message bodies are truncated at 4 KiB; the workflow
  list carries metadata only (no YAML body — that needs `secrets/lint`
  redaction, deferred to `workflows.get`).
- **Units / Artifacts:** metadata + a `bodyPreview` truncated at 4 KiB (UTF-8
  boundary). The raw `Metadata` JSON blob (may carry CAS hashes / extension
  data) is NEVER forwarded; no unit body crosses the wire uncapped.

### Task liveness — keep-alive, cancel on disconnect, task-scoped cancel

Three additive rules on the Phase 8 task connection. No new frame kind and no
new field; old hosts keep working unchanged on the wire. One visible effect on
old hosts: kenaz up to v1.50.3 renders each running chunk in the workbench
window's Agent panel as a `task.tool_result` row, so a keep-alive shows there
as an empty row every 10 s (v1.50.4 and later skip empty text).

1. **Keep-alive.** While a task runs — from acceptance until just before its
   terminal frame — the harness sends, every **10 s**:

   ```
   S→C: {"kind":"task.running","task_id":"<id>","text":""}
   ```

   It is an ordinary `task.running` (the contract always allowed 0..N), with
   empty `text`. A host MUST treat an empty-text `task.running` as a liveness
   signal and never as output or completion. Keep-alives continue alongside
   content-bearing `task.running` frames. No frame of a task follows its
   terminal frame (`task.complete` / `task.cancelled` / `task.error`), and
   frames on one connection are never interleaved mid-line.
2. **Cancel on disconnect.** A task does not outlive the connection that
   started it. When that connection closes (EOF, reset, or a failed or
   timed-out write by the harness, which then closes it), the task is cancelled
   exactly as `task.cancel` cancels it; the ledger records `task.cancelled`
   with `reason: "host_disconnected"`. A host that reconnects can start the
   next task at once on the new connection.
3. **Task-scoped cancel.** `task.cancel`'s `task_id` is OPTIONAL. When it
   names a task that this connection accepted and that has already ended, the
   cancel is ignored: no reply, the running task is untouched (it closes the
   race where a Stop for a finished task A cancels the next task B). Any other
   value cancels the running task as before: absent, empty, the running
   task's id, or an id this connection never accepted (a `task.start` it
   refused, or a task of another connection). The last case keeps Stop working
   on hosts up to kenaz v1.50.3, which echo the id of their most recent
   dispatch, possibly a start the harness refused with `task_conflict`. The
   harness remembers the last 64 ended ids per connection. With no task
   running, any `task.cancel` is ignored, as before.

### Run-control — `task.start` `run_params` widening (Spec 056, `kenaz.harness.run-control`)

`task.start` widens **additively** from `{task_id, prompt}` to
`{task_id, prompt, run_params?}`. `run_params` and every sub-key are OPTIONAL;
an **absent** `run_params` reproduces today's exact dispatch behaviour. The
terminal-event wire (`task.running` / `task.complete` / `task.cancelled` /
`task.error`) is UNCHANGED.

```jsonc
C→S: {"kind":"task.start","task_id":"<id>","prompt":"<prompt>",
      "run_params":{                       // optional; snake_case sub-keys, all optional
        "workflow_preset":"<id|name>",      // core/workflows/builtin preset selector
        "system_prompt_ref":"<ref>",        // reserved — no in-VM consumer yet (Phase 1)
        "autonomy_tier":"strict|cautious|default|bold|autonomous",
        "review_rigor":"<opaque>",          // reserved — no in-VM consumer yet (Phase 1)
        "policy_strictness":"<opaque>"      // reserved — no in-VM consumer yet (Phase 1)
      }}
```

Phase-1 server mapping (`cmd/harness-vm`):
- **`workflow_preset`** (live consumer): resolved against the embedded builtin
  catalog (id or display name, case-insensitive). The resolved step sequence
  drives the graph's node sequence, so the selection is observable on the run's
  ledger trail (one `tool_call` per preset step, in order — Spec 056 AC-5). An
  unresolvable preset ⇒ `task.error{code:"unknown_preset"}` (never marks busy).
- **`autonomy_tier`**: validated against `core/autonomy.ParseTier`; an unknown
  tier ⇒ `task.error{code:"bad_request"}`. Plumbed-not-enforced in the headless
  in-VM graph path (no live `session.Spec` / autonomy resolver there yet).
- **`system_prompt_ref` / `review_rigor` / `policy_strictness`**: parsed and
  threaded, but have no consumer in the in-VM graph runner yet (their
  Cedar/workflow knobs live in the full session engine). Reserved for a later
  phase; see the Spec 056 CONCERNS.

Privacy: `run_params` carries only structural selectors (preset names, tier
labels, refs) — never prompt text, message bodies, or diffs. The ledger
`task.start` still carries `prompt_len` only.

### Approvals — capability negotiation + three additive kinds (Spec 074, `kenaz.approval-broker`)

Normative source: [`ADR-approval-broker`](../../.specify/decisions/ADR-approval-broker.md)
and `specs/074-kenaz-ios-remote/contracts/approval-events.md`. Where this
section and those disagree, **they win**.

**There is not a new approval engine.** `core/policy/cedar`'s `Registry` is the
harness's existing gate — pending map, fail-closed timer, crypto-random
approval id, first-decision-wins serialization. This surface adds one more
listener to it and one more way to resolve it. No second gate, no second timer,
no second serializer.

#### Handshake delta — one optional key each way

```jsonc
C→S: {"kind":"auth","token":"<token>","capabilities":["approval"]}   // capabilities OPTIONAL
S→C: {"kind":"auth.ok","capabilities":["approval"]}                  // the GRANTED subset
```

`capabilities` is a set of OPAQUE strings; unknown entries are ignored, so the
same key carries future negotiations without another contract change. The
`auth.ok` value is the **granted** subset, never an echo of the request.

**Absent negotiation the wire is byte-for-byte unchanged.** A client that omits
`capabilities` — or sends an empty list, a non-array, or only tokens this build
does not implement — receives exactly `{"kind":"auth.ok"}`, the single-key
object this surface has always emitted. Pinned by
`TestAuthOK_ByteIdenticalWithoutNegotiation`.

| Host | Harness | Handshake | Behaviour |
|---|---|---|---|
| old | old | neither sends `capabilities` | today's wire, byte-identical |
| old | new | host sends none; harness grants none | no approval kinds emitted; the gate resolves at the served `:7880` modal only |
| new | old | host sends `["approval"]`; `auth.ok` carries none | host MUST treat the granted set as **empty** and render "approvals not brokered on this workbench" — rendering an empty pending list is FORBIDDEN, being indistinguishable from "nothing is waiting" |
| new | new | both carry `["approval"]` | full loop: desktop panel + N devices + `:7880` |

**Gate on the negotiated set, never on a parsed version string.** Negotiation
is the mechanism; the version number is documentation.

The harness grants `approval` only when this process actually has a cedar gate
to broker. A chassis that failed to bootstrap has none, so the capability is
withheld rather than promised — a granted-but-undeliverable capability is a lie
the host cannot detect.

**The harness MUST NOT emit an approval kind unless `approval` was granted.**
The fail-safe direction is silence, not speculation: emitting unilaterally is a
wire-lock violation, and an old host would merely log "unexpected message kind"
and let the task sit until the deny — a soft hang with no user-visible cause.
Not emitting is safe because the gate still resolves at the served `:7880`
modal, which is unconditionally present in every workbench. **This surface adds
a decision surface; it never removes one.**

Unnegotiated, `task.approval_decision` is an unknown kind and earns the same
`task.error{code:"bad_request"}` as any other.

#### `task.approval_requested` (guest → host, 0..N per task)

```jsonc
{"kind":"task.approval_requested",
 "task_id":"<id>",
 "approval_id":"rid-<24 hex>",       // cedar's RequestID verbatim — not a new id space
 "family":"bash|tool|fs|cred",
 "action_kind":"fs::file::write",     // STRUCTURAL: <domain>::<subsystem>::<action>, [a-z0-9_:.-], <=128 bytes
 "summary":"write /workspace/notes.md — recording the plan",  // CONTENT, <=512 UTF-8 bytes, cut on a rune boundary
 "dangerous":true,
 "requested_at":"<RFC3339>",
 "deadline_at":"<RFC3339>",           // ABSOLUTE — the only correct countdown source
 "timeout_s":300}                     // display convenience; MUST NOT be used to compute the deadline
```

- **`action_kind` is structural and is what the host writes to its ledger**, so
  it embeds no path, argument, URL, or credential name. It is deliberately NOT
  cedar's internal `resourceKey()`, which embeds the canonical path, the
  command pattern and the credential purpose because it keys a grants cache
  where content is the point. Mapping: `bash::command::exec`,
  `fs::file::<op>`, `cred::<provider_id>::grant`, `tool::<server>::<tool>`.
- **`summary` IS content** — a surface that cannot see the path cannot decide.
  It MUST NOT enter any push payload, MUST NOT be persisted by the host, the
  relay, or a device, and MUST NOT be written to any ledger. In the emitting
  direction it carries no tool argument bodies, tool output bodies, prompt
  text, or diff content: it identifies the action, it does not carry the
  payload.
- `dangerous` exists so a surface can style the decision **without parsing
  `summary`**.

#### `task.approval_decision` (host → guest, 0..N)

```jsonc
{"kind":"task.approval_decision","task_id":"<id>","approval_id":"rid-<24 hex>",
 "decision":"allow_once|allow_always|deny",
 "source":"host|remote"}              // optional; defaults to host
```

- `decision` is cedar's **three-valued** enum verbatim. Collapsing it to
  `allow|deny` would drop the transient-grant path the desktop already offers.
  `allow_always` is desktop-only by host policy; the remote RPC surface is
  two-valued and the broker maps a remote `allow` to `allow_once`.
- **`source` is a CLASS, not a device identity.** No device id, device name, or
  account identifier ever crosses into the VM. Only `host` and `remote` are
  accepted: `guest` is the served modal's own class and
  `timeout`/`cancelled`/`overflow` are registry-synthesised, so accepting
  either inbound would let a caller forge provenance the host ledger then
  records as fact. A malformed value ⇒ `task.error{code:"bad_request"}`.
- **No wire field may assert that a device-auth challenge occurred.** Such a
  field would be attacker-controlled on a compromised device and would turn a
  real device-side control into protocol theatre.
- **Wire idempotency:** a decision for an already-resolved or unknown
  `approval_id` is **acked and dropped** — no `task.error`, no second
  `task.approval_resolved`, no state change. cedar's registry is at-most-once
  rather than idempotent, so idempotency is implemented at this adapter, which
  is the only place it can be. It is what makes an at-least-once stream safe to
  retry.

#### `task.approval_resolved` (guest → host, exactly one per `approval_id`)

```jsonc
{"kind":"task.approval_resolved","task_id":"<id>","approval_id":"rid-<24 hex>",
 "decision":"allow_once|allow_always|deny",
 "source":"host|guest|remote|timeout|cancelled|overflow",
 "resolved_at":"<RFC3339>","latency_ms":8123}
```

| `source` | Meaning |
|---|---|
| `host` | the kenaz desktop ApprovalPanel |
| `guest` | the harness's own `:7880` modal — a real third decider the host cannot observe, which is why it must learn about it here |
| `remote` | a paired device |
| `timeout` | the harness's fail-closed deny on expiry |
| `cancelled` | `ctx` cancellation — the task went away |
| `overflow` | queue-cap auto-deny |

- **Exactly one per `approval_id` in every interleaving.** Every resolution
  path deletes the pending entry under the registry mutex and bails when it is
  gone, so at most one goroutine reaches `pendingEntry.resolved`; the emission
  happens inside that `sync.Once`. Race-tested for decision-vs-timeout,
  decision-vs-cancel and double-decision.
- `latency_ms` = `resolved_at - requested_at`; exactly `0` for `overflow`.
- **`overflow` is emitted even though no `task.approval_requested` ever was.**
  The queue cap denies with no dispatch at all; without this event the denial
  is invisible on every surface and reaches the operator as an unexplained tool
  failure.
- `task.approval_resolved` carries **no `summary`** — a resolution is
  provenance, not content.

#### Timer, run status, and the limits

- **The harness owns the timer** (`cedar.PromptTimeout`, 5 minutes, unchanged).
  The host MUST NOT run a competing one and neither may a device: a second
  timer is a second authority, and the loser of a timer-vs-timer race is the
  operator. On expiry the harness self-resolves as
  `{decision:"deny", source:"timeout"}`. **Absence of consent is denial; there
  is no auto-allow reachable through this path.**
- **`PostureAutoAllow` emits nothing at all.** At the autonomous tier there is
  no approval, so there is no approval event — documented so an operator
  running autonomous does not read the absence of traffic as a broken pipe.
- **Run status is DERIVED, not a wire field.** A run with an unresolved
  `task.approval_requested` is `waiting_for_input` on `kenaz.agent.run` and
  returns to `running` on `task.approval_resolved`. `waiting_for_input` goes
  live with this surface. **`paused` stays reserved (RUN-DEBT-1) and
  approval-pause is not pause**: it is a parked goroutine with a deadline and
  exactly one exit — engine-internal, not durable, not addressable. No
  pause/resume verb is added to any wire.
- **Task↔approval correlation.** cedar keys approvals by
  `PromptSurface.SessionID` and this wire speaks `task_id`. The binding is: a
  gate site that names its session owns the match, and only a gate site that
  names no session falls back to "whatever task this connection is running".
  That fallback is the busy-flag assumption and is safe only for one task per
  connection — **if that limit is ever lifted, the fallback MUST be revisited
  in the same change.** The session match is what keeps a second dispatch
  connection from claiming the first one's approvals: the registry is
  process-global and fans every request to every attached bridge. A gate site
  in the task path SHOULD set `SessionID` to the task id.
  A corollary: an approval raised while the connection has no task in flight
  cannot be attributed and is **not forwarded**; it resolves at `:7880` as it
  always did. Speculating a `task_id` would attribute an action to the wrong
  run.
- **Approvals are not durable (APPROVAL-DEBT-2).** A harness-vm restart loses
  every pending approval: parked goroutines die with the process and the
  pending map is memory-only. Surfaces MUST treat a connection drop as "all
  pending approvals for that workbench are void" and say so, rather than
  showing a stale sheet.
- **There is no `approval.list_pending` (APPROVAL-DEBT-3).** A host that
  reconnects mid-approval learns nothing until the timeout. Deliberately out of
  scope; add a read RPC alongside the existing nine only if the Phase 4 smoke
  shows it matters.

#### Current reach of the gate in this process

The approval bridge attaches to the cedar registry the in-VM chassis already
builds, so **any** gate site reached in this process surfaces on `:7881`. The
`task.start` graph path itself (`plan` → `run`, a bare model call) contains no
gate site today: it has no tool dispatch, so it raises no approvals of its own.
The four live gate sites — bash, tool dispatch, credential hooks, MCP recipe
add — are reached through the served engine, not through this process's task
graph.

**The engine seam's writer half is wired; its reader half has no caller.** The
run context carries an `approvalGate` (`withApprovalGate`, set once per task
on `cmd/harness-vm/main.go`'s dispatch path) — the plumbing exists. But
`approvalGateFrom` (`cmd/harness-vm/approvalgate.go`), the one function a
task-path call site would use to read that gate and park on
`RequestInteractive`, has zero non-test callers today. No call site in this
process reads the seam. The blocker is not a missing line: `cedar.PromptSurface`
(`core/policy/cedar/prompt.go`) is a closed four-variant union (`Bash`, `FS`,
`Cred`, `Tool`) with no variant for a model call, so wiring one means a new
family, a host modal to render it, and a wire payload change — a product
feature with an owner, not this surface's fix. Tracked as a dated
justification in `docs/unwired-ledger.md` (mission
`vm-execution-surface-truth-01PMZD14`).

### Deferred (not in this surface)

Write paths everywhere; `memory.get_chunk` (full text + audit); `workflows.get`
(YAML body with secret redaction); cursor pagination; the `agent_feed.*` push
stream (per-workbench task lifecycle → host AgentFeed panel).

---

## Smoke Probe (Phase 1)

**This probe has not matched the server since Phase 8 — VERIFIED against
`cmd/harness-vm` directly (mission `vm-execution-surface-truth-01PMZD14`
WP04, 2026-09-09).** Three independent reasons the previously-documented
`{"command":"noop"}` frame cannot pass: the `auth` frame is required first
(`cmd/harness-vm/main.go`'s `handleConn`), a configured token is compared
constant-time and the baked image always sets `HARNESS_VM_TOKEN`, and
dispatch is keyed on `kind`, not `command` — there is no `noop` kind and no
production code path emits `status:"ok"` or `stub:true`. Confirmed by
running the old frame against a live instance: it gets
`{"kind":"auth.error","message_truncated":"expected auth message"}`.

The corrected probe is the real handshake plus a real `kind`:

1. Booting the headless Tart VM (or, for a local dry run, building and
   running the binary directly: `go build -o bin/kenaz-harness-vm
   ./cmd/harness-vm/`).
2. Getting the VM's NAT IP via `tart ip` (or `127.0.0.1` for a local dry
   run).
3. Sending the real two-frame handshake over TCP:
   ```
   {"kind":"auth","token":"<HARNESS_VM_TOKEN, or omit when unset>"}
   {"kind":"task.start","task_id":"smoke-1","prompt":"hello"}
   ```
4. Asserting `auth.ok` (not `auth.error`), then one or more `task.running`
   frames, then a terminal `task.complete` frame carrying the same
   `task_id`.

**Verified transcript** (`KENAZ_AGENT_EXEC=stub` — offline echo graph,
`HARNESS_VM_TOKEN` unset — local dev posture):

```
>>> {"kind": "auth"}
<<< {"kind": "auth.ok"}
>>> {"kind": "task.start", "task_id": "smoke-1", "prompt": "hello"}
<<< {"kind": "task.running", "task_id": "smoke-1", "text": "hello"}
<<< {"kind": "task.running", "task_id": "smoke-1", "text": "hello"}
<<< {"kind": "task.complete", "task_id": "smoke-1"}
```

With `HARNESS_VM_TOKEN` set (the baked-image / production posture): a missing
or wrong token gets `{"kind":"auth.error","message_truncated":"invalid
token"}`; the correct token gets the same `auth.ok` → `task.running*` →
`task.complete` sequence above. Verified both ways.

**The smoke *script*** (`kenaz-workbench/scripts/smoke-macos.sh`) **lives
outside this repository and cannot be corrected here.** This section
corrects the contract that tells the script's author what to assert; the
script itself still needs updating by whoever owns `kenaz-workbench`.

---

## Security note (Phase 1 spike)

The Phase 1 TCP listener has **no authentication**. The guest-side
port 7881 is reachable from the host via Tart's NAT interface. Any process
on the host that can reach the VM's NAT IP can send arbitrary task RPCs.

This is intentional for the stub phase:
- The VM is ephemeral (created and destroyed per smoke run).
- No real task execution happens (stub always responds `ok`).

Phase 8 must add at minimum a shared-secret header (bootstrapped via the
vsock channel from the host orchestrator at VM spawn time) before the harness
executes real tool calls.

---

## Open Questions (for Phase 8)

1. **Stream multiplexing:** should streaming task output be a separate
   vsock channel (new connection per stream) or multiplexed over the
   control connection via a stream ID?

2. **Backpressure:** the harness graph kernel can produce large volumes of
   tool-call events. Should we rate-limit at the vsock layer or rely on
   TCP flow control?

3. **Task cancellation:** the host may want to cancel a running task (user
   presses stop). Define a `{"command":"cancel","args":{"task_id":"..."}}` RPC
   or a separate signal channel?

4. **Audit forwarding:** should the harness emit `task.start / task.complete`
   events directly to the in-VM sigild reporter (Phase 2 topology) or pass
   them back in the RPC response for the host to forward?

These are Phase 8 design questions. Raise them in the Phase 8 kick-off.
