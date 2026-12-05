package openaiwire

import "strings"

// toolsNeedNoReasoning lists model-id prefixes whose Chat Completions
// endpoint accepts function calling only with reasoning_effort "none".
//
// gpt-6-luna: "Chat Completions supports function calling only with
// `reasoning_effort` set to `none`." — developers.openai.com/api/docs/
// models/gpt-6-luna (read 2026-12-05). The same page gives `medium` as
// the default effort, so leaving the field unset is not enough.
var toolsNeedNoReasoning = []string{"gpt-6-luna"}

// ApplyOpenAIChatCompletionsRules adjusts a body built by
// BuildRequestBody for the rules OpenAI's own Chat Completions endpoint
// places on particular models. Call it only on the direct OpenAI path:
// OpenRouter and other OpenAI-compatible servers translate parameters
// themselves and do not share these limits.
//
// For a model in toolsNeedNoReasoning:
//   - a request that carries tools is sent with reasoning_effort
//     "none", replacing any effort the user picked, because the
//     endpoint refuses the call otherwise. Every chat turn carries the
//     tool catalog, so without this no turn on such a model would run.
//     Reasoning with tools needs the Responses API, which this adapter
//     does not speak yet;
//   - a request with no tools and no effort chosen is sent with "none"
//     too, so "reasoning off" in the harness means off on the wire
//     rather than the model's default of medium.
func ApplyOpenAIChatCompletionsRules(out map[string]any, model string) {
	if !hasPrefixFold(model, toolsNeedNoReasoning) {
		return
	}
	if tools, ok := out["tools"].([]map[string]any); ok && len(tools) > 0 {
		out["reasoning_effort"] = "none"
		return
	}
	if tools, ok := out["tools"].([]any); ok && len(tools) > 0 {
		out["reasoning_effort"] = "none"
		return
	}
	if _, set := out["reasoning_effort"]; !set {
		out["reasoning_effort"] = "none"
	}
}

func hasPrefixFold(model string, prefixes []string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, p := range prefixes {
		if strings.HasPrefix(m, p) {
			return true
		}
	}
	return false
}
