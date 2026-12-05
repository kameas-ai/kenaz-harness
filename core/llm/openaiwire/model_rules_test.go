package openaiwire

import "testing"

func TestApplyOpenAIChatCompletionsRules(t *testing.T) {
	tools := []map[string]any{{"type": "function"}}
	cases := []struct {
		name  string
		model string
		in    map[string]any
		want  any // reasoning_effort after; nil = absent
	}{
		{"luna with tools forces none over a chosen effort", "gpt-6-luna", map[string]any{"tools": tools, "reasoning_effort": "high"}, "none"},
		{"luna with tools and no effort", "GPT-6-Luna", map[string]any{"tools": tools}, "none"},
		{"luna without tools keeps a chosen effort", "gpt-6-luna", map[string]any{"reasoning_effort": "low"}, "low"},
		{"luna without tools and no effort means off", "gpt-6-luna", map[string]any{}, "none"},
		{"other models untouched", "gpt-4.1", map[string]any{"tools": tools, "reasoning_effort": "high"}, "high"},
		{"other models get no effort added", "o3", map[string]any{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ApplyOpenAIChatCompletionsRules(tc.in, tc.model)
			got, ok := tc.in["reasoning_effort"]
			if tc.want == nil {
				if ok {
					t.Fatalf("reasoning_effort = %v, want absent", got)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("reasoning_effort = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestApplyOpenAIChatCompletionsRules_TokenCapAndTemperature pins the
// two other Chat Completions refusals for gpt-6-luna: max_tokens is
// unsupported (max_completion_tokens is the field), and a non-default
// temperature is refused while reasoning is on. The default chat graph
// sends max_tokens: 4096 on every turn.
func TestApplyOpenAIChatCompletionsRules_TokenCapAndTemperature(t *testing.T) {
	tools := []map[string]any{{"type": "function"}}

	b := map[string]any{"tools": tools, "max_tokens": 4096, "temperature": 0.0}
	ApplyOpenAIChatCompletionsRules(b, "gpt-6-luna")
	if _, ok := b["max_tokens"]; ok {
		t.Fatalf("max_tokens still on the wire: %v", b)
	}
	if b["max_completion_tokens"] != 4096 {
		t.Fatalf("max_completion_tokens = %v, want 4096", b["max_completion_tokens"])
	}
	if b["temperature"] != 0.0 {
		t.Fatalf("temperature with effort none must be kept, got %v", b)
	}

	r := map[string]any{"reasoning_effort": "high", "temperature": 0.2, "max_tokens": 10}
	ApplyOpenAIChatCompletionsRules(r, "gpt-6-luna")
	if _, ok := r["temperature"]; ok {
		t.Fatalf("temperature must be dropped while reasoning: %v", r)
	}

	o := map[string]any{"max_tokens": 4096, "temperature": 0.2}
	ApplyOpenAIChatCompletionsRules(o, "gpt-4.1")
	if o["max_tokens"] != 4096 || o["temperature"] != 0.2 {
		t.Fatalf("other models must be untouched: %v", o)
	}
}
