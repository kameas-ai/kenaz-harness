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
//     rather than the model's default of medium;
//   - max_tokens is sent as max_completion_tokens. The model refuses
//     max_tokens ("Unsupported parameter: 'max_tokens' is not supported
//     with this model"), and the default chat graph sets max_tokens on
//     every turn (library/chat_default.yaml), so without the rename no
//     turn would run;
//   - temperature is dropped while reasoning is on (effort other than
//     "none"): the model accepts only the default temperature then.
func ApplyOpenAIChatCompletionsRules(out map[string]any, model string) {
	if !hasPrefixFold(model, toolsNeedNoReasoning) {
		return
	}
	if v, ok := out["max_tokens"]; ok {
		if _, set := out["max_completion_tokens"]; !set {
			out["max_completion_tokens"] = v
		}
		delete(out, "max_tokens")
	}
	switch {
	case hasTools(out):
		out["reasoning_effort"] = "none"
	default:
		if _, set := out["reasoning_effort"]; !set {
			out["reasoning_effort"] = "none"
		}
	}
	if eff, _ := out["reasoning_effort"].(string); eff != "none" {
		delete(out, "temperature")
	}
}

func hasTools(out map[string]any) bool {
	if tools, ok := out["tools"].([]map[string]any); ok && len(tools) > 0 {
		return true
	}
	if tools, ok := out["tools"].([]any); ok && len(tools) > 0 {
		return true
	}
	return false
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
