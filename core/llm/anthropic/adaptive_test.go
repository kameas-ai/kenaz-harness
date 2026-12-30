package anthropic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/llm"
	"github.com/kameas-ai/kenaz-harness/core/llm/capabilities"
)

func wireBodyFor(t *testing.T, model string, req llm.GenerationRequest) map[string]any {
	t.Helper()
	if req.Messages == nil {
		req.Messages = []llm.Message{llm.NewTextMessage(llm.RoleUser, "hi")}
	}
	prof := llm.ProviderProfile{Kind: Kind, Model: model, Defaults: map[string]any{"temperature": 0.5}}
	raw, err := buildRequestBodyAt(req, prof, llm.CacheMarkNone)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func thinkingOn(budget int) *llm.ReasoningSpec {
	return &llm.ReasoningSpec{Enabled: true, BudgetTokens: budget}
}

func TestAdaptiveThinkingByModel(t *testing.T) {
	for model, want := range map[string]string{
		"claude-opus-4-5-20251101":  capabilities.AdaptiveThinkingNone,
		"claude-opus-4-6":           capabilities.AdaptiveThinkingNone,
		"claude-sonnet-4-6":         capabilities.AdaptiveThinkingNone,
		"claude-haiku-4-5":          capabilities.AdaptiveThinkingNone,
		"claude-haiku-3-5":          capabilities.AdaptiveThinkingNone,
		"claude-3-5-sonnet-latest":  capabilities.AdaptiveThinkingNone,
		"claude-opus-4-7":           capabilities.AdaptiveThinkingOptIn,
		"claude-opus-4-8":           capabilities.AdaptiveThinkingOptIn,
		"claude-opus-5":             capabilities.AdaptiveThinkingDefault,
		"claude-opus-5-5":           capabilities.AdaptiveThinkingDefault,
		"claude-opus-5-6":           capabilities.AdaptiveThinkingDefault,
		"claude-sonnet-5-6":         capabilities.AdaptiveThinkingDefault,
		"claude-haiku-5-5":          capabilities.AdaptiveThinkingDefault,
		"claude-fable-5-2":          capabilities.AdaptiveThinkingDefault,
		"claude-sonnet-9-9-future":  capabilities.AdaptiveThinkingDefault,
		"some-proxy-model-we-never": capabilities.AdaptiveThinkingNone,
	} {
		if got := adaptiveThinking(model); got != want {
			t.Errorf("adaptiveThinking(%q) = %q, want %q", model, got, want)
		}
	}
}

// Everything a Claude 5 model answers with a 400, asked for at once.
func TestBuildRequestBody_AdaptiveModelSendsNothingRejected(t *testing.T) {
	for _, model := range []string{"claude-opus-4-8", "claude-opus-5-5", "claude-opus-5-6", "claude-sonnet-5-6", "claude-haiku-5-5", "claude-fable-5-2"} {
		body := wireBodyFor(t, model, llm.GenerationRequest{
			Params:    map[string]any{"max_tokens": 4096, "temperature": 0.2, "top_p": 0.9, "top_k": 40},
			Reasoning: thinkingOn(16000),
			Tools:     []llm.ToolSpec{{Name: "lookup"}},
			ResponseFormat: &llm.ResponseFormat{Mode: "json_schema", Schema: json.RawMessage(
				`{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`)},
		})
		for _, key := range []string{"temperature", "top_p", "top_k"} {
			if v, ok := body[key]; ok {
				t.Errorf("%s: sent %s=%v", model, key, v)
			}
		}
		th, _ := body["thinking"].(map[string]any)
		if th["type"] != "adaptive" || th["display"] != "summarized" {
			t.Errorf("%s: thinking = %v", model, th)
		}
		if _, ok := th["budget_tokens"]; ok {
			t.Errorf("%s: sent budget_tokens", model)
		}
		oc, _ := body["output_config"].(map[string]any)
		if oc["effort"] != "medium" || oc["format"] == nil {
			t.Errorf("%s: output_config = %v, want effort and format together", model, oc)
		}
		if tc, _ := body["tool_choice"].(map[string]any); tc["type"] != "none" {
			t.Errorf("%s: tool_choice = %v, want none", model, body["tool_choice"])
		}
		if tools, _ := body["tools"].([]any); len(tools) != 1 {
			t.Errorf("%s: tools = %v, want only the caller's", model, body["tools"])
		}
	}
}

// Older models must keep the request they get today.
func TestBuildRequestBody_ManualModelUnchanged(t *testing.T) {
	body := wireBodyFor(t, "claude-sonnet-4-6", llm.GenerationRequest{
		Params:    map[string]any{"max_tokens": 4096},
		Reasoning: thinkingOn(8000),
	})
	th, _ := body["thinking"].(map[string]any)
	if th["type"] != "enabled" || th["budget_tokens"] != float64(8000) || body["max_tokens"] != float64(12096) {
		t.Errorf("thinking=%v max_tokens=%v", th, body["max_tokens"])
	}
	if body["temperature"] != 0.5 || body["output_config"] != nil {
		t.Errorf("temperature=%v output_config=%v", body["temperature"], body["output_config"])
	}
	body = wireBodyFor(t, "claude-sonnet-4-6", llm.GenerationRequest{
		ResponseFormat: &llm.ResponseFormat{Mode: "json_schema", Schema: json.RawMessage(`{"type":"object"}`)},
	})
	if tc, _ := body["tool_choice"].(map[string]any); tc["type"] != "tool" {
		t.Errorf("tool_choice = %v, want the forced tool", body["tool_choice"])
	}
}

func TestAdaptiveMaxTokens(t *testing.T) {
	for _, c := range []struct {
		name, model string
		maxTokens   int
		r           *llm.ReasoningSpec
		want        float64
		thinking    bool
	}{
		{"dial off, thinks anyway: room is added", "claude-sonnet-5-6", 256, nil, 16256, false},
		{"dial off, model does not think: unchanged", "claude-opus-4-8", 256, nil, 256, false},
		{"small dial still gets the floor", "claude-sonnet-5-6", 4096, thinkingOn(2000), 20096, true},
		{"large dial adds its own size", "claude-opus-5-6", 4096, thinkingOn(50000), 54096, true},
		{"model cap", "claude-opus-5-6", 4096, thinkingOn(500000), 128000, true},
		{"opt-in model with the dial on", "claude-opus-4-8", 4096, thinkingOn(8000), 20096, true},
	} {
		body := wireBodyFor(t, c.model, llm.GenerationRequest{Params: map[string]any{"max_tokens": c.maxTokens}, Reasoning: c.r})
		if body["max_tokens"] != c.want {
			t.Errorf("%s: max_tokens = %v, want %v", c.name, body["max_tokens"], c.want)
		}
		if _, ok := body["thinking"]; ok != c.thinking {
			t.Errorf("%s: thinking sent = %v, want %v", c.name, ok, c.thinking)
		}
	}
}

func TestEffortForBudget(t *testing.T) {
	for budget, want := range map[int]string{1: "low", 4096: "low", 4097: "medium", 16000: "medium", 16001: "high", 32000: "high", 32001: "xhigh"} {
		if got := effortForBudget(budget); got != want {
			t.Errorf("effortForBudget(%d) = %q, want %q", budget, got, want)
		}
	}
}

func TestNativeSchema(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"closes nested objects",
			`{"type":"object","properties":{"o":{"type":"object","properties":{"n":{"type":"integer"}}},"l":{"type":"array","items":{"type":"string"}}}}`,
			`{"additionalProperties":false,"properties":{"l":{"items":{"type":"string"},"type":"array"},"o":{"additionalProperties":false,"properties":{"n":{"type":"integer"}},"type":"object"}},"type":"object"}`},
		{"drops constraints, keeps a property named like one",
			`{"type":"object","properties":{"pattern":{"type":"string","pattern":"^a$","maxLength":3},"n":{"type":"number","minimum":0}},"required":["n"]}`,
			`{"additionalProperties":false,"properties":{"n":{"type":"number"},"pattern":{"type":"string"}},"required":["n"],"type":"object"}`},
		{"anyOf", `{"anyOf":[{"type":"string"},{"type":"null"}]}`, `{"anyOf":[{"type":"string"},{"type":"null"}]}`},
		{"open object", `{"type":"object"}`, ""},
		{"free-form nested object", `{"type":"object","properties":{"m":{"type":"object"}}}`, ""},
		{"extra keys allowed", `{"type":"object","properties":{"a":{"type":"string"}},"additionalProperties":true}`, ""},
		{"map values", `{"type":"object","properties":{"a":{"type":"string"}},"additionalProperties":{"type":"string"}}`, ""},
		{"oneOf", `{"oneOf":[{"type":"string"}]}`, ""},
		{"ref", `{"type":"object","properties":{"a":{"$ref":"#/$defs/x"}},"$defs":{"x":{"type":"string"}}}`, ""},
		{"anyOf beside type", `{"type":"string","anyOf":[{"type":"string"}]}`, ""},
		{"untyped", `{"type":"object","properties":{"a":{}}}`, ""},
		{"untyped items", `{"type":"array"}`, ""},
		{"unknown keyword", `{"type":"string","nullable":true}`, ""},
	} {
		var in any
		if err := json.Unmarshal([]byte(c.in), &in); err != nil {
			t.Fatal(err)
		}
		got, ok := nativeSchema(in)
		if ok != (c.want != "") {
			t.Errorf("%s: ok = %v", c.name, ok)
			continue
		}
		if ok {
			if b, _ := json.Marshal(got); string(b) != c.want {
				t.Errorf("%s:\n got %s\nwant %s", c.name, b, c.want)
			}
		}
	}
}

// A schema the API cannot enforce must still not force a tool.
func TestAdaptiveSchemaFallback(t *testing.T) {
	open := json.RawMessage(`{"type":"object"}`)
	for name, req := range map[string]llm.GenerationRequest{
		"_structured_output": {System: "base", ResponseFormat: &llm.ResponseFormat{Mode: "json_schema", Schema: open}},
		"_person":            {System: "base", JSONMode: &llm.JSONModeSpec{Enabled: true, Name: "person", Schema: open}},
	} {
		body := wireBodyFor(t, "claude-sonnet-5-6", req)
		if body["tool_choice"] != nil || body["output_config"] != nil {
			t.Errorf("%s: tool_choice=%v output_config=%v", name, body["tool_choice"], body["output_config"])
		}
		tools, _ := body["tools"].([]any)
		if len(tools) != 1 || tools[0].(map[string]any)["name"] != name {
			t.Errorf("%s: tools = %v", name, tools)
		}
		if sys, _ := body["system"].(string); !strings.HasPrefix(sys, "base") || !strings.Contains(sys, name) {
			t.Errorf("%s: system = %q", name, sys)
		}
	}
}

// A Claude 5 response opens with signed (often empty) and redacted thinking
// blocks. The answer, the reasoning summary and tool calls must still come
// out, and the native-format JSON arrives as plain text.
func TestStream_AdaptiveResponseWithThinkingBlocks(t *testing.T) {
	frames := []string{
		`{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5-6","usage":{"input_tokens":5,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"weighing it"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"c2ln"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"eHg="}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"{\"a\":\"b\"}"}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":9}}`,
		`{"type":"message_stop"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, f := range frames {
			_, _ = io.WriteString(w, "data: "+f+"\n\n")
		}
	}))
	defer srv.Close()

	st, err := New(WithEndpoint(srv.URL)).Stream(context.Background(), llm.GenerationRequest{
		Messages: []llm.Message{llm.NewTextMessage(llm.RoleUser, "hi")},
		ResponseFormat: &llm.ResponseFormat{Mode: "json_schema", Schema: json.RawMessage(
			`{"type":"object","properties":{"a":{"type":"string"}}}`)},
	}, llm.ProviderProfile{Kind: Kind, Model: "claude-sonnet-5-6"}, []byte("k"))
	if err != nil {
		t.Fatal(err)
	}
	var reasoning string
	for ev := range st.Events() {
		if ev.Kind == llm.StreamError {
			t.Errorf("stream error: %s", ev.Err)
		}
		if ev.Reasoning != nil {
			reasoning += ev.Reasoning.Content
		}
	}
	resp, err := st.Final()
	if err != nil {
		t.Fatal(err)
	}
	if reasoning != "weighing it" || len(resp.Content) != 1 || resp.Content[0].Text != `{"a":"b"}` || resp.FinishReason != "end_turn" {
		t.Errorf("reasoning=%q content=%+v finish=%q", reasoning, resp.Content, resp.FinishReason)
	}
}
