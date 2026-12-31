/**
 * Models whose reasoning setting has no effect in chat on a direct OpenAI
 * provider.
 *
 * OpenAI's Chat Completions endpoint runs function calling on these models
 * only with `reasoning_effort: "none"`, and every chat turn offers the
 * tool catalog, so core/llm/openaiwire.ApplyOpenAIChatCompletionsRules
 * sends "none" whatever the user picked. Moving the OpenAI adapter to the
 * Responses API would lift this; until then the reasoning chip says so
 * instead of showing a setting that does nothing.
 *
 * Mirrors `toolsNeedNoReasoning` in core/llm/openaiwire/model_rules.go;
 * the Go test TestToolsNeedNoReasoning_FrontendMirror fails when the two
 * lists differ. Only the `openai` provider kind applies: OpenRouter and
 * other OpenAI-compatible servers do not share the rule.
 */
export const TOOLS_NEED_NO_REASONING_PREFIXES: readonly string[] = ['gpt-6-luna'];

export const REASONING_OFF_WITH_TOOLS_NOTE =
  'Reasoning is off while tools are in use on this model. Through the OpenAI API it can call tools only with reasoning off, and every chat turn here offers tools, so this setting has no effect in chat.';

export function reasoningOffWithTools(kind: string, model: string): boolean {
  if (kind !== 'openai') return false;
  const m = model.trim().toLowerCase();
  return TOOLS_NEED_NO_REASONING_PREFIXES.some((p) => m.startsWith(p));
}
