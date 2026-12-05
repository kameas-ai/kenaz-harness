package openaiwire

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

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

// The override of a chosen effort is logged once per model at debug level,
// not on every turn, and not when there was nothing to override.
func TestApplyOpenAIChatCompletionsRules_LogsOverrideOnce(t *testing.T) {
	var mu sync.Mutex
	var buf bytes.Buffer
	h := slog.NewTextHandler(lockedWriter{&mu, &buf}, &slog.HandlerOptions{Level: slog.LevelDebug})
	prev := rulesLogger
	rulesLogger = func() *slog.Logger { return slog.New(h) }
	t.Cleanup(func() { rulesLogger = prev; effortOverrideLogged.Delete("gpt-6-luna-logtest") })

	tools := []map[string]any{{"type": "function"}}
	ApplyOpenAIChatCompletionsRules(map[string]any{"tools": tools}, "gpt-6-luna-logtest") // no chosen effort: nothing to say
	for i := 0; i < 3; i++ {
		ApplyOpenAIChatCompletionsRules(map[string]any{"tools": tools, "reasoning_effort": "high"}, "gpt-6-luna-logtest")
	}
	mu.Lock()
	out := buf.String()
	mu.Unlock()
	if n := strings.Count(out, "llm.openai.reasoning_off_with_tools"); n != 1 {
		t.Fatalf("override logged %d times, want 1:\n%s", n, out)
	}
	if !strings.Contains(out, "level=DEBUG") || !strings.Contains(out, "requested_effort=high") {
		t.Errorf("log line = %q, want a DEBUG line naming the requested effort", out)
	}
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func TestToolsForceNoReasoning(t *testing.T) {
	for model, want := range map[string]bool{"gpt-6-luna": true, "GPT-6-Luna-20260922": true, "gpt-4.1": false, "o3": false, "openai/gpt-6-luna": false} {
		if got := ToolsForceNoReasoning(model); got != want {
			t.Errorf("ToolsForceNoReasoning(%q) = %v, want %v", model, got, want)
		}
	}
}

// frontend/src/lib/reasoningRules.ts mirrors toolsNeedNoReasoning so the
// reasoning chip can say the setting has no effect in chat. A model added
// here and not there would bring back the silent no-op.
func TestToolsNeedNoReasoning_FrontendMirror(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "lib", "reasoningRules.ts"))
	if err != nil {
		t.Fatalf("read frontend mirror: %v", err)
	}
	m := regexp.MustCompile(`TOOLS_NEED_NO_REASONING_PREFIXES[^=]*=\s*\[([^\]]*)\]`).FindSubmatch(b)
	if m == nil {
		t.Fatal("TOOLS_NEED_NO_REASONING_PREFIXES not found in reasoningRules.ts")
	}
	var got []string
	for _, q := range regexp.MustCompile(`'([^']*)'`).FindAllSubmatch(m[1], -1) {
		got = append(got, string(q[1]))
	}
	if !slices.Equal(got, toolsNeedNoReasoning) {
		t.Fatalf("frontend list %q != Go list %q", got, toolsNeedNoReasoning)
	}
}
