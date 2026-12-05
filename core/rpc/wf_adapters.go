package rpc

// wf_adapters.go — thin adapters that bridge the production MCP pool and
// LLM registry onto the narrow interfaces the workflow runner expects.
//
// Keeping the adapters in a separate file avoids polluting api.go with
// import-heavy struct bodies while satisfying DIRECTIVE_001: no core/
// package imports anything from the rpc layer.
//
// Adapter shapes:
//
//	wfMCPCallerAdapter       — coremcp.Pool (json.RawMessage args) →
//	                           corewf.MCPCaller (map[string]any args).
//	                           Wraps "unknown server" errors with an
//	                           actionable user message (FR-004). Gated
//	                           by the shared wfToolGate ladder before
//	                           dispatch (workflow-tool-permission-gate).
//
//	wfLLMStreamerAdapter     — corellm.Registry (GenerationRequest/Stream) →
//	                           corewf.LLMStreamer (LLMRequest/LLMStream).
//	                           Translates text-delta events and captures
//	                           tool-use blocks for the bounded loop (FR-003).
//
//	wfToolDiscovererAdapter  — corellm.ToolDiscoverer →
//	                           corewf.ToolDiscoverer.
//	                           Reuses the SAME discoverer chat uses so
//	                           one catalog + one permission filter serve
//	                           both surfaces (FR-002).
//
//	wfToolDispatcherAdapter  — toolloop.MCPPool.Call →
//	                           corewf.ToolDispatcher.
//	                           Dispatches through the same BuiltinPool
//	                           chat's tool loop uses, behind the SAME
//	                           shared wfToolGate ladder wfMCPCallerAdapter
//	                           applies — one Cedar/permission/confirm-each
//	                           path for both mcp_call and model_turn
//	                           (workflow-tool-permission-gate).
//
//	wfToolCallerAdapter      — toolloop.MCPPool.Call →
//	                           corewf.ToolCaller (automation-actually-
//	                           runs-01PMZ404 UNIT-6). Same pool, same
//	                           wfToolGate ladder as the two adapters
//	                           above; serves the standalone tool_call
//	                           step kind, which map[string]any-encodes
//	                           its args rather than pre-encoded bytes.
//
//	wfToolGate               — the permission-resolve → confirm-each →
//	                           Cedar ladder shared by wfMCPCallerAdapter
//	                           and wfToolDispatcherAdapter. An unattended
//	                           run (runposture.IsUnattended, set by
//	                           wfSchedDispatcher for a scheduled/cron
//	                           dispatch) denies any confirm_each verdict
//	                           unconditionally — mirroring
//	                           kernel_tool_adapter.go's rung 5 for
//	                           scheduled chat runs.
//
//	wfNotifierAdapter        — satisfies corewf.Notifier via the Wails
//	                           runtime notification call.
//
//	wfNotifyAuditBridge      — satisfies corewf.AuditEmitter (Deps.Audit,
//	                           automation-actually-runs-01PMZ404 UNIT-8)
//	                           by forwarding EmitNotifySent calls into
//	                           the rpc/views/audit.API ring, the same
//	                           Push-based shape acpAuditBridge and
//	                           searchAuditEmitter use in api.go. A
//	                           SEPARATE, narrower seam from wfDeps.
//	                           NetworkAudit (contextaudit.Emitter,
//	                           general-purpose) — this one exists only
//	                           because notifyRunner's audit field is
//	                           corewf's own notify-only AuditEmitter
//	                           interface, not the general one.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	contextaudit "github.com/kameas-ai/kenaz-harness/core/context/audit"
	corellm "github.com/kameas-ai/kenaz-harness/core/llm"
	coremcp "github.com/kameas-ai/kenaz-harness/core/mcp"
	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/audit"
	"github.com/kameas-ai/kenaz-harness/core/runposture"
	coreslashcmd "github.com/kameas-ai/kenaz-harness/core/slashcmd"
	"github.com/kameas-ai/kenaz-harness/core/toolloop"
	corewf "github.com/kameas-ai/kenaz-harness/core/workflows"
)

// ─── MCP adapter ──────────────────────────────────────────────────────────────

// wfMCPCallerAdapter bridges coremcp.Pool onto corewf.MCPCaller.
//
// The production pool's Call signature expects json.RawMessage; the
// workflow runner hands us map[string]any. We marshal the map before
// dispatching and unmarshal the raw JSON result into a plain string.
//
// Actionable errors (FR-004 / WP03):
//   - When the server name is not found in the pool, the caller sees
//     "MCP server <name> is not installed — install it from Capabilities"
//     rather than the internal "stdio: unknown server" message.
//   - All other errors propagate unchanged.
type wfMCPCallerAdapter struct {
	pool coremcp.Pool
	// gate applies the SAME permission-resolve → confirm-each → Cedar
	// ladder slashToolDispatcherAdapter applies to a slash-invoked tool
	// call (workflow-tool-permission-gate). Before this field existed,
	// mcp_call steps reached pool.Call directly with no Cedar/permission
	// check at all — a scheduled (unattended) workflow could invoke any
	// configured MCP tool, including write-capable ones, with no
	// enforcement and no way for a user-authored `deny` rule to take
	// effect. nil fails open, matching every unwired test double that
	// constructs this adapter without one; core/rpc/api.go always wires
	// a real gate in production.
	gate *wfToolGate
}

func (a *wfMCPCallerAdapter) Call(ctx context.Context, server, tool string, args map[string]any) (string, error) {
	if a.pool == nil {
		return "", fmt.Errorf("MCP server %q is not available — MCP is disabled. Enable it in Capabilities", server)
	}
	if err := a.gate.authorize(ctx, toolloop.SessionIDFromContext(ctx), server, tool, toolloop.DisplayArgs(args)); err != nil {
		return "", err
	}
	// Marshal args to json.RawMessage (nil args → null).
	var rawArgs json.RawMessage
	if len(args) > 0 {
		var merr error
		rawArgs, merr = json.Marshal(args)
		if merr != nil {
			return "", fmt.Errorf("mcp_call: marshal args for %s.%s: %w", server, tool, merr)
		}
	}
	raw, err := a.pool.Call(ctx, server, tool, rawArgs)
	if err != nil {
		return "", translateMCPError(server, err)
	}
	// Unwrap the json.RawMessage to a plain string the step output field holds.
	// If the result is a JSON string, unquote it; otherwise return the raw JSON.
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	return string(raw), nil
}

// translateMCPError converts low-level pool errors into user-facing messages.
func translateMCPError(server string, err error) error {
	if err == nil {
		return nil
	}
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "unknown server") ||
		strings.Contains(low, "not in pool") ||
		strings.Contains(low, "server not found") {
		return fmt.Errorf("MCP server %q is not installed or not authorized — install it from Capabilities", server)
	}
	return err
}

// ─── LLM adapter ──────────────────────────────────────────────────────────────

// wfLLMStreamerAdapter bridges corellm.Registry onto corewf.LLMStreamer.
//
// When req.Tools is non-empty the adapter projects the tool specs into
// the GenerationRequest and returns a wfLLMStreamBridge that implements
// the optional corewf.ToolCallStream interface so the bounded loop can
// retrieve tool-use calls after the stream drains (FR-002/FR-003).
//
// When req.History is non-empty (multi-turn tool loop), the adapter
// reconstructs the full conversation message sequence.
//
// Prompt building: the workflow runner supplies a single user_prompt
// string; on the first turn it is wrapped in a user-turn message.
// Subsequent turns (req.Prompt == "") carry only history.
type wfLLMStreamerAdapter struct {
	reg corellm.Registry
}

func (a *wfLLMStreamerAdapter) Stream(ctx context.Context, req corewf.LLMRequest) (corewf.LLMStream, error) {
	if a.reg == nil {
		return nil, fmt.Errorf("workflows: LLM registry not wired")
	}

	// Build the messages slice.
	messages, err := buildMessages(req)
	if err != nil {
		return nil, fmt.Errorf("workflows: build messages: %w", err)
	}

	// Project corewf.ToolSpec → corellm.ToolSpec when tools are enabled.
	var llmTools []corellm.ToolSpec
	for _, t := range req.Tools {
		llmTools = append(llmTools, corellm.ToolSpec{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: json.RawMessage(t.InputSchema),
		})
	}

	inner, err := a.reg.Stream(ctx, corellm.GenerationRequest{
		ProfileID: req.ProfileID,
		Model:     req.Model,
		Messages:  messages,
		Tools:     llmTools,
	})
	if err != nil {
		return nil, err
	}
	return &wfLLMStreamBridge{inner: inner}, nil
}

// buildMessages constructs the corellm.Message slice from req.Prompt
// and req.History. History carries the prior turns of the tool loop.
func buildMessages(req corewf.LLMRequest) ([]corellm.Message, error) {
	var messages []corellm.Message

	// First turn: user prompt only.
	if len(req.History) == 0 {
		if req.Prompt != "" {
			messages = append(messages, corellm.Message{
				Role:    "user",
				Content: []corellm.ContentBlock{{Type: "text", Text: req.Prompt}},
			})
		}
		return messages, nil
	}

	// Multi-turn: seed with the original user prompt from history iteration 0.
	// The very first HistoryMessage from the model may not include the prompt —
	// we prepend it as the opening user turn.
	if req.Prompt != "" {
		messages = append(messages, corellm.Message{
			Role:    "user",
			Content: []corellm.ContentBlock{{Type: "text", Text: req.Prompt}},
		})
	} else if len(req.History) > 0 {
		// Reconstruct messages from history only (subsequent loop iterations).
		// History has alternating user-seed / assistant / tool-result blocks.
		// The caller sets Prompt="" on the second+ iteration and sends history.
		//
		// Reconstruct the opening user turn by scanning history for the first
		// user-role block (the original prompt is already in history[0] via the
		// first assistant turn's context — but we store user prompt separately).
		// On second+ iterations the history already starts with the assistant's
		// prior turn; skip adding an extra user message.
	}

	for _, h := range req.History {
		switch h.Role {
		case "user":
			messages = append(messages, corellm.Message{
				Role:    "user",
				Content: []corellm.ContentBlock{{Type: "text", Text: h.Text}},
			})
		case "assistant":
			var blocks []corellm.ContentBlock
			if h.Text != "" {
				blocks = append(blocks, corellm.ContentBlock{Type: "text", Text: h.Text})
			}
			for _, tu := range h.ToolUses {
				blocks = append(blocks, corellm.ContentBlock{
					Type: "tool_use",
					ToolUse: &corellm.ToolUse{
						ID:    tu.ID,
						Name:  tu.Name,
						Input: json.RawMessage(tu.Input),
					},
				})
			}
			messages = append(messages, corellm.Message{Role: "assistant", Content: blocks})
		case "tool":
			// Tool results: one block per result, packed into a user-role message
			// (Anthropic's convention: tool results arrive as a user turn).
			var blocks []corellm.ContentBlock
			for _, tr := range h.ToolResults {
				blocks = append(blocks, corellm.ContentBlock{
					Type: "tool_result",
					ToolResult: &corellm.ToolResult{
						ToolUseID: tr.ToolUseID,
						Content:   json.RawMessage(`"` + escapeJSONString(tr.Content) + `"`),
						IsError:   tr.IsError,
					},
				})
			}
			messages = append(messages, corellm.Message{Role: "user", Content: blocks})
		}
	}

	return messages, nil
}

// escapeJSONString escapes a plain string for embedding in a JSON string
// literal. Only handles the common cases (backslash, quote, newline, tab).
func escapeJSONString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	return s
}

// wfLLMStreamBridge narrows corellm.Stream to corewf.LLMStream and
// optionally corewf.ToolCallStream.
//
// It spawns a goroutine that reads corellm.StreamEvent values:
//   - Text events are forwarded to the outbound channel.
//   - Tool events are captured in toolCalls for retrieval via ToolCalls().
//   - All other events are silently dropped.
//
// The bridge implements corewf.ToolCallStream so the bounded tool loop
// can retrieve tool invocations after the Events channel closes (FR-003).
type wfLLMStreamBridge struct {
	inner     corellm.Stream
	once      sync.Once
	ch        chan corewf.LLMStreamEvent
	mu        sync.Mutex
	toolCalls []corewf.ToolUseCall
}

func (b *wfLLMStreamBridge) Events() <-chan corewf.LLMStreamEvent {
	b.once.Do(func() {
		b.ch = make(chan corewf.LLMStreamEvent, 64)
		go func() {
			defer close(b.ch)
			for ev := range b.inner.Events() {
				switch {
				case ev.Err != "":
					b.ch <- corewf.LLMStreamEvent{Err: ev.Err}
					return
				case ev.Kind == corellm.StreamTool && ev.Tool != nil:
					// Capture tool-use call; don't forward to text channel.
					b.mu.Lock()
					b.toolCalls = append(b.toolCalls, corewf.ToolUseCall{
						ID:    ev.Tool.ID,
						Name:  ev.Tool.Name,
						Input: []byte(ev.Tool.Input),
					})
					b.mu.Unlock()
				case ev.Text != "":
					b.ch <- corewf.LLMStreamEvent{Text: ev.Text}
				}
			}
		}()
	})
	return b.ch
}

func (b *wfLLMStreamBridge) Final() (string, error) {
	resp, err := b.inner.Final()
	if err != nil {
		return "", err
	}
	// Capture any tool_use blocks from the final response that weren't
	// surfaced as streaming events (some adapters batch them in Final).
	b.mu.Lock()
	for _, block := range resp.Content {
		if block.Type == "tool_use" && block.ToolUse != nil {
			// Deduplicate by ID to avoid double-counting streaming + final.
			alreadyCaptured := false
			for _, existing := range b.toolCalls {
				if existing.ID == block.ToolUse.ID {
					alreadyCaptured = true
					break
				}
			}
			if !alreadyCaptured {
				b.toolCalls = append(b.toolCalls, corewf.ToolUseCall{
					ID:    block.ToolUse.ID,
					Name:  block.ToolUse.Name,
					Input: []byte(block.ToolUse.Input),
				})
			}
		}
	}
	b.mu.Unlock()

	// Aggregate text content blocks from the response.
	var sb strings.Builder
	for _, block := range resp.Content {
		if block.Type == "text" {
			sb.WriteString(block.Text)
		}
	}
	return sb.String(), nil
}

// ToolCalls implements corewf.ToolCallStream. Must be called after
// the Events channel closes (i.e. after Final() has been called).
func (b *wfLLMStreamBridge) ToolCalls() []corewf.ToolUseCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.toolCalls) == 0 {
		return nil
	}
	out := make([]corewf.ToolUseCall, len(b.toolCalls))
	copy(out, b.toolCalls)
	return out
}

// Verify wfLLMStreamBridge satisfies both interfaces.
var _ corewf.LLMStream = (*wfLLMStreamBridge)(nil)
var _ corewf.ToolCallStream = (*wfLLMStreamBridge)(nil)

// ─── Tool discoverer adapter ───────────────────────────────────────────────────

// wfToolDiscovererAdapter bridges corellm.ToolDiscoverer onto
// corewf.ToolDiscoverer. It reuses the SAME discoverer the chat surface
// uses so model_turn steps share one catalog and one permission filter
// with chat — no new egress bypass (FR-002).
//
// The sessionID forwarded to the underlying discoverer is empty because
// workflow engine steps have no chat session context; the permission
// resolver falls back to the global policy in that case.
type wfToolDiscovererAdapter struct {
	inner corellm.ToolDiscoverer
}

func (a *wfToolDiscovererAdapter) Discover(ctx context.Context) ([]corewf.ToolSpec, error) {
	if a.inner == nil {
		return nil, nil
	}
	// Pass empty sessionID — workflows have no chat session.
	specs, err := a.inner.Tools(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]corewf.ToolSpec, 0, len(specs))
	for _, s := range specs {
		out = append(out, corewf.ToolSpec{
			Name:        s.Name,
			Description: s.Description,
			InputSchema: []byte(s.InputSchema),
		})
	}
	return out, nil
}

// ─── Tool dispatcher adapter ───────────────────────────────────────────────────

// wfToolDispatcherAdapter bridges toolloop.MCPPool onto
// corewf.ToolDispatcher. It dispatches through the same BuiltinPool
// the chat tool loop uses, gated by the SAME shared wfToolGate ladder
// wfMCPCallerAdapter applies (workflow-tool-permission-gate) — so the
// Cedar/permission/confirm-each path genuinely is shared between
// mcp_call and model_turn's tool loop, not merely the underlying pool
// object. Before wfToolGate existed this doc comment was aspirational:
// Dispatch called pool.Call directly with no permission check
// whatsoever, and the neighbouring slashToolDispatcherAdapter comment
// correctly called this out as "a bare pool.Call with no permission
// gate at all" — that description is now stale in the other
// direction and has been corrected at its own site.
type wfToolDispatcherAdapter struct {
	pool toolloop.MCPPool
	// gate — see wfMCPCallerAdapter's field doc. In production
	// (core/rpc/api.go) this is the SAME *wfToolGate instance wired
	// into wfMCPCallerAdapter, so mcp_call and model_turn dispatch
	// through one gate, not two independently-drifting copies.
	gate *wfToolGate
}

func (a *wfToolDispatcherAdapter) Dispatch(ctx context.Context, name string, input []byte) (string, bool, error) {
	if a.pool == nil {
		return "", true, fmt.Errorf("tool dispatcher not wired (no MCP pool)")
	}
	// Split the namespaced "server__tool" name back into (server, tool).
	server, tool := splitToolName(name)
	if err := a.gate.authorize(ctx, toolloop.SessionIDFromContext(ctx), server, tool, toolloop.DisplayArgsJSON(input)); err != nil {
		return "", true, err
	}
	raw, err := a.pool.Call(ctx, server, tool, json.RawMessage(input))
	if err != nil {
		return "", true, err
	}
	// Unwrap JSON string result to plain text.
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, false, nil
	}
	return string(raw), false, nil
}

// splitToolName splits "server__tool" into ("server", "tool").
// Falls back to ("", name) when no separator is found.
func splitToolName(name string) (server, tool string) {
	const sep = "__"
	idx := strings.Index(name, sep)
	if idx < 0 {
		return "", name
	}
	return name[:idx], name[idx+len(sep):]
}

// ─── Tool caller adapter (tool_call step) ──────────────────────────────────────

// wfToolCallerAdapter bridges toolloop.MCPPool onto corewf.ToolCaller —
// the interface tool_call steps dispatch against
// (automation-actually-runs-01PMZ404 UNIT-6). Distinct from
// wfToolDispatcherAdapter above: that one satisfies corewf.ToolDispatcher
// for model_turn's bounded tool loop (Dispatch(ctx, name string, input
// []byte) (string, bool, error)); this one satisfies corewf.ToolCaller for
// a standalone tool_call step (Call(ctx, name string, args map[string]any)
// (corewf.ToolResult, error)) — same underlying pool, same wfToolGate
// ladder, different call shape because tool_call steps carry args as a
// map (already expanded via expandArgs), not pre-encoded bytes.
type wfToolCallerAdapter struct {
	pool toolloop.MCPPool
	// gate — the SAME *wfToolGate instance wired into wfMCPCallerAdapter
	// and wfToolDispatcherAdapter in production, so tool_call shares one
	// Cedar/permission/confirm-each path with mcp_call and model_turn
	// rather than opening a fourth, ungated one (spec D-5).
	gate *wfToolGate
}

func (a *wfToolCallerAdapter) Call(ctx context.Context, name string, args map[string]any) (corewf.ToolResult, error) {
	if a.pool == nil {
		return corewf.ToolResult{}, fmt.Errorf("tool caller not wired (no MCP pool)")
	}
	server, tool := splitToolName(name)
	if err := a.gate.authorize(ctx, toolloop.SessionIDFromContext(ctx), server, tool, toolloop.DisplayArgs(args)); err != nil {
		return corewf.ToolResult{}, err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return corewf.ToolResult{}, fmt.Errorf("tool_call %q: encode args: %w", name, err)
	}
	result, err := a.pool.Call(ctx, server, tool, json.RawMessage(raw))
	if err != nil {
		return corewf.ToolResult{}, err
	}
	// Unwrap a JSON string result to plain text, matching
	// wfToolDispatcherAdapter's convention.
	var s string
	if json.Unmarshal(result, &s) == nil {
		return corewf.ToolResult{Content: s}, nil
	}
	return corewf.ToolResult{Content: string(result)}, nil
}

// ─── Slash-command tool dispatcher adapter ─────────────────────────────────────

// slashToolDispatcherAdapter bridges slashcmd.ToolDispatcher onto the SAME
// pool + permission resolver + confirm-each apparatus a chat tool call
// uses (automation-actually-runs-01PMZ404 UNIT-4).
//
// Owner ruling G-2 (docs/escalation-register-2026-08-19.md Part 9,
// E-004): "namespaced tool names, JSON arguments, and the SAME
// confirm/Cedar path a chat tool call takes." The reason given: one
// permission story for the whole app — a slash command must not become
// a privilege-escalation route that reaches tools without the
// confirmation a chat tool call would trigger.
//
// This was deliberately NOT wfToolDispatcherAdapter's shape at the time
// this comment was written (a bare pool.Call with no permission gate at
// all) — that adapter served the workflow engine's mcp_call /
// model_turn steps, whose per-run containment was carved out as a
// DIFFERENT mission's scope (harness-self-attach-01PMHS01 WP04; see
// spec.md §4 non-goals for automation-actually-runs-01PMZ404). That gap
// closed under workflow-tool-permission-gate: both workflow dispatch
// paths now share the wfToolGate ladder defined below, applying the
// SAME perms → confirm-each → cedar.CheckTool sequence this adapter
// does, plus an unattended-run override this adapter's callers never
// need (a slash command is always attended — see wfToolGate's doc). A
// slash-invoked tool call is user- or model-initiated the same way a
// chat tool call is, so it gets the same ladder:
// PermissionResolver.Resolve (the SAME merged static+Cedar resolver
// chat uses — see core/rpc/api.go's newLLMStack) short-circuits an
// explicit Deny before anything dispatches, and a confirm_each verdict
// parks on the SAME *toolloop.ConfirmBus chat parks on — never a
// silent auto-allow, and never a locally-reinvented decision that could
// quietly diverge from chat's.
//
// The confirm-each ladder here intentionally omits kernelToolAdapter's
// rung 1 (the autonomy prompt-skip set): that knob is scoped to a
// chat TURN's resolved autonomy posture, which has no meaning for a
// directly-dispatched slash command. Skipping it can only make this
// path prompt in a case chat would have silently skipped — a strictly
// more conservative divergence, never a more permissive one.
//
// gate is the SAME process-singleton Cedar engine (a.cedarGate() in
// core/rpc/api.go) the chat tool path's PolicyGateAdapter.CheckTool
// consults (core/rpc/views/agentgraph/env_deps_policy.go). An
// independent review of PR #307 found that perms above only ever
// evaluates the coarse Action::"use_tool" family (via the merged
// resolver's Cedar-backed session-kind arm) — the finer-grained
// Action::"tool_exec" sibling, which default_policy.cedar:38-46
// explicitly invites a user to forbid per-tool ("Per-tool deny rules
// can be added by the user to lock down individual tools"), was never
// consulted on this path. DispatchTool's cedar.CheckTool call below
// closes that gap; see the comment there for why it is safe to add
// without also duplicating the use_tool leg.
type slashToolDispatcherAdapter struct {
	pool  toolloop.MCPPool
	perms toolloop.PermissionResolver
	gate  cedar.Gate

	// confirm-each collaborators — the SAME instances core/rpc/api.go
	// hands the chat runner's kernelToolAdapter (via chat.ConfirmDeps).
	confirm          *toolloop.ConfirmBus
	confirmEnabled   func() bool
	sessionGrants    *toolloop.SessionGrantCache
	persistGrants    toolloop.PersistentGrantStore
	headless         toolloop.HeadlessConfirmPolicy
	headlessExplicit bool
	auditEmitter     contextaudit.Emitter
	now              func() time.Time
}

// Compile-time witness: slashToolDispatcherAdapter satisfies the
// interface slashcmd.Dispatch.Run dispatches through.
var _ coreslashcmd.ToolDispatcher = (*slashToolDispatcherAdapter)(nil)

func (a *slashToolDispatcherAdapter) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// DispatchTool implements slashcmd.ToolDispatcher. toolName is the
// namespaced "server__tool" form — owner ruling G-2's "namespaced tool
// names" — the same convention wfToolDispatcherAdapter, the workflow
// tool_call step, and the chat kernel tool adapter all use.
// core/slashcmd.Validate now rejects a bare (non-namespaced) tool name
// at save time, so a malformed name reaching here is a defence-in-depth
// check, not the primary gate.
func (a *slashToolDispatcherAdapter) DispatchTool(ctx context.Context, toolName string, args []string) (string, error) {
	if a == nil || a.pool == nil {
		return "", fmt.Errorf("slash tool dispatch: no tool pool wired")
	}
	server, tool := splitToolName(toolName)
	if server == "" {
		return "", fmt.Errorf("slash tool dispatch: %q is not a namespaced tool name (want \"server__tool\")", toolName)
	}

	sessionID := toolloop.SessionIDFromContext(ctx)

	if a.perms != nil {
		v, err := a.perms.Resolve(ctx, sessionID, server, tool)
		if err != nil {
			return "", fmt.Errorf("slash tool dispatch: permission resolve: %w", err)
		}
		switch v.Policy {
		case toolloop.PolicyAutoAllow:
			// Fall through to dispatch.

		case toolloop.PolicyDeny:
			// The floor. Evaluated before any prompt, exactly like
			// kernelToolAdapter.dispatch — a denied call is never
			// surfaced as an approvable row.
			reason := v.Reason
			if reason == "" {
				reason = "denied by permission policy"
			}
			return "", fmt.Errorf("tool %q denied: %s", toolName, reason)

		case toolloop.PolicyConfirmEach:
			argsJSON, _ := json.Marshal(args)
			approved, denyReason, err := a.resolveConfirmEach(ctx, sessionID, server, tool, v.Reason, toolloop.DisplayArgsJSON(argsJSON))
			if err != nil {
				return "", fmt.Errorf("slash tool dispatch: tool confirmation: %w", err)
			}
			if !approved {
				return "", fmt.Errorf("tool %q denied: %s", toolName, denyReason)
			}

		default:
			// An unrecognised or empty policy string is a configuration
			// error and must not read as "allow" — the same rule
			// kernelToolAdapter.dispatch enforces for chat.
			return "", fmt.Errorf("tool %q denied: unrecognised permission policy %q", toolName, v.Policy)
		}
	}

	// The chat tool path's PolicyGateAdapter.CheckTool
	// (core/rpc/views/agentgraph/env_deps_policy.go) evaluates BOTH
	// Action::"use_tool" and the finer-grained Action::"tool_exec"
	// sibling from the SAME dispatch boundary
	// (core/agentgraph/exec_dispatch.go), in that order, propagating
	// the first Deny unwrapped. The perms ladder just above is this
	// path's use_tool-equivalent leg (its Cedar-backed session-kind
	// arm evaluates Action::"use_tool" with the real session context —
	// see cedarSessionKindResolver.Resolve); this call is the missing
	// second leg, evaluated immediately after in the same order.
	// Mirroring PolicyGateAdapter.CheckTool's failure semantics rather
	// than inventing a new one: cedar.CheckTool returns nil for a nil
	// gate (fail-open, matching every unwired test double that
	// constructs this adapter without one) and *cedar.PolicyDeniedError
	// on Deny, which %w preserves so cedar.IsPolicyDenied still
	// discriminates it from any other error this func returns.
	if err := cedar.CheckTool(ctx, a.gate, server, tool); err != nil {
		return "", fmt.Errorf("tool %q denied: %w", toolName, err)
	}

	// Owner ruling G-2's "JSON arguments": the []string tokens the slash
	// command's rendered args template produced are marshalled as a JSON
	// array — this is the []string -> json.RawMessage boundary
	// conversion the ruling calls out as "the part most likely to be got
	// wrong quietly", so it is driven from here (DispatchTool, the
	// model's actual entry point via kenaz__skill -> Dispatch.
	// RunModelInvoked -> Dispatch.Run), not from a helper nothing calls.
	argsJSON, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("slash tool dispatch: marshal args: %w", err)
	}

	raw, callErr := a.pool.Call(toolloop.WithSessionID(ctx, sessionID), server, tool, argsJSON)
	if callErr != nil {
		return "", callErr
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	return string(raw), nil
}

// resolveConfirmEach decides a `confirm_each` verdict for a slash-invoked
// tool call. It mirrors kernelToolAdapter.resolveConfirmEach
// (core/rpc/views/agentgraph/chat/kernel_tool_adapter.go) minus the
// autonomy prompt-skip rung (see the type doc), consulting the SAME
// collaborators — the SessionGrantCache, PersistentGrantStore,
// ConfirmBus, and headless policy chat's confirm-each ladder uses — so a
// tool that would prompt in chat also prompts here, and an "always
// allow" grant recorded from either surface is honoured by both.
//
// Returns (approved, denyReason, err). err is non-nil only when the
// confirmation itself could not be resolved (context cancelled while
// parked) — the caller must treat that as "did not dispatch", same as a
// deny.
func (a *slashToolDispatcherAdapter) resolveConfirmEach(
	ctx context.Context,
	sessionID, server, tool, reason string,
	displayArgs []toolloop.ConfirmArg,
) (approved bool, denyReason string, err error) {
	family := toolloop.ClassifyToolFamily(server, tool)

	// Settings.ConfirmEachEnabled() off => the prompt is never offered,
	// same as chat.
	if a.confirmEnabled != nil && !a.confirmEnabled() {
		a.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathToggleOff, Approved: true,
			Reason: "confirm-each disabled in Settings",
		})
		return true, "", nil
	}

	// Session grant — "allow for this session".
	if a.sessionGrants.Has(sessionID, server, tool) {
		a.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathSessionGrant, Approved: true,
			Reason: "session grant",
		})
		return true, "", nil
	}

	// Persisted grant — "always allow", consulted live so a revoke from
	// Settings takes effect immediately.
	if a.persistGrants != nil && a.persistGrants.HasGrant(server, tool) {
		a.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathPersistedGrant, Approved: true,
			Reason: "persisted allow rule",
		})
		return true, "", nil
	}

	// No prompt channel, or the deployment declared itself headless: the
	// SAME default-deny headless policy chat's ladder falls to.
	if a.confirm == nil || !a.confirm.HasChannel() || a.headlessExplicit {
		policy := a.headless
		if policy != toolloop.HeadlessAllow {
			policy = toolloop.HeadlessDeny
		}
		ok := policy == toolloop.HeadlessAllow
		policyReason := "no confirmation channel is attached; headless policy: " + string(policy)
		if a.headlessExplicit {
			policyReason = "deployment declared headless by operator; headless policy: " + string(policy)
		}
		a.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathHeadlessPolicy, Approved: ok,
			Reason: policyReason,
		})
		if !ok {
			return false, policyReason, nil
		}
		return true, "", nil
	}

	// Prompt: park on the SAME bus a chat tool call parks on.
	req := toolloop.ConfirmRequest{
		SessionID: sessionID,
		CallID:    toolloop.NewConfirmID("confirm"),
		BatchID:   toolloop.ConfirmBatchFromContext(ctx),
		Server:    server,
		Tool:      tool,
		Args:      displayArgs,
		Reason:    reason,
	}
	if req.BatchID == "" {
		req.BatchID = toolloop.NewConfirmID("batch")
	}

	decision, pendErr := a.confirm.Pending(ctx, req)
	if pendErr != nil {
		// Context cancellation or a caller bug — the call must not
		// dispatch, and (matching kernelToolAdapter) nothing was
		// decided, so nothing is audited.
		return false, "", pendErr
	}

	if decision.Approved {
		if decision.RememberSession {
			a.sessionGrants.Grant(sessionID, server, tool)
		}
		if decision.Persist && a.persistGrants != nil {
			_ = a.persistGrants.WriteGrant(server, tool)
		}
	}

	payloadReason := decision.Reason
	if !decision.Approved && payloadReason == "" {
		payloadReason = "not approved by user"
	}
	a.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
		SessionID: sessionID, CallID: req.CallID, BatchID: req.BatchID,
		Server: server, Tool: tool, Family: family,
		Path: contextaudit.ToolConfirmPathPrompted, Approved: decision.Approved,
		RememberSession: decision.Approved && decision.RememberSession,
		Reason:          payloadReason,
	})
	return decision.Approved, payloadReason, nil
}

// auditConfirm emits one KindToolConfirmDecision record. Never blocks
// the decision: a nil emitter is silence.
func (a *slashToolDispatcherAdapter) auditConfirm(ctx context.Context, p contextaudit.ToolConfirmDecisionPayload) {
	if a.auditEmitter == nil {
		return
	}
	contextaudit.MustEmit(ctx, a.auditEmitter, contextaudit.KindToolConfirmDecision, p, a.clock())
}

// ─── Shared workflow tool-dispatch gate ────────────────────────────────────

// wfToolGate is the permission-resolve → confirm-each → Cedar ladder
// shared by wfMCPCallerAdapter (mcp_call steps) and
// wfToolDispatcherAdapter (model_turn's tool loop) —
// workflow-tool-permission-gate. Before this type existed, BOTH
// workflow tool-dispatch paths called pool.Call directly with no
// Cedar/permission check whatsoever: a scheduled workflow could invoke
// any configured MCP tool, including write-capable ones, with no
// enforcement and no way for a user-authored `deny` rule to take
// effect. This closes that gap the same way UNIT-4 closed it for slash
// commands: reuse slashToolDispatcherAdapter's exact ladder (perms →
// confirm-each → cedar.CheckTool), not a locally-reinvented one that
// could quietly diverge from it.
//
// THE UNATTENDED QUESTION: a workflow can run with nobody present to
// answer a confirm_each prompt — dispatched from the scheduler, or
// from a "Run now" click, or (for the scheduler leg specifically) with
// literally no human anywhere near the app. Auto-allowing in that case
// would reproduce this exact bug under a new name; parking forever
// would hang the run. The answer already exists in this codebase for
// the identical problem on the chat surface: core/runposture
// (model-scheduled-jobs-01PMSJ01 WP05) marks a ctx "unattended", and
// kernel_tool_adapter.go's rung 5 makes that posture deny any
// confirm_each verdict unconditionally — even overriding a deployment
// configured HeadlessAllow, because "this whole deployment has no
// human anywhere" and "THIS run is unwatched" are different questions.
// resolveConfirmEach below applies the identical override. The other
// half of the wire is wfSchedDispatcher (core/rpc/wf_sched_dispatcher.go):
// it marks ctx unattended only for a cron tick (scheduled=true) — a
// human-clicked "Run now" (scheduled=false) and an inline /wf run from
// chat both stay attended, so a live confirm channel still gets a
// chance to prompt them.
//
// gate is the SAME process-singleton Cedar engine (a.cedarGate() in
// core/rpc/api.go) slashToolDispatcherAdapter.gate and the chat tool
// path's PolicyGateAdapter.CheckTool consult, closing the same
// Action::"tool_exec" gap UNIT-4 closed for slash (see
// slashToolDispatcherAdapter's doc for the PR #307 review finding).
//
// THE PARK BOUND (workflow-tool-permission-gate hang fix): an attended
// confirm_each park (RunNow, or an inline /wf run) has a live channel —
// HasChannel() is process-global, not per-view — but ConfirmToolModal.vue,
// the only surface that can answer it, used to mount exclusively inside
// SessionsView. Navigating to /workflows unmounted the modal's
// subscription while the goroutine stayed parked, so a user could click
// "Run now" from the Workflows view, having never opened Sessions, and
// hang the run forever with no visible way to resolve it — indistinguishable
// from the app freezing. Fix #1 (App.vue) makes the modal reachable from
// every route; this field is the defence-in-depth half: even a globally
// mounted modal does not guarantee anyone is looking, so the wait is
// bounded. confirm.go's ConfirmBus.Pending deliberately carries no
// deadline of its own ("there is no timeout ... do not add one") — that
// doctrine protects the chat/session pause, where a durable park is the
// whole point. This does not touch that registry; it mirrors
// core/rpc/views/elicit/api.go's OpenDialog, which wraps ctx with a
// caller-side context.WithTimeout before calling the (also
// deadline-free) elicitation registry's Park. See resolveConfirmEach's
// "prompt: park" branch and confirmWaitTimeout below. A fired timeout
// always resolves to a DENIAL (approved=false) — never a fallthrough to
// dispatch, and never surfaced as a bare context error the caller could
// mistake for "did not run for some unrelated reason."
type wfToolGate struct {
	perms toolloop.PermissionResolver
	gate  cedar.Gate

	// confirm-each collaborators — the SAME instances core/rpc/api.go
	// hands the chat runner's kernelToolAdapter and
	// slashToolDispatcherAdapter (via chat.ConfirmDeps).
	confirm          *toolloop.ConfirmBus
	confirmEnabled   func() bool
	sessionGrants    *toolloop.SessionGrantCache
	persistGrants    toolloop.PersistentGrantStore
	headless         toolloop.HeadlessConfirmPolicy
	headlessExplicit bool
	auditEmitter     contextaudit.Emitter
	now              func() time.Time

	// confirmTimeout bounds an attended confirm_each park's wait on
	// g.confirm.Pending — see confirmWaitTimeout. Zero (the value every
	// production construction site in core/rpc/api.go leaves it at)
	// means "use defaultWorkflowConfirmTimeout"; tests override it to
	// avoid actually waiting out the production duration.
	confirmTimeout time.Duration
}

// defaultWorkflowConfirmTimeout bounds how long an attended workflow
// confirm_each park waits for an answer before denying by construction.
// Ten minutes matches the existing precedent for exactly this class of
// problem: core/rpc/views/elicit/api.go's OpenDialog applies the same
// dialogTimeout to kenaz__ask_user_question's park for the identical
// reason (a human may not be watching the instant the pause starts, but
// must not be made to hang forever either). It is long enough for
// someone to notice the now-global ConfirmToolModal affordance (fix #1)
// and act on it, short enough that a genuinely unattended click does not
// tie up the run indefinitely.
const defaultWorkflowConfirmTimeout = 10 * time.Minute

// confirmWaitTimeout returns the bound applied before g.confirm.Pending
// is allowed to block — see wfToolGate's "THE PARK BOUND" doc.
func (g *wfToolGate) confirmWaitTimeout() time.Duration {
	if g.confirmTimeout > 0 {
		return g.confirmTimeout
	}
	return defaultWorkflowConfirmTimeout
}

func (g *wfToolGate) clock() time.Time {
	if g == nil || g.now == nil {
		return time.Now()
	}
	return g.now()
}

// authorize resolves the permission ladder + confirm-each ladder +
// Cedar tool_exec check for (server, tool), mirroring
// slashToolDispatcherAdapter.DispatchTool's sequence exactly (perms →
// confirm-each → cedar.CheckTool). A nil gate fails open — matching
// cedar.CheckTool's own nil-gate convention — so test doubles that
// construct wfMCPCallerAdapter / wfToolDispatcherAdapter without a
// gate keep their prior (ungated) behaviour; every production
// construction site (core/rpc/api.go) always supplies one.
//
// displayArgs are the call's arguments as an approval prompt shows them
// (toolloop.DisplayArgs); nil when the caller has none.
func (g *wfToolGate) authorize(ctx context.Context, sessionID, server, tool string, displayArgs []toolloop.ConfirmArg) error {
	if g == nil {
		return nil
	}

	if g.perms != nil {
		v, err := g.perms.Resolve(ctx, sessionID, server, tool)
		if err != nil {
			return fmt.Errorf("workflow tool dispatch: permission resolve: %w", err)
		}
		switch v.Policy {
		case toolloop.PolicyAutoAllow:
			// Fall through to the Cedar check below.

		case toolloop.PolicyDeny:
			reason := v.Reason
			if reason == "" {
				reason = "denied by permission policy"
			}
			return fmt.Errorf("tool %q denied: %s", server+"__"+tool, reason)

		case toolloop.PolicyConfirmEach:
			approved, denyReason, err := g.resolveConfirmEach(ctx, sessionID, server, tool, v.Reason, displayArgs)
			if err != nil {
				return fmt.Errorf("workflow tool dispatch: tool confirmation: %w", err)
			}
			if !approved {
				return fmt.Errorf("tool %q denied: %s", server+"__"+tool, denyReason)
			}

		default:
			// An unrecognised or empty policy string is a configuration
			// error and must not read as "allow" — the same rule
			// kernelToolAdapter.dispatch and slashToolDispatcherAdapter
			// enforce.
			return fmt.Errorf("tool %q denied: unrecognised permission policy %q", server+"__"+tool, v.Policy)
		}
	}

	if err := cedar.CheckTool(ctx, g.gate, server, tool); err != nil {
		return fmt.Errorf("tool %q denied: %w", server+"__"+tool, err)
	}
	return nil
}

// resolveConfirmEach mirrors slashToolDispatcherAdapter.resolveConfirmEach
// (and, one layer further, kernelToolAdapter.resolveConfirmEach in
// core/rpc/views/agentgraph/chat), with one addition: an unattended run
// (runposture.IsUnattended) denies unconditionally at the headless
// rung, exactly like kernel_tool_adapter.go's rung 5 — see wfToolGate's
// doc for why.
//
// Returns (approved, denyReason, err). err is non-nil only when the
// confirmation itself could not be resolved (context cancelled while
// parked) — the caller must treat that as "did not dispatch", same as
// a deny.
func (g *wfToolGate) resolveConfirmEach(
	ctx context.Context,
	sessionID, server, tool, reason string,
	displayArgs []toolloop.ConfirmArg,
) (approved bool, denyReason string, err error) {
	family := toolloop.ClassifyToolFamily(server, tool)

	// Settings.ConfirmEachEnabled() off => the prompt is never offered,
	// same as chat and slash.
	if g.confirmEnabled != nil && !g.confirmEnabled() {
		g.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathToggleOff, Approved: true,
			Reason: "confirm-each disabled in Settings",
		})
		return true, "", nil
	}

	// Session grant — "allow for this session". sessionID is typically
	// empty for a scheduled/RunNow dispatch (no session), which is a
	// stable, intentional key — matching wfToolDiscovererAdapter's own
	// "workflows have no chat session, fall back to the global policy"
	// convention — rather than a bug.
	if g.sessionGrants.Has(sessionID, server, tool) {
		g.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathSessionGrant, Approved: true,
			Reason: "session grant",
		})
		return true, "", nil
	}

	// Persisted grant — "always allow", consulted live so a revoke from
	// Settings takes effect immediately.
	if g.persistGrants != nil && g.persistGrants.HasGrant(server, tool) {
		g.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathPersistedGrant, Approved: true,
			Reason: "persisted allow rule",
		})
		return true, "", nil
	}

	// Headless / unattended. Three ways in: no prompt channel is
	// attached, the operator explicitly declared the deployment
	// headless, or this specific run is unattended (runposture — see
	// wfToolGate's doc). Auto-allowing was the bug this type exists to
	// close; the default is deny.
	unattended := runposture.IsUnattended(ctx)
	if unattended || g.confirm == nil || !g.confirm.HasChannel() || g.headlessExplicit {
		policy := g.headless
		if unattended {
			// A per-run unattended posture always denies, regardless of
			// the DEPLOYMENT's configured headless-allow policy —
			// HeadlessAllow answers "does this whole deployment have a
			// human anywhere," not "is THIS scheduled run attended."
			policy = toolloop.HeadlessDeny
		}
		if policy != toolloop.HeadlessAllow {
			policy = toolloop.HeadlessDeny
		}
		ok := policy == toolloop.HeadlessAllow
		policyReason := "no confirmation channel is attached; headless policy: " + string(policy)
		if unattended {
			policyReason = "unattended workflow run (scheduled dispatch): confirm_each denies by construction"
		} else if g.headlessExplicit {
			policyReason = "deployment declared headless by operator; headless policy: " + string(policy)
		}
		g.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
			SessionID: sessionID, Server: server, Tool: tool, Family: family,
			Path: contextaudit.ToolConfirmPathHeadlessPolicy, Approved: ok,
			Reason: policyReason,
		})
		if !ok {
			return false, policyReason, nil
		}
		return true, "", nil
	}

	// Prompt: park on the SAME bus a chat/slash tool call parks on.
	req := toolloop.ConfirmRequest{
		SessionID: sessionID,
		CallID:    toolloop.NewConfirmID("confirm"),
		BatchID:   toolloop.ConfirmBatchFromContext(ctx),
		Server:    server,
		Tool:      tool,
		Args:      displayArgs,
		Reason:    reason,
	}
	if req.BatchID == "" {
		req.BatchID = toolloop.NewConfirmID("batch")
	}

	// THE PARK BOUND — see wfToolGate's type doc. g.confirm.Pending
	// itself never times out (confirm.go's ConfirmBus is deliberately
	// deadline-free); this caller-side context.WithTimeout is what
	// keeps an unanswered workflow park from blocking forever. Mirrors
	// core/rpc/views/elicit/api.go's OpenDialog exactly: the registry
	// stays timeout-free, the caller bounds its own wait.
	confirmCtx, cancel := context.WithTimeout(ctx, g.confirmWaitTimeout())
	defer cancel()

	decision, pendErr := g.confirm.Pending(confirmCtx, req)
	if pendErr != nil {
		if errors.Is(pendErr, context.DeadlineExceeded) {
			// Nobody answered within the bound. This is a DENIAL, not a
			// bare context error the caller could mistake for "did not
			// run for some unrelated reason" — it must read clearly in
			// run history, and it must never be treated as approval.
			timeoutReason := fmt.Sprintf(
				"no one answered the tool confirmation within %s; denying rather than hanging the run indefinitely",
				g.confirmWaitTimeout(),
			)
			g.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
				SessionID: sessionID, CallID: req.CallID, BatchID: req.BatchID,
				Server: server, Tool: tool, Family: family,
				Path: contextaudit.ToolConfirmPathPrompted, Approved: false,
				Reason: timeoutReason,
			})
			return false, timeoutReason, nil
		}
		// Context cancellation from the OUTER run (stopped by the user,
		// session torn down) or a caller bug — the call must not
		// dispatch, and (matching kernelToolAdapter) nothing was
		// decided, so nothing is audited.
		return false, "", pendErr
	}

	if decision.Approved {
		if decision.RememberSession {
			g.sessionGrants.Grant(sessionID, server, tool)
		}
		if decision.Persist && g.persistGrants != nil {
			_ = g.persistGrants.WriteGrant(server, tool)
		}
	}

	payloadReason := decision.Reason
	if !decision.Approved && payloadReason == "" {
		payloadReason = "not approved by user"
	}
	g.auditConfirm(ctx, contextaudit.ToolConfirmDecisionPayload{
		SessionID: sessionID, CallID: req.CallID, BatchID: req.BatchID,
		Server: server, Tool: tool, Family: family,
		Path: contextaudit.ToolConfirmPathPrompted, Approved: decision.Approved,
		RememberSession: decision.Approved && decision.RememberSession,
		Reason:          payloadReason,
	})
	return decision.Approved, payloadReason, nil
}

// auditConfirm emits one KindToolConfirmDecision record. Never blocks
// the decision: a nil emitter is silence.
func (g *wfToolGate) auditConfirm(ctx context.Context, p contextaudit.ToolConfirmDecisionPayload) {
	if g.auditEmitter == nil {
		return
	}
	contextaudit.MustEmit(ctx, g.auditEmitter, contextaudit.KindToolConfirmDecision, p, g.clock())
}

// ─── Notify audit bridge ────────────────────────────────────────────────────────

// wfNotifyAuditBridge satisfies corewf.AuditEmitter (Deps.Audit) —
// automation-actually-runs-01PMZ404 UNIT-8. Before this, Deps.Audit was
// never assigned in production, so notifyRunner.emitSent's call to
// EmitNotifySent (core/workflows/runners_notify.go:149) was always a
// silent no-op: `notify` is the only workflow step kind that reaches
// outside the process (OS notification, Slack, email, push) and it was
// the only one with no audit trail.
//
// Modelled on acpAuditBridge / searchAuditEmitter (core/rpc/api.go):
// forwards through contextaudit.Emit so the ring entry carries a real
// Kind (KindWorkflowNotifySent) and a marshalled payload, then renders
// target+title into Entry.Trailing as a deterministic "k=v k=v" string
// (searchAuditEmitter's convention) rather than an opaque byte count —
// target and the CALLER-truncated title are not privacy-sensitive on
// their own (the body is what must never appear, and EmitNotifySent's
// signature has no body parameter to leak in the first place).
type wfNotifyAuditBridge struct {
	impl *audit.API
}

// Emit implements contextaudit.Emitter, the shape EmitNotifySent below
// forwards through so the entry carries a real Kind + marshalled
// payload rather than a hand-built string.
func (b *wfNotifyAuditBridge) Emit(_ context.Context, ev contextaudit.Event) error {
	if b == nil || b.impl == nil {
		return nil
	}
	var p contextaudit.WorkflowNotifySentPayload
	_ = json.Unmarshal(ev.Payload, &p)
	b.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("wf-notify-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "WORKFLOW",
		Subject:   string(ev.Kind),
		Trailing:  fmt.Sprintf("target=%s title=%s", p.Target, p.Title),
	})
	return nil
}

// EmitNotifySent implements corewf.AuditEmitter.
func (b *wfNotifyAuditBridge) EmitNotifySent(ctx context.Context, target, title string) error {
	return contextaudit.Emit(ctx, b, contextaudit.KindWorkflowNotifySent,
		contextaudit.WorkflowNotifySentPayload{Target: target, Title: title}, time.Now().UTC())
}
