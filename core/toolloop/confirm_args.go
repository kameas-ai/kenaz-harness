package toolloop

import (
	"crypto/rand"
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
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
	// Omitted is set only on the marker entry DisplayArgs appends when a
	// call has more than MaxConfirmArgs arguments: it is how many were
	// left out (Kind is ConfirmArgKindOmitted, Name is
	// ConfirmArgOmittedName). A call with omitted arguments can't be
	// reviewed, so it can't be approved: ConfirmBus turns an approval of
	// it into a denial (ConfirmRequest.ArgsIncomplete).
	Omitted int `json:"omitted,omitempty"`
}

const (
	// ConfirmArgKindOmitted is the Kind of the "N more not shown" marker.
	ConfirmArgKindOmitted = "omitted"
	// ConfirmArgOmittedName is the marker's Name. Brackets keep it from
	// passing for a real argument name in a client that predates the
	// marker.
	ConfirmArgOmittedName = "[more arguments]"
)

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
	omitted := 0
	if len(names) > MaxConfirmArgs {
		omitted = len(names) - MaxConfirmArgs
		names = names[:MaxConfirmArgs]
	}
	out := make([]ConfirmArg, 0, len(names)+1)
	for _, name := range names {
		arg, ok := displayOne(p, name, args[name])
		if !ok {
			// A value the pipeline could not process is withheld,
			// never shown raw.
			out = append(out, ConfirmArg{Name: escapeInvisible(name), Kind: jsonKind(args[name]), Value: "(value withheld: could not be redacted)", Redacted: true})
			continue
		}
		out = append(out, arg)
	}
	if omitted > 0 {
		// Never drop arguments silently: the dialog must say the call
		// carries more than it shows, and the call can't be approved.
		out = append(out, ConfirmArg{
			Name:    ConfirmArgOmittedName,
			Kind:    ConfirmArgKindOmitted,
			Value:   strconv.Itoa(omitted) + " more arguments not shown. This call can't be reviewed in full, so it can't be approved here.",
			Omitted: omitted,
		})
	}
	return out
}

// ArgsIncomplete reports whether args (as DisplayArgs produced them) left
// arguments out.
func ArgsIncomplete(args []ConfirmArg) bool {
	for _, a := range args {
		if a.Kind == ConfirmArgKindOmitted || a.Omitted > 0 {
			return true
		}
	}
	return false
}

// escapeInvisible makes format characters (Unicode category Cf: bidi
// overrides and isolates, zero-width spaces and joiners, the BOM, tag
// characters) visible as \u{XXXX}. Unescaped, they let an argument read
// differently from what it is: an RLO can make "exe.txt" display as
// "txt.exe", and a zero-width space makes two names look identical.
//
// Also escaped: the other default-ignorable code points (Hangul fillers,
// the combining grapheme joiner, U+17B4/5), which render as nothing too.
// Variation selectors are left alone: they're default-ignorable but only
// pick a glyph style (the emoji form of ❤), so they can't hide text.
func invisible(r rune) bool {
	if unicode.Is(unicode.Cf, r) {
		return true
	}
	return unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) && !unicode.Is(unicode.Variation_Selector, r)
}

func escapeInvisible(s string) string {
	clean := true
	for _, r := range s {
		if invisible(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for _, r := range s {
		if invisible(r) {
			b.WriteString(`\u{`)
			b.WriteString(strings.ToUpper(strconv.FormatInt(int64(r), 16)))
			b.WriteByte('}')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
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
	arg := ConfirmArg{Name: escapeInvisible(name), Kind: jsonKind(v), Redacted: !sum.NoOp}
	if s, isStr := rv.(string); isStr {
		arg.Value = escapeInvisible(s)
	} else {
		b, err := json.MarshalIndent(rv, "", "  ")
		if err != nil {
			return ConfirmArg{}, false
		}
		arg.Value = escapeInvisible(string(b))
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
