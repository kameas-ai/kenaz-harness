package toolloop

import (
	"crypto/rand"
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"unicode/utf8"

	"github.com/kameas-ai/kenaz-harness/core/event/redact"
)

// ConfirmArg is one argument of a parked tool call, as the approval
// dialog shows it (HARNESSUI-004).
//
// The user is being asked to approve a specific action, so the dialog
// must show what the action is: the path a write goes to, the recipient
// of a message, the body. MCP 2025-06-18 (Tools › Security
// Considerations) asks clients to "show tool inputs to the user before
// calling the server"; OWASP LLM06:2025 Excessive Agency asks for a
// human-in-the-loop approval of high-impact actions, which is only
// informed when the action's parameters are visible.
//
// Value is never the raw argument: it has been through the event-log
// redaction rule (core/event/redact: the DefaultPolicy field paths and
// the DefaultMatchers credential shapes, plus displayExtraMatchers), so
// credentials the model put in an argument reach the dialog as a
// `redacted:<mac>` placeholder.
type ConfirmArg struct {
	// Name is the top-level argument name, or "arguments" when the call
	// carried a non-object payload (a slash command's positional list).
	Name string `json:"name"`
	// Kind is the JSON kind (string, number, boolean, null, array,
	// object), as in SummarizeArgs.
	Kind string `json:"kind"`
	// Value is the redacted value: the string itself for a string, the
	// JSON encoding (indented) for anything else. Capped at
	// MaxConfirmArgValueBytes by keeping its start and its end and
	// dropping the middle (see headAndTail).
	Value string `json:"value"`
	// Truncated is true when the middle of Value was cut out to fit the
	// cap. The dialog says so rather than presenting a partial value as
	// the whole.
	Truncated bool `json:"truncated,omitempty"`
	// Redacted is true when the redaction rule replaced any part of
	// this argument.
	Redacted bool `json:"redacted,omitempty"`
}

const (
	// MaxConfirmArgValueBytes bounds one argument's Value on the wire.
	// Large enough for a typical file body or message, small enough
	// that a pathological argument cannot bloat every pending event.
	MaxConfirmArgValueBytes = 64 << 10
	// MaxConfirmArgs bounds how many arguments one row carries.
	MaxConfirmArgs = 64
)

// displayExtraMatchers are credential shapes the event-log catalog
// (core/event/redact.DefaultMatchers) does not yet carry but the sibling
// redactors (core/sentry, core/sessions/export) do. They ride the
// pipeline's ExtraMatchers hook — the documented operator-extension
// point — rather than widening the shared catalog from here.
var displayExtraMatchers = []redact.Matcher{
	{ID: "openai-key-prefixed", Re: regexp.MustCompile(`\bsk-(?:proj|svcacct|admin|or-v1)-[A-Za-z0-9_-]{20,}`)},
	{ID: "github-fine-grained-pat", Re: regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`)},
	{ID: "google-api-key", Re: regexp.MustCompile(`\bAIzaSy[A-Za-z0-9_-]{33}`)},
	{ID: "aws-temp-key-id", Re: regexp.MustCompile(`\b(?:ASIA|AROA|AGPA|AIPA|ANPA|ANVA|APKA)[0-9A-Z]{16}\b`)},
}

var (
	displayPipelineOnce sync.Once
	displayPipeline     *redact.Pipeline
	displayPipelineErr  error
)

// confirmDisplayPipeline builds the redaction pipeline once per process.
// The HMAC salt is random and never stored: placeholders only need to be
// stable within one dialog, never correlatable with the event log's.
func confirmDisplayPipeline() (*redact.Pipeline, error) {
	displayPipelineOnce.Do(func() {
		salt := make([]byte, 32)
		if _, err := rand.Read(salt); err != nil {
			displayPipelineErr = err
			return
		}
		policy := redact.DefaultPolicy()
		policy.ExtraMatchers = displayExtraMatchers
		displayPipeline, displayPipelineErr = redact.New(policy,
			redact.NewStaticResolver(map[string][]byte{policy.SaltRef.Keychain: salt}))
	})
	return displayPipeline, displayPipelineErr
}

// DisplayArgs renders a tool call's arguments for the approval dialog:
// one ConfirmArg per top-level argument, sorted by name, each redacted
// and capped. It returns nil for a call with no arguments, and nil when
// the redaction pipeline cannot be built — the dialog then falls back to
// ArgsSummary rather than showing anything unredacted.
func DisplayArgs(args map[string]any) []ConfirmArg {
	if len(args) == 0 {
		return nil
	}
	p, err := confirmDisplayPipeline()
	if err != nil || p == nil {
		return nil
	}
	names := make([]string, 0, len(args))
	for k := range args {
		names = append(names, k)
	}
	sort.Strings(names)
	if len(names) > MaxConfirmArgs {
		names = names[:MaxConfirmArgs]
	}
	out := make([]ConfirmArg, 0, len(names))
	for _, name := range names {
		arg, ok := displayOne(p, name, args[name])
		if !ok {
			// A value the pipeline could not process is withheld,
			// never shown raw.
			out = append(out, ConfirmArg{Name: name, Kind: jsonKind(args[name]), Value: "(value withheld: could not be redacted)", Redacted: true})
			continue
		}
		out = append(out, arg)
	}
	return out
}

// DisplayArgsJSON is DisplayArgs for a call whose arguments arrive as
// JSON bytes. An object is split per key; any other payload (a slash
// command's positional array) is shown as one "arguments" entry.
func DisplayArgsJSON(raw []byte) []ConfirmArg {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		return DisplayArgs(obj)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return DisplayArgs(map[string]any{"arguments": v})
}

func displayOne(p *redact.Pipeline, name string, v any) (ConfirmArg, bool) {
	cleaned, sum, err := p.Apply(map[string]any{name: v})
	if err != nil {
		return ConfirmArg{}, false
	}
	var back map[string]any
	if err := json.Unmarshal(cleaned, &back); err != nil {
		return ConfirmArg{}, false
	}
	rv := back[name]
	arg := ConfirmArg{Name: name, Kind: jsonKind(v), Redacted: !sum.NoOp}
	if s, isStr := rv.(string); isStr {
		arg.Value = s
	} else {
		b, err := json.MarshalIndent(rv, "", "  ")
		if err != nil {
			return ConfirmArg{}, false
		}
		arg.Value = string(b)
	}
	if len(arg.Value) > MaxConfirmArgValueBytes {
		arg.Value = headAndTail(arg.Value)
		arg.Truncated = true
	}
	return arg, true
}

// confirmArgTailBytes is how much of the END of an over-cap value the
// dialog keeps. The dangerous part of a long argument is as likely to be
// at the end as at the start (`<64 KiB of padding> && rm -rf ~`, a
// payload appended to a long file body), so a capped value keeps both
// ends and drops the middle, never just the head (HARNESSUI-004).
const confirmArgTailBytes = 16 << 10

// headAndTail cuts v (longer than MaxConfirmArgValueBytes) to its first
// and last bytes, on rune boundaries, with a marker naming how much of
// the middle was left out. The result is at most MaxConfirmArgValueBytes.
func headAndTail(v string) string {
	tailStart := len(v) - confirmArgTailBytes
	for tailStart < len(v) && !utf8.RuneStart(v[tailStart]) {
		tailStart++
	}
	// Reserve room for the marker (its digits are bounded by len(v)).
	headEnd := MaxConfirmArgValueBytes - (len(v) - tailStart) - 64
	for headEnd > 0 && !utf8.RuneStart(v[headEnd]) {
		headEnd--
	}
	omitted := tailStart - headEnd
	return v[:headEnd] + "\n\n… [" + strconv.Itoa(omitted) + " bytes omitted from the middle] …\n\n" + v[tailStart:]
}
