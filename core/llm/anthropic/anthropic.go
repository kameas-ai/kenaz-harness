package anthropic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	llm "github.com/kameas-ai/kenaz-harness/core/llm"
	"github.com/kameas-ai/kenaz-harness/core/llm/capabilities"
	"github.com/kameas-ai/kenaz-harness/core/llm/httpx"
)

// Kind is the canonical provider kind for the Anthropic adapter. It
// matches the ProviderProfile.Kind value used in profile manifests and
// the capability catalog filename (core/llm/capabilities/data/anthropic.yaml).
const Kind = "anthropic"

// Default values for the wire transport. Operators can override the
// endpoint via ProviderProfile.Endpoint and the API version via the
// per-request Params map ("api_version" key).
const (
	defaultEndpoint   = "https://api.anthropic.com/v1/messages"
	defaultAPIVersion = "2023-06-01"
)

// Option configures an Adapter at construction time. Tests inject a
// custom http.Client (httptest.Server) and a fixed clock; production
// passes nil for both and gets the stdlib defaults.
type Option func(*Adapter)

// WithHTTPClient sets the underlying HTTP client. The client should
// have NO request-level timeout — the adapter relies on context
// cancellation so that a long-running stream is not killed mid-flight.
func WithHTTPClient(c *http.Client) Option {
	return func(a *Adapter) {
		if c != nil {
			a.httpc = c
		}
	}
}

// WithEndpoint overrides the Messages API URL. Useful for fixtures
// served from httptest and for self-hosted gateways that proxy the
// public API surface.
func WithEndpoint(u string) Option {
	return func(a *Adapter) {
		if u != "" {
			a.endpoint = u
		}
	}
}

// WithAPIVersion overrides the anthropic-version header value.
func WithAPIVersion(v string) Option {
	return func(a *Adapter) {
		if v != "" {
			a.apiVersion = v
		}
	}
}

// WithCatalog overrides the capability catalog. By default the adapter
// loads the embedded catalog at construction; tests inject a fixture
// catalog when they need bespoke advertised capabilities.
func WithCatalog(cat *capabilities.Catalog) Option {
	return func(a *Adapter) {
		if cat != nil {
			a.cat = cat
		}
	}
}

// Adapter is the Anthropic ProviderAdapter implementation.
type Adapter struct {
	httpc      *http.Client
	endpoint   string
	apiVersion string
	cat        *capabilities.Catalog
	// cacheGuard is the per-model cache_control degrade state, shared by
	// every profile of this adapter.
	cacheGuard llm.PromptCacheGuard
}

// New constructs an Adapter. Failures are limited to the embedded
// capability catalog load which is generally a programming error
// (corrupt embed). In that case New falls back to a nil catalog and
// Capabilities() returns the connector's "unknown_provider_default"
// descriptor — the registry's CapabilityGate will still gate vision /
// reasoning for unknown models, so the failure is non-fatal.
func New(opts ...Option) *Adapter {
	a := &Adapter{
		httpc:      &http.Client{Transport: httpx.DefaultTransport()}, // no Timeout — context drives lifetime
		endpoint:   defaultEndpoint,
		apiVersion: defaultAPIVersion,
	}
	if cat, err := capabilities.LoadDefault(); err == nil {
		a.cat = cat
	}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// Kind returns the canonical provider kind ("anthropic").
func (a *Adapter) Kind() string { return Kind }

// ListModels implements llm.ModelLister. It calls Anthropic's /v1/models
// endpoint with the supplied API key and returns the parsed list. The
// caller (rpc layer) zeros the cred buffer before this method's frame
// returns so the plaintext key never lingers.
//
// The endpoint URL is derived from the adapter's configured Messages
// URL by replacing the trailing "/messages" with "/models" so a
// custom endpoint (httptest fixture, self-hosted gateway) is honoured.
func (a *Adapter) ListModels(ctx context.Context, cred []byte) ([]llm.ModelInfo, error) {
	if len(cred) == 0 {
		return nil, errors.New("anthropic: empty credential")
	}
	url := modelsURL(a.endpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("anthropic: build models request: %w", llm.RedactURLError(err))
	}
	req.Header.Set("x-api-key", string(cred))
	req.Header.Set("anthropic-version", a.apiVersion)
	req.Header.Set("accept", "application/json")
	resp, err := a.httpc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("anthropic: list models: %w", llm.RedactURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("anthropic: list models: HTTP %d: %s", resp.StatusCode, llm.ProviderErrorMessage(body, llm.RequestSecrets(url, cred)...))
	}
	var doc modelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("anthropic: parse models response: %w", err)
	}
	out := make([]llm.ModelInfo, 0, len(doc.Data))
	for _, m := range doc.Data {
		display := m.DisplayName
		if display == "" {
			display = m.ID
		}
		cw := 0
		if a.cat != nil {
			cw = a.cat.ContextWindow(Kind, m.ID)
		}
		out = append(out, llm.ModelInfo{
			ID:            m.ID,
			DisplayName:   display,
			ContextWindow: cw,
		})
	}
	return out, nil
}

// TestKey implements llm.KeyTester. It verifies cred by calling ListModels
// with a 5-second internal deadline and returning nil iff the provider
// responds 200 + at least one model entry.
//
// provider-keychain-rotation-01KQ8TD9 WP02.
func (a *Adapter) TestKey(ctx context.Context, cred []byte) error {
	if len(cred) == 0 {
		return &llm.ErrAuth{Status: 0, Message: "anthropic: empty credential"}
	}
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	models, err := a.ListModels(tctx, cred)
	if err != nil {
		return err
	}
	if len(models) == 0 {
		return &llm.ErrInvalidRequest{Status: 200, Message: "anthropic: key accepted but returned empty model list"}
	}
	return nil
}

// Compile-time assertion: Adapter implements llm.KeyTester.
var _ llm.KeyTester = (*Adapter)(nil)

// modelsResponse mirrors the JSON shape Anthropic returns from /v1/models.
type modelsResponse struct {
	Data []struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
		Type        string `json:"type"`
	} `json:"data"`
}

// modelsURL derives the /models URL from the configured /messages URL.
// Production: "https://api.anthropic.com/v1/messages" → ".../v1/models".
// Custom endpoints that don't end in "/messages" get "/models" appended.
func modelsURL(messagesURL string) string {
	if strings.HasSuffix(messagesURL, "/messages") {
		return strings.TrimSuffix(messagesURL, "/messages") + "/models"
	}
	return strings.TrimRight(messagesURL, "/") + "/models"
}

// Capabilities reports the (provider, model) descriptor.
func (a *Adapter) Capabilities(model string) llm.CapabilityDescriptor {
	if a.cat == nil {
		// Safe baseline: streaming + usage_reporting on, everything else
		// off. Mirrors capabilities.Catalog.Describe's unknown-provider path.
		return llm.CapabilityDescriptor{
			Provider: Kind, Model: model,
			Supported: map[llm.Capability]bool{
				llm.CapStreaming:      true,
				llm.CapUsageReporting: true,
			},
			Notes: map[llm.Capability]string{
				llm.CapStreaming: "catalog_unavailable",
			},
		}
	}
	return a.cat.Describe(Kind, model)
}

// Compile-time assertion: *Adapter satisfies llm.ProviderAdapter.
var _ llm.ProviderAdapter = (*Adapter)(nil)

// PlacesSystemVolatile implements llm.SystemVolatileAdapter: the request
// body places SystemVolatile in a system block after the cache marker.
func (a *Adapter) PlacesSystemVolatile() {}

var _ llm.SystemVolatileAdapter = (*Adapter)(nil)

// cacheLevel is the marking level for a request to model.
func (a *Adapter) cacheLevel(profileID, model string) llm.PromptCacheLevel {
	if !llm.SupportsPromptCache(Kind, model) {
		return llm.CacheMarkNone
	}
	return a.cacheGuard.Level(profileID, model)
}

// Compile-time assertion: *Adapter satisfies llm.StructuredOutputAdapter.
var _ llm.StructuredOutputAdapter = (*Adapter)(nil)

// ApplyResponseFormat implements llm.StructuredOutputAdapter. It translates
// req.ResponseFormat into the Anthropic Messages API wire shape:
//
//   - Mode="json"        → appends JSON-only instruction to system prompt.
//   - Mode="json_schema" → injects a synthetic tool "_structured_output"
//     whose input_schema is the caller-supplied JSON schema, and forces
//     tool_choice: {type: "tool", name: "_structured_output"}. This is
//     Anthropic's recommended workaround for structured-output without a
//     native response_format field.
//   - Mode="grammar"     → ErrUnsupportedFormat (cloud provider, no GBNF).
//
// The synthetic tool name "_structured_output" is chosen to be unlikely
// to collide with real tool names; real tools remain in the catalog.
// (structured-output-and-grammar-01KX5R8A WP03a)
func (a *Adapter) ApplyResponseFormat(req *llm.GenerationRequest, wireBody map[string]any) error {
	if req == nil || req.ResponseFormat == nil {
		return nil
	}
	rf := req.ResponseFormat
	switch rf.Mode {
	case "json":
		// Append a JSON-only instruction to the system string.
		const jsonInstruction = "\n\nRespond with valid JSON only. Do not include any text before or after the JSON."
		if sys, ok := wireBody["system"].(string); ok {
			wireBody["system"] = sys + jsonInstruction
		} else {
			wireBody["system"] = strings.TrimPrefix(jsonInstruction, "\n\n")
		}
	case "json_schema":
		if model, _ := wireBody["model"].(string); adaptiveThinking(model) != capabilities.AdaptiveThinkingNone {
			return applySchemaUnforced(wireBody, rf.Schema, "_structured_output")
		}
		// Parse the schema; default to open object schema if nil.
		var schema any = map[string]any{"type": "object"}
		if len(rf.Schema) > 0 {
			if err := json.Unmarshal(rf.Schema, &schema); err != nil {
				return fmt.Errorf("anthropic: response_format schema parse: %w", err)
			}
		}
		// Inject synthetic tool.
		syntheticTool := map[string]any{
			"name":         "_structured_output",
			"description":  "Return your response as a JSON object matching the required schema.",
			"input_schema": schema,
		}
		// Append to existing tools (if any).
		var tools []any
		if existing, ok := wireBody["tools"].([]map[string]any); ok {
			for _, t := range existing {
				tools = append(tools, t)
			}
		}
		tools = append(tools, syntheticTool)
		wireBody["tools"] = tools
		// Force tool_choice to the synthetic tool.
		wireBody["tool_choice"] = map[string]any{
			"type": "tool",
			"name": "_structured_output",
		}
	case "grammar":
		return &llm.ErrUnsupportedFormat{Provider: Kind, Model: "", Mode: rf.Mode}
	default:
		// Unknown mode — treat as no-op.
	}
	return nil
}

// Stream opens an SSE connection to the Messages API and returns a
// llm.Stream that pumps StreamEvent values to the caller.
//
// Lifetime / cancellation contract:
//   - The HTTP request is created with ctx so that ctx.Done() severs
//     the connection.
//   - The returned Stream additionally exposes Cancel() which calls
//     the request's cancel function (req.Body.Close path) to terminate
//     the stream from outside the original ctx scope.
//   - cred is the resolved API-key bytes; the adapter uses them only
//     to set the x-api-key header and never logs them.
func (a *Adapter) Stream(ctx context.Context, req llm.GenerationRequest, prof llm.ProviderProfile, cred []byte) (llm.Stream, error) {
	if len(cred) == 0 {
		return nil, &llm.ErrAuth{Status: 0, Message: "anthropic: empty credential bytes"}
	}

	level := a.cacheLevel(prof.ID, prof.Model)
	body, err := buildRequestBodyAt(req, prof, level)
	if err != nil {
		return nil, &llm.ErrInvalidRequest{Status: 0, Message: err.Error()}
	}

	endpoint := a.endpoint
	if prof.Endpoint != "" {
		endpoint = prof.Endpoint
	}
	apiVersion := a.apiVersion
	if v, ok := req.Params["api_version"].(string); ok && v != "" {
		apiVersion = v
	}

	var (
		resp   *http.Response
		cancel context.CancelFunc
	)
	for {
		resp, cancel, err = a.post(ctx, endpoint, apiVersion, cred, body)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusOK {
			break
		}
		// Drain a small body so we have a redaction-safe error message.
		bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		cancel()
		// A rejected cache marker degrades this model's marking and
		// resends; the call itself does not fail over it.
		next, retry := a.cacheGuard.Rejected(Kind, prof.ID, prof.Model, req, level, resp.StatusCode, bodySnippet)
		if !retry {
			return nil, classifyStatus(resp.StatusCode, bodySnippet, llm.RequestSecrets(endpoint, cred)...)
		}
		level = next
		if body, err = buildRequestBodyAt(req, prof, level); err != nil {
			return nil, &llm.ErrInvalidRequest{Status: 0, Message: err.Error()}
		}
	}

	// Determine the synthetic tool name for response normalization (WP04).
	// When the request uses JSONMode or ResponseFormat json_schema, the
	// response will contain a tool_use block that should be unwrapped to text.
	syntheticName := ""
	if req.ResponseFormat != nil && req.ResponseFormat.Mode == "json_schema" {
		syntheticName = "_structured_output"
	} else if req.JSONMode != nil && req.JSONMode.Enabled && len(req.JSONMode.Schema) > 0 {
		if req.JSONMode.Name != "" {
			syntheticName = "_" + req.JSONMode.Name
		} else {
			syntheticName = "_structured_output"
		}
	}

	s := &stream{
		resp:              resp,
		cancel:            cancel,
		events:            make(chan llm.StreamEvent, 16),
		done:              make(chan struct{}),
		syntheticToolName: syntheticName,
		meta:              llm.CallMeta{RequestID: resp.Header.Get("request-id")},
	}
	go s.pump()
	return s, nil
}

// post sends one Messages API request. The returned cancel severs the
// stream: it fires on ctx.Done or when the caller calls it, so Cancel()
// works after ctx's scope ends.
func (a *Adapter) post(ctx context.Context, endpoint, apiVersion string, cred, body []byte) (*http.Response, context.CancelFunc, error) {
	streamCtx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-ctx.Done():
			cancel()
		case <-streamCtx.Done():
		}
	}()

	httpReq, err := http.NewRequestWithContext(streamCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, nil, &llm.ErrInvalidRequest{Status: 0, Message: llm.RedactURLError(err).Error()}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("anthropic-version", apiVersion)
	// net/http keeps the header value as a string; this is the boundary
	// where the credential bytes become one. The registry's auditedStream
	// zeroizes its own copy on Final/Cancel.
	httpReq.Header.Set("x-api-key", string(cred))

	resp, err := a.httpc.Do(httpReq)
	if err != nil {
		cancel()
		// Network failures are transient; the retry middleware decides
		// whether to retry within its budget.
		return nil, nil, llm.NewTransportError("", err)
	}
	return resp, cancel, nil
}

// classifyStatus delegates to the canonical top-level
// llm.ClassifyStatus (WP01 of provider-implementation-uniformity-01KQ8V4F).
// Kept as a thin package-local alias so call sites don't need updating;
// removed entirely in WP10.
func classifyStatus(status int, body []byte, secrets ...string) error {
	return llm.ClassifyStatus(status, body, secrets...)
}

// buildRequestBody constructs the JSON body for the Messages API.
//
// The Messages API shape (relevant subset):
//
//	{
//	  "model": "claude-sonnet-4-5",
//	  "system": "...",
//	  "messages": [
//	    {"role": "user", "content": [{"type":"text","text":"hi"}]},
//	    ...
//	  ],
//	  "tools": [{"name":"...","description":"...","input_schema":{...}}],
//	  "max_tokens": 1024,
//	  "stream": true,
//	  "temperature": 0.7,
//	  ...
//	}
//
// buildRequestBody sends no cache marker; Stream uses buildRequestBodyAt
// with the adapter's current marking level.
func buildRequestBody(req llm.GenerationRequest, prof llm.ProviderProfile) ([]byte, error) {
	return buildRequestBodyAt(req, prof, llm.CacheMarkNone)
}

// buildRequestBodyAt builds the Messages API body with cache markers at
// level: the stable system block gets cache_control at CacheMarkAll and
// CacheMarkSystemOnly, the last stable tool at CacheMarkAll only.
// req.SystemVolatile follows the marked system block as its own block,
// or is appended to the system string when nothing is marked.
func buildRequestBodyAt(req llm.GenerationRequest, prof llm.ProviderProfile, level llm.PromptCacheLevel) ([]byte, error) {
	out := map[string]any{
		"model":  prof.Model,
		"stream": true,
	}

	// max_tokens is required by the Messages API. Default to a generous
	// but bounded value so the v1 adapter never sends a request the API
	// rejects up front.
	maxTokens := 1024
	if v, ok := req.Params["max_tokens"]; ok {
		if i, ok := numToInt(v); ok && i > 0 {
			maxTokens = i
		}
	} else if v, ok := prof.Defaults["max_tokens"]; ok {
		if i, ok := numToInt(v); ok && i > 0 {
			maxTokens = i
		}
	}
	out["max_tokens"] = maxTokens

	adaptive := adaptiveThinking(prof.Model)

	// Optional sampling knobs surfaced through Params. Adaptive-thinking
	// models reject them.
	if adaptive == capabilities.AdaptiveThinkingNone {
		for _, key := range []string{"temperature", "top_p", "top_k"} {
			if v, ok := req.Params[key]; ok {
				out[key] = v
			} else if v, ok := prof.Defaults[key]; ok {
				out[key] = v
			}
		}
	}

	// StopSequences (model-request-path-live-01PMDL01 WP05): typed field
	// on GenerationRequest maps onto Anthropic's stop_sequences.
	if len(req.StopSequences) > 0 {
		out["stop_sequences"] = req.StopSequences
	}

	// Reasoning (extended thinking) — model-request-path-live-01PMDL01
	// WP06. Anthropic's `thinking` param takes a discriminated union;
	// "enabled" mode requires a non-zero budget_tokens strictly less than
	// max_tokens. Capability gating (does this model support reasoning?)
	// happens one layer up, in the registry's CapabilityGate — which
	// refuses the request before the adapter is ever called when the
	// model's capability record has reasoning=false — mirroring how
	// azure/adapter.go and gemini/wire.go wire req.Reasoning without an
	// inline capability check of their own. Models that only take adaptive
	// thinking go through applyAdaptiveThinking instead.
	if adaptive != capabilities.AdaptiveThinkingNone {
		applyAdaptiveThinking(out, req.Reasoning, adaptive, maxTokens, modelMaxOutput(prof.Model))
	} else if req.Reasoning != nil && req.Reasoning.Enabled && req.Reasoning.BudgetTokens > 0 {
		budget, mt := thinkingBudget(req.Reasoning.BudgetTokens, maxTokens, modelMaxOutput(prof.Model))
		if budget > 0 {
			maxTokens = mt
			out["max_tokens"] = maxTokens
			out["thinking"] = map[string]any{
				"type":          "enabled",
				"budget_tokens": budget,
			}
		}
	}

	// system: a single string at top-level (Anthropic's contract). We
	// merge a dedicated System field with any role=system messages for
	// convenience — RoleSystem in the connector represents either form.
	systemParts := []string{}
	if req.System != "" {
		systemParts = append(systemParts, req.System)
	}

	msgs := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		if m.Role == llm.RoleSystem {
			for _, c := range m.Content {
				if c.Type == "text" || c.Type == "" {
					if c.Text != "" {
						systemParts = append(systemParts, c.Text)
					}
				}
			}
			continue
		}
		role := string(m.Role)
		if role == "" {
			role = string(llm.RoleUser)
		}
		// Anthropic uses "user" / "assistant"; tool messages are folded
		// into user-role messages with a tool_result content block.
		// Anthropic accepts either a plain string or an array of typed
		// content blocks. We pick the string form when every block is
		// text so the legacy text-only wire shape is preserved.
		var content any
		if isAllText(m.Content) {
			content = m.Text()
		} else {
			content = convertContent(m.Content)
		}
		converted := map[string]any{
			"role":    role,
			"content": content,
		}
		if m.Role == llm.RoleTool {
			converted["role"] = "user"
		}
		msgs = append(msgs, converted)
	}
	if len(systemParts) > 0 {
		out["system"] = strings.Join(systemParts, "\n\n")
	}
	out["messages"] = msgs

	// Tools — basic shape (FR-006).
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			entry := map[string]any{
				"name":        t.Name,
				"description": t.Description,
			}
			if len(t.InputSchema) > 0 {
				var schema any
				if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
					return nil, fmt.Errorf("anthropic: tool %q input_schema: %w", t.Name, err)
				}
				entry["input_schema"] = schema
			} else {
				// Anthropic requires a JSON Schema object. An empty
				// tool spec is rejected by the API, so we default to an
				// open object schema.
				entry["input_schema"] = map[string]any{"type": "object"}
			}
			tools = append(tools, entry)
		}
		out["tools"] = tools
	}

	// The JSON-output instruction ResponseFormat / JSONMode append to the
	// system string is per-request output shaping: it is split off below
	// and sent last, after the per-call segment, not in the cached prefix.
	baseSystem, _ := out["system"].(string)

	// Apply ResponseFormat if set (structured-output-and-grammar-01KX5R8A WP03a).
	if req.ResponseFormat != nil {
		a := &Adapter{}
		if err := a.ApplyResponseFormat(&req, out); err != nil {
			return nil, err
		}
	}

	// Apply JSONMode if set (multimodal-io-extended-01KQ8TD2 WP03).
	// When both JSONMode and ResponseFormat are set, ResponseFormat wins.
	if req.JSONMode != nil && req.JSONMode.Enabled && req.ResponseFormat == nil {
		if err := applyJSONModeAnthropic(req.JSONMode, out); err != nil {
			return nil, err
		}
	}

	var instruction string
	if full, _ := out["system"].(string); len(full) > len(baseSystem) && strings.HasPrefix(full, baseSystem) {
		instruction = strings.TrimSpace(full[len(baseSystem):])
		if baseSystem == "" {
			delete(out, "system")
		} else {
			out["system"] = baseSystem
		}
	}
	tail := strings.TrimSpace(req.SystemVolatile)
	switch {
	case instruction == "":
	case tail == "":
		tail = instruction
	default:
		tail = tail + "\n\n" + instruction
	}

	applyPromptCache(out, req, tail, level)

	return json.Marshal(out)
}

// applyPromptCache shapes the system field around the cache marker and
// marks the last stable tool. volatile is everything that follows the
// cached prefix (req.SystemVolatile, then any output instruction). It
// runs after every other writer of "system" and "tools", which all treat
// "system" as a string.
func applyPromptCache(out map[string]any, req llm.GenerationRequest, volatile string, level llm.PromptCacheLevel) {
	stable, _ := out["system"].(string)
	if level == llm.CacheMarkNone {
		if volatile != "" {
			if stable == "" {
				out["system"] = volatile
			} else {
				out["system"] = stable + "\n\n" + volatile
			}
		}
		return
	}

	var blocks []map[string]any
	if stable != "" {
		blocks = append(blocks, map[string]any{
			"type":          "text",
			"text":          stable,
			"cache_control": llm.EphemeralCacheControl(),
		})
	}
	if volatile != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": volatile})
	}
	if len(blocks) > 0 {
		out["system"] = blocks
	}

	if level != llm.CacheMarkAll {
		return
	}
	idx := llm.CacheMarkerToolIndex(req)
	if idx < 0 {
		return
	}
	switch tools := out["tools"].(type) {
	case []map[string]any:
		if idx < len(tools) {
			tools[idx]["cache_control"] = llm.EphemeralCacheControl()
		}
	case []any:
		if idx < len(tools) {
			if t, ok := tools[idx].(map[string]any); ok {
				t["cache_control"] = llm.EphemeralCacheControl()
			}
		}
	}
}

// applyJSONModeAnthropic translates a JSONModeSpec into the Anthropic wire
// shape. Mirrors ApplyResponseFormat logic:
//
//   - Schema present → synthetic tool injection + forced tool_choice
//   - Schema absent  → JSON-only instruction appended to system prompt
//
// (multimodal-io-extended-01KQ8TD2 WP03)
func applyJSONModeAnthropic(jm *llm.JSONModeSpec, wireBody map[string]any) error {
	if jm == nil || !jm.Enabled {
		return nil
	}
	if len(jm.Schema) == 0 {
		// JSON mode without schema: append instruction to system.
		const jsonInstruction = "\n\nRespond with valid JSON only. Do not include any text before or after the JSON."
		if sys, ok := wireBody["system"].(string); ok {
			wireBody["system"] = sys + jsonInstruction
		} else {
			wireBody["system"] = strings.TrimPrefix(jsonInstruction, "\n\n")
		}
		return nil
	}
	// Schema present: inject synthetic tool.
	var schema any = map[string]any{"type": "object"}
	if err := json.Unmarshal(jm.Schema, &schema); err != nil {
		return fmt.Errorf("anthropic: json_mode schema parse: %w", err)
	}
	toolName := "_structured_output"
	if jm.Name != "" {
		toolName = "_" + jm.Name
	}
	if model, _ := wireBody["model"].(string); adaptiveThinking(model) != capabilities.AdaptiveThinkingNone {
		return applySchemaUnforced(wireBody, jm.Schema, toolName)
	}
	syntheticTool := map[string]any{
		"name":         toolName,
		"description":  "Return your response as a JSON object matching the required schema.",
		"input_schema": schema,
	}
	var tools []any
	if existing, ok := wireBody["tools"].([]map[string]any); ok {
		for _, t := range existing {
			tools = append(tools, t)
		}
	}
	tools = append(tools, syntheticTool)
	wireBody["tools"] = tools
	wireBody["tool_choice"] = map[string]any{
		"type": "tool",
		"name": toolName,
	}
	return nil
}

// isAllText reports whether every block in parts is a text block. Used
// by the request builder to pick between the string-shaped content
// (legacy / common case) and the array-of-blocks shape (multimodal).
func isAllText(parts []llm.ContentBlock) bool {
	if len(parts) == 0 {
		return true
	}
	for _, p := range parts {
		if p.Type != "" && p.Type != "text" {
			return false
		}
	}
	return true
}

// convertContent maps connector ContentBlocks to Anthropic content blocks.
//
// Per https://docs.anthropic.com/en/docs/build-with-claude/vision and
// https://docs.anthropic.com/en/docs/build-with-claude/pdf-support the
// API expects:
//
//	image    → {type:"image",    source:{type:"base64", media_type, data}}
//	document → {type:"document", source:{type:"base64", media_type:"application/pdf", data}}
func convertContent(parts []llm.ContentBlock) []map[string]any {
	out := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case "", "text":
			if p.Text == "" {
				continue
			}
			out = append(out, map[string]any{"type": "text", "text": p.Text})
		case "image":
			if p.Source == nil {
				continue
			}
			out = append(out, map[string]any{
				"type":   "image",
				"source": anthropicMediaSource(p.Source),
			})
		case "document":
			if p.Source == nil {
				continue
			}
			out = append(out, map[string]any{
				"type":   "document",
				"source": anthropicMediaSource(p.Source),
			})
		case "tool_use":
			if p.ToolUse == nil {
				continue
			}
			block := map[string]any{
				"type": "tool_use",
				"id":   p.ToolUse.ID,
				"name": p.ToolUse.Name,
			}
			if len(p.ToolUse.Input) > 0 {
				var input any
				_ = json.Unmarshal(p.ToolUse.Input, &input)
				block["input"] = input
			} else {
				block["input"] = map[string]any{}
			}
			out = append(out, block)
		case "tool_result":
			block := map[string]any{
				"type": "tool_result",
			}
			if p.ToolResult != nil {
				if p.ToolResult.ToolUseID != "" {
					block["tool_use_id"] = p.ToolResult.ToolUseID
				}
				if len(p.ToolResult.Content) > 0 {
					block["content"] = normalizeToolResultContent(p.ToolResult.Content)
				}
				if p.ToolResult.IsError {
					block["is_error"] = true
				}
			} else if len(p.ToolData) > 0 {
				block["content"] = normalizeToolResultContent(p.ToolData)
			}
			out = append(out, block)
		default:
			// Unknown types are passed through as text using the typed
			// text field (defense-in-depth: never put raw bytes in body).
			if p.Text != "" {
				out = append(out, map[string]any{"type": "text", "text": p.Text})
			}
		}
	}
	if len(out) == 0 {
		// Anthropic rejects empty content arrays; ensure at least one
		// block so the API call is well-formed.
		out = append(out, map[string]any{"type": "text", "text": ""})
	}
	return out
}

// normalizeToolResultContent coerces a tool result payload into one of the
// two shapes Anthropic accepts on `tool_result.content`: a string, or a
// list of content blocks. Bare JSON objects/numbers/bools/nulls are
// rejected by the API with "Found an object, but `tool_result` content
// must either be a string or a list of content blocks", so we wrap them
// in a single text block carrying the JSON serialization.
func normalizeToolResultContent(raw json.RawMessage) any {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	switch t := v.(type) {
	case string:
		return t
	case []any:
		return t
	default:
		return []map[string]any{{"type": "text", "text": string(raw)}}
	}
}

// anthropicMediaSource builds the `source` object Anthropic expects for
// image / document content blocks. base64 inline is the only kind we
// emit today; "uri" is reserved.
func anthropicMediaSource(src *llm.MediaSource) map[string]any {
	kind := src.Kind
	if kind == "" {
		kind = "base64"
	}
	out := map[string]any{
		"type":       kind,
		"media_type": src.MediaType,
	}
	switch kind {
	case "uri":
		out["url"] = src.URI
	default:
		out["type"] = "base64"
		out["data"] = src.Data
	}
	return out
}

// numToInt accepts both int and float64 (JSON unmarshals to float64).
func numToInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

// stream is the SSE consumer. It owns the http.Response body and the
// cancellation handle. Pump runs in a goroutine; events are exposed
// via Events().
type stream struct {
	resp   *http.Response
	cancel context.CancelFunc
	events chan llm.StreamEvent
	done   chan struct{}

	mu        sync.Mutex
	final     llm.Response
	finalErr  error
	cancelled bool

	// accumulators populated as the SSE pump runs.
	textBuf   strings.Builder
	toolCalls []llm.ToolUse
	// pending tool_use blocks indexed by content-block index so partial
	// JSON deltas can be reassembled.
	toolPartial map[int]*toolPartialState
	usage       llm.Usage
	finishStop  string

	// syntheticToolName is set when the request injected a synthetic
	// structured-output tool (via JSONMode or ResponseFormat json_schema).
	// During Final() assembly, tool_use events whose Name matches this
	// value are normalized: their Input JSON is emitted as a text
	// ContentBlock instead of a ToolUse call, hiding the implementation
	// detail from callers. (multimodal-io-extended-01KQ8TD2 WP04)
	syntheticToolName string

	// meta collects the provider-returned call metadata (message id,
	// served model, request-id header) for the gen_ai.chat span.
	meta llm.CallMeta
}

type toolPartialState struct {
	id       string
	name     string
	rawInput strings.Builder
}

// Events returns the channel of streaming chunks.
func (s *stream) Events() <-chan llm.StreamEvent { return s.events }

// Cancel terminates the upstream connection. Safe to call repeatedly
// and from any goroutine.
func (s *stream) Cancel() error {
	s.mu.Lock()
	if !s.cancelled {
		s.cancelled = true
	}
	s.mu.Unlock()
	s.cancel()
	if s.resp != nil && s.resp.Body != nil {
		_ = s.resp.Body.Close()
	}
	return nil
}

// Final blocks until the pump finishes and returns the accumulated
// Response. After Cancel, Final returns ErrCancelled.
func (s *stream) Final() (llm.Response, error) {
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelled && s.finalErr == nil {
		return llm.Response{}, &llm.ErrCancelled{Reason: "caller"}
	}
	return s.final, s.finalErr
}

// pump reads SSE frames, translates them into StreamEvents, and
// terminates by closing s.events and s.done.
func (s *stream) pump() {
	defer func() {
		_ = s.resp.Body.Close()
		close(s.events)
		s.cancel() // release the goroutine watching ctx
		// Build final Response from accumulators.
		s.mu.Lock()
		if s.finalErr == nil && !s.cancelled {
			// Build the content blocks and separate real tool calls from
			// the synthetic structured-output tool (WP04 normalization).
			content := []llm.ContentBlock{{Type: "text", Text: s.textBuf.String()}}
			var realToolCalls []llm.ToolUse
			for _, tc := range s.toolCalls {
				if s.syntheticToolName != "" && tc.Name == s.syntheticToolName {
					// Normalize: extract the tool input JSON as a text block.
					// The Input bytes are already valid JSON (assembled from
					// input_json_delta fragments). Emit them as the text content
					// so callers see a normal text response with the structured output.
					content = []llm.ContentBlock{{Type: "text", Text: string(tc.Input)}}
				} else {
					realToolCalls = append(realToolCalls, tc)
				}
			}
			s.final = llm.Response{
				Content:      content,
				ToolCalls:    realToolCalls,
				FinishReason: s.finishStop,
				Usage:        s.usage,
			}
			if !s.meta.IsZero() {
				meta := s.meta
				s.final.Meta = &meta
			}
		}
		s.mu.Unlock()
		close(s.done)
	}()

	scanner := bufio.NewScanner(s.resp.Body)
	// Anthropic sends frames that may exceed the default scanner buffer
	// (large tool inputs, big text deltas). 1 MiB is plenty for v1.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var dataBuf bytes.Buffer
	var lastEventType string

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			// End of one SSE record. Process accumulated data.
			if dataBuf.Len() > 0 {
				s.handleSSEData(lastEventType, dataBuf.Bytes())
				dataBuf.Reset()
				lastEventType = ""
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, ":"):
			// Comment / keepalive.
			continue
		case strings.HasPrefix(line, "event:"):
			lastEventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			payload := strings.TrimPrefix(line, "data:")
			payload = strings.TrimPrefix(payload, " ")
			if dataBuf.Len() > 0 {
				dataBuf.WriteByte('\n')
			}
			dataBuf.WriteString(payload)
		default:
			// Unknown SSE field — ignore (forward-compat).
		}
	}
	// Flush any trailing data record.
	if dataBuf.Len() > 0 {
		s.handleSSEData(lastEventType, dataBuf.Bytes())
	}
	if err := scanner.Err(); err != nil {
		// Mid-stream disconnect: signal a final error and emit a stream
		// error chunk so the audit pipeline records it. Per R3 these
		// are post-first-chunk failures and the retry middleware does
		// not see them — they arrive on the events channel.
		s.mu.Lock()
		switch {
		case s.cancelled:
			// Caller-driven cancel — keep finalErr nil so Final returns
			// ErrCancelled.
		case errors.Is(err, context.Canceled):
			s.finalErr = &llm.ErrCancelled{Reason: "context"}
		default:
			s.finalErr = &llm.ErrTransient{Message: "anthropic: stream read: " + err.Error(), Cause: err}
		}
		s.mu.Unlock()
		select {
		case s.events <- llm.StreamEvent{Kind: llm.StreamError, Err: err.Error()}:
		default:
		}
	}
}

// handleSSEData parses one SSE record and emits the corresponding
// StreamEvents. The Messages streaming protocol is a sequence of typed
// events; we only inspect the JSON "type" field, which lets us ignore
// the SSE event-type header (it duplicates "type" in the payload).
//
// Reference: https://docs.anthropic.com/en/api/messages-streaming
func (s *stream) handleSSEData(_ string, raw []byte) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return
	}
	if bytes.Equal(trimmed, []byte("[DONE]")) {
		return
	}
	var env struct {
		Type    string          `json:"type"`
		Index   int             `json:"index"`
		Message json.RawMessage `json:"message"`
		Error   *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		// Malformed frame; surface but don't poison the stream.
		s.events <- llm.StreamEvent{Kind: llm.StreamError, Err: "anthropic: malformed SSE frame: " + err.Error()}
		return
	}

	switch env.Type {
	case "message_start":
		// Usage may be present here with input tokens; record but don't
		// emit a usage event yet — Anthropic refines OutputTokens at
		// message_delta.
		if env.Message != nil {
			var ms struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Usage *struct {
					InputTokens        int `json:"input_tokens"`
					OutputTokens       int `json:"output_tokens"`
					CacheCreationInput int `json:"cache_creation_input_tokens"`
					CacheReadInput     int `json:"cache_read_input_tokens"`
				} `json:"usage"`
			}
			msErr := json.Unmarshal(env.Message, &ms)
			if msErr == nil && (ms.ID != "" || ms.Model != "") {
				s.mu.Lock()
				s.meta.ResponseID = ms.ID
				s.meta.ResponseModel = ms.Model
				s.mu.Unlock()
			}
			if msErr == nil && ms.Usage != nil {
				s.mu.Lock()
				s.usage.InputTokens = ms.Usage.InputTokens
				if s.usage.OutputTokens == 0 {
					s.usage.OutputTokens = ms.Usage.OutputTokens
				}
				// The cache split is reported here; message_delta may
				// repeat it, and a non-zero value there wins.
				s.usage.CachedInputRead = ms.Usage.CacheReadInput
				s.usage.CachedInputWrite = ms.Usage.CacheCreationInput
				s.mu.Unlock()
			}
		}
	case "content_block_start":
		// content_block_start declares the kind of the content block
		// being opened (text or tool_use). Capture tool_use metadata so
		// subsequent input_json_delta frames can be reassembled.
		var cb struct {
			ContentBlock struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			} `json:"content_block"`
		}
		if err := json.Unmarshal(trimmed, &cb); err == nil {
			if cb.ContentBlock.Type == "tool_use" {
				s.mu.Lock()
				if s.toolPartial == nil {
					s.toolPartial = map[int]*toolPartialState{}
				}
				s.toolPartial[env.Index] = &toolPartialState{
					id:   cb.ContentBlock.ID,
					name: cb.ContentBlock.Name,
				}
				// Anthropic streams the real arguments via input_json_delta;
				// the content_block_start.input is always an empty {}
				// placeholder and would corrupt accumulation if appended.
				s.mu.Unlock()
			}
		}
	case "content_block_delta":
		var d struct {
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				Thinking    string `json:"thinking"`
			} `json:"delta"`
		}
		if err := json.Unmarshal(trimmed, &d); err != nil {
			return
		}
		switch d.Delta.Type {
		case "text_delta":
			if d.Delta.Text == "" {
				return
			}
			s.mu.Lock()
			s.textBuf.WriteString(d.Delta.Text)
			s.mu.Unlock()
			s.events <- llm.StreamEvent{Kind: llm.StreamText, Text: d.Delta.Text, Raw: trimmed}
		case "input_json_delta":
			s.mu.Lock()
			if state, ok := s.toolPartial[env.Index]; ok && d.Delta.PartialJSON != "" {
				state.rawInput.WriteString(d.Delta.PartialJSON)
			}
			s.mu.Unlock()
		case "thinking_delta":
			if d.Delta.Thinking == "" {
				return
			}
			s.events <- llm.StreamEvent{
				Kind: llm.StreamReasoning,
				Reasoning: &llm.ReasoningBlock{
					Type:    "thinking",
					Content: d.Delta.Thinking,
				},
			}
		}
	case "content_block_stop":
		// Finalize a tool_use block: emit a StreamTool event with the
		// reassembled input.
		s.mu.Lock()
		state, ok := s.toolPartial[env.Index]
		if ok {
			delete(s.toolPartial, env.Index)
		}
		s.mu.Unlock()
		if ok {
			input := []byte(state.rawInput.String())
			if len(input) == 0 {
				input = []byte("{}")
			}
			tool := llm.ToolUse{ID: state.id, Name: state.name, Input: input}
			s.mu.Lock()
			s.toolCalls = append(s.toolCalls, tool)
			s.mu.Unlock()
			s.events <- llm.StreamEvent{Kind: llm.StreamTool, Tool: &tool}
		}
	case "message_delta":
		// Final usage refinement and stop_reason.
		var md struct {
			Delta struct {
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Usage *struct {
				InputTokens        int `json:"input_tokens"`
				OutputTokens       int `json:"output_tokens"`
				CacheCreationInput int `json:"cache_creation_input_tokens"`
				CacheReadInput     int `json:"cache_read_input_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(trimmed, &md); err == nil {
			s.mu.Lock()
			if md.Delta.StopReason != "" {
				s.finishStop = md.Delta.StopReason
			}
			if md.Usage != nil {
				if md.Usage.InputTokens > 0 {
					s.usage.InputTokens = md.Usage.InputTokens
				}
				if md.Usage.OutputTokens > 0 {
					s.usage.OutputTokens = md.Usage.OutputTokens
				}
				if md.Usage.CacheReadInput > 0 {
					s.usage.CachedInputRead = md.Usage.CacheReadInput
				}
				if md.Usage.CacheCreationInput > 0 {
					s.usage.CachedInputWrite = md.Usage.CacheCreationInput
				}
				usage := s.usage
				s.mu.Unlock()
				s.events <- llm.StreamEvent{Kind: llm.StreamUsage, Usage: &usage}
			} else {
				s.mu.Unlock()
			}
		}
	case "message_stop":
		s.mu.Lock()
		finish := s.finishStop
		if finish == "" {
			finish = "end_turn"
			s.finishStop = finish
		}
		s.mu.Unlock()
		s.events <- llm.StreamEvent{Kind: llm.StreamFinish, Finish: finish}
	case "ping":
		// Keepalive — ignore.
	case "error":
		msg := "anthropic: stream error"
		if env.Error != nil && env.Error.Message != "" {
			msg = env.Error.Type + ": " + env.Error.Message
		}
		s.mu.Lock()
		s.finalErr = &llm.ErrTransient{Message: msg}
		s.mu.Unlock()
		s.events <- llm.StreamEvent{Kind: llm.StreamError, Err: msg}
	default:
		// Unknown event types are forwarded as raw debugging frames.
		s.events <- llm.StreamEvent{Kind: llm.StreamEventKind(env.Type), Raw: trimmed}
	}
}

// minThinkingBudget is the smallest budget_tokens the Messages API accepts
// ("Minimum of 1,024 tokens. The API rejects smaller values.",
// platform.claude.com/docs/en/build-with-claude/extended-thinking, checked
// 2026-12-04).
const minThinkingBudget = 1024

// thinkingBudget returns the budget_tokens and max_tokens to send.
//
// Thinking tokens count toward max_tokens, and budget_tokens must be below
// it. The adapter used to clamp the budget to max_tokens-1, which left the
// visible answer about one token when the reasoning dial was at or above
// the graph's max_tokens (HARNESSBE-013). Now max_tokens grows instead, so
// the answer keeps the room the caller asked for (answer = the incoming
// max_tokens), up to the model's output cap (modelMax, 0 = unknown). Only
// when the cap leaves too little room does the budget shrink, never below
// the API minimum; a cap too small for even that turns thinking off
// (budget 0) rather than sending a request the API rejects.
func thinkingBudget(budget, answer, modelMax int) (budgetOut, maxTokensOut int) {
	if budget < minThinkingBudget {
		budget = minThinkingBudget
	}
	want := budget + answer
	if modelMax > 0 && want > modelMax {
		want = modelMax
	}
	if budget >= want {
		budget = want - answer
	}
	if budget < minThinkingBudget {
		return 0, answer
	}
	return budget, want
}

// modelMaxOutput is the catalog's max_output_tokens for an Anthropic model,
// or 0 when unknown.
func modelMaxOutput(model string) int {
	cat := defaultCatalog()
	if cat == nil {
		return 0
	}
	return cat.MaxOutputTokens(Kind, model)
}

// defaultCatalog loads the embedded capability catalog once.
var defaultCatalog = sync.OnceValue(func() *capabilities.Catalog {
	cat, err := capabilities.LoadDefault()
	if err != nil {
		return nil
	}
	return cat
})
