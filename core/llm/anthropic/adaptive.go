package anthropic

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/kameas-ai/kenaz-harness/core/llm"
	"github.com/kameas-ai/kenaz-harness/core/llm/capabilities"
)

// Request shape for models that only take adaptive thinking (Claude 4.7 and
// later). They reject three things this adapter sends to older models: a
// thinking budget, sampling knobs, and, on the newest ones, a forced
// tool_choice. Which models these are is catalog data
// (capabilities/data/anthropic.yaml, adaptive_thinking), not a name check.
//
// References, read 2026-12-30, under platform.claude.com/docs/en/:
//   build-with-claude/thinking/reference/configuration
//   build-with-claude/effort
//   build-with-claude/structured-outputs/schema-rules

// adaptiveThinking is the catalog's adaptive_thinking value for model.
func adaptiveThinking(model string) string {
	cat := defaultCatalog()
	if cat == nil {
		return capabilities.AdaptiveThinkingNone
	}
	return cat.AdaptiveThinking(Kind, model)
}

// adaptiveThinkingHeadroom is the least room added to max_tokens for
// thinking. Thinking counts toward max_tokens, and effort is a signal rather
// than a cap, so the caller's figure alone can be used up before the answer
// starts. 16,000 is the max_tokens Anthropic's own examples use.
const adaptiveThinkingHeadroom = 16000

// applyAdaptiveThinking writes thinking, output_config.effort and max_tokens
// for an adaptive-only model. answer is the caller's max_tokens, kept as the
// room for the visible answer; modelMax is the model's output cap (0 =
// unknown).
//
// With the reasoning dial off nothing is sent, so the model's own default
// applies. On a model that thinks by default that still means thinking, so
// max_tokens grows there too.
func applyAdaptiveThinking(out map[string]any, r *llm.ReasoningSpec, mode string, answer, modelMax int) {
	asked := r != nil && r.Enabled && r.BudgetTokens > 0
	if !asked && mode != capabilities.AdaptiveThinkingDefault {
		return
	}
	headroom := adaptiveThinkingHeadroom
	if asked {
		headroom = max(headroom, r.BudgetTokens)
		// The default display is "omitted", which streams no reasoning text.
		out["thinking"] = map[string]any{"type": "adaptive", "display": "summarized"}
		outputConfig(out)["effort"] = effortForBudget(r.BudgetTokens)
	}
	want := answer + headroom
	if modelMax > 0 {
		want = min(want, max(modelMax, answer))
	}
	out["max_tokens"] = want
}

// effortForBudget maps the reasoning dial, a token budget, to an effort
// level. Anthropic publishes no conversion, so the bands are this adapter's
// choice: they keep the dial monotonic and put its documented example
// (/effort 16000) at medium, the level Anthropic says to start from. max is
// left out because it has no cost ceiling.
func effortForBudget(budget int) string {
	switch {
	case budget <= 4096:
		return "low"
	case budget <= 16000:
		return "medium"
	case budget <= 32000:
		return "high"
	default:
		return "xhigh"
	}
}

func outputConfig(out map[string]any) map[string]any {
	oc, ok := out["output_config"].(map[string]any)
	if !ok {
		oc = map[string]any{}
		out["output_config"] = oc
	}
	return oc
}

// applySchemaUnforced asks for schema-shaped output without forcing a tool
// call. When the API can enforce the schema it goes in output_config.format,
// with tool_choice "none" so the model answers now, as the forced call made
// it do. A schema the API would reject falls back to the synthetic tool,
// offered and requested in the system prompt but not forced; the stream
// still unwraps it, and the registry validates the result either way.
func applySchemaUnforced(out map[string]any, raw json.RawMessage, toolName string) error {
	var schema any = map[string]any{"type": "object"}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&schema); err != nil {
			return fmt.Errorf("anthropic: structured output schema parse: %w", err)
		}
	}
	if native, ok := nativeSchema(schema); ok {
		outputConfig(out)["format"] = map[string]any{"type": "json_schema", "schema": native}
		if _, hasTools := out["tools"]; hasTools {
			out["tool_choice"] = map[string]any{"type": "none"}
		}
		return nil
	}
	addSyntheticTool(out, toolName, schema)
	appendSystem(out, "Give your final answer by calling the "+toolName+" tool exactly once, with arguments that match its schema. Do not write the answer as text.")
	return nil
}

func addSyntheticTool(out map[string]any, name string, schema any) {
	var tools []any
	if existing, ok := out["tools"].([]map[string]any); ok {
		for _, t := range existing {
			tools = append(tools, t)
		}
	}
	out["tools"] = append(tools, map[string]any{
		"name":         name,
		"description":  "Return your response as a JSON object matching the required schema.",
		"input_schema": schema,
	})
}

func appendSystem(out map[string]any, text string) {
	if sys, ok := out["system"].(string); ok && sys != "" {
		out["system"] = sys + "\n\n" + text
		return
	}
	out["system"] = text
}

// droppedConstraints are the value constraints output_config.format rejects
// or ignores. Dropping one only widens what the API accepts; the registry
// validates the response against the caller's original schema.
var droppedConstraints = map[string]bool{
	"minimum": true, "maximum": true, "exclusiveMinimum": true, "exclusiveMaximum": true,
	"multipleOf": true, "minLength": true, "maxLength": true, "pattern": true, "format": true,
	"minItems": true, "maxItems": true, "uniqueItems": true,
	"minProperties": true, "maxProperties": true,
	"default": true, "examples": true, "$schema": true, "$id": true, "$comment": true,
}

// nativeSchema rewrites a decoded JSON Schema into the subset
// output_config.format accepts. ok is false when the schema means something
// that subset cannot express: open or free-form objects, oneOf, allOf, not,
// references, tuples, or a keyword not known here.
func nativeSchema(v any) (map[string]any, bool) {
	in, isMap := v.(map[string]any)
	if !isMap {
		return nil, false
	}
	_, hasType := in["type"]
	_, hasProps := in["properties"]
	_, hasAnyOf := in["anyOf"]
	_, hasEnum := in["enum"]
	_, hasConst := in["const"]
	if hasAnyOf && (hasType || hasProps) {
		return nil, false
	}
	if !hasType && !hasAnyOf && !hasEnum && !hasConst {
		return nil, false
	}
	out := make(map[string]any, len(in)+1)
	for key, val := range in {
		switch key {
		case "type", "title", "description", "required":
			out[key] = val
		case "const":
			if !isScalar(val) {
				return nil, false
			}
			out[key] = val
		case "enum":
			vals, ok := val.([]any)
			if !ok {
				return nil, false
			}
			for _, e := range vals {
				if !isScalar(e) {
					return nil, false
				}
			}
			out[key] = val
		case "properties":
			props, ok := val.(map[string]any)
			if !ok {
				return nil, false
			}
			rewritten := make(map[string]any, len(props))
			for name, p := range props {
				sub, ok := nativeSchema(p)
				if !ok {
					return nil, false
				}
				rewritten[name] = sub
			}
			out[key] = rewritten
		case "items":
			sub, ok := nativeSchema(val)
			if !ok {
				return nil, false
			}
			out[key] = sub
		case "anyOf":
			alts, ok := val.([]any)
			if !ok {
				return nil, false
			}
			rewritten := make([]any, 0, len(alts))
			for _, a := range alts {
				sub, ok := nativeSchema(a)
				if !ok {
					return nil, false
				}
				rewritten = append(rewritten, sub)
			}
			out[key] = rewritten
		case "additionalProperties":
			if closed, ok := val.(bool); !ok || closed {
				return nil, false
			}
		default:
			if !droppedConstraints[key] {
				return nil, false
			}
		}
	}
	if typeIncludes(in["type"], "array") {
		if _, ok := in["items"]; !ok {
			return nil, false
		}
	}
	if typeIncludes(in["type"], "object") {
		// Without properties the API can only return {}.
		if props, _ := in["properties"].(map[string]any); len(props) == 0 {
			return nil, false
		}
		out["additionalProperties"] = false
	}
	return out, true
}

func typeIncludes(t any, want string) bool {
	switch t := t.(type) {
	case string:
		return t == want
	case []any:
		for _, e := range t {
			if e == want {
				return true
			}
		}
	}
	return false
}

func isScalar(v any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return false
	}
	return true
}
