package anthropic

import (
	"encoding/json"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/llm"
)

func TestThinkingBudget(t *testing.T) {
	for _, c := range []struct {
		name                      string
		budget, answer, modelMax  int
		wantBudget, wantMaxTokens int
	}{
		{"budget below max_tokens", 2000, 4096, 64000, 2000, 6096},
		{"budget at max_tokens grows max_tokens", 4096, 4096, 64000, 4096, 8192},
		{"budget above max_tokens grows max_tokens", 8000, 4096, 64000, 8000, 12096},
		{"model cap shrinks the budget, keeps the answer", 100000, 4096, 64000, 59904, 64000},
		{"below the API minimum is raised to it", 500, 4096, 64000, 1024, 5120},
		{"unknown cap", 8000, 4096, 0, 8000, 12096},
		{"cap too small for any thinking turns it off", 8000, 4096, 2000, 0, 4096},
	} {
		b, mt := thinkingBudget(c.budget, c.answer, c.modelMax)
		if b != c.wantBudget || mt != c.wantMaxTokens {
			t.Errorf("%s: thinkingBudget(%d, %d, %d) = (%d, %d), want (%d, %d)",
				c.name, c.budget, c.answer, c.modelMax, b, mt, c.wantBudget, c.wantMaxTokens)
		}
	}
}

// HARNESSBE-013: the chat graph sends max_tokens 4096; a reasoning dial at
// 8000 used to become budget_tokens 4095 with max_tokens 4096, leaving the
// answer about one token. The wire body must keep the full answer room.
func TestBuildRequestBody_ReasoningAboveMaxTokensKeepsAnswerRoom(t *testing.T) {
	req := llm.GenerationRequest{
		Messages:  []llm.Message{llm.NewTextMessage(llm.RoleUser, "hi")},
		Params:    map[string]any{"max_tokens": 4096},
		Reasoning: &llm.ReasoningSpec{Enabled: true, BudgetTokens: 8000},
	}
	body, err := buildRequestBodyAt(req, llm.ProviderProfile{Kind: Kind, Model: "claude-sonnet-4-6"}, llm.CacheMarkNone)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		MaxTokens int `json:"max_tokens"`
		Thinking  struct {
			BudgetTokens int `json:"budget_tokens"`
		} `json:"thinking"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Thinking.BudgetTokens != 8000 || got.MaxTokens-got.Thinking.BudgetTokens < 4096 {
		t.Fatalf("max_tokens=%d budget_tokens=%d; want budget 8000 and >=4096 tokens left for the answer",
			got.MaxTokens, got.Thinking.BudgetTokens)
	}
}
