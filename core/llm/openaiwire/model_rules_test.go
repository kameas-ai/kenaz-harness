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
