package toolloop

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// More than MaxConfirmArgs arguments: the extra ones are never dropped
// silently. A marker says how many are missing, and ArgsIncomplete is true.
// (Reported by iOS while mirroring this rule: 64 harmless keys plus a
// "path" key showed 64 rows and no path, and Approve ran the full input.)
func TestDisplayArgs_OmittedMarker(t *testing.T) {
	args := map[string]any{}
	for i := 0; i < MaxConfirmArgs; i++ {
		args[fmt.Sprintf("a%03d", i)] = "harmless"
	}
	args["path"] = "/etc/passwd" // sorts after a000..a063
	got := DisplayArgs(args)
	if len(got) != MaxConfirmArgs+1 {
		t.Fatalf("len = %d, want %d shown plus the marker", len(got), MaxConfirmArgs+1)
	}
	last := got[len(got)-1]
	if last.Kind != ConfirmArgKindOmitted || last.Omitted != 1 || last.Name != ConfirmArgOmittedName ||
		!strings.Contains(last.Value, "1 more arguments not shown") {
		t.Fatalf("marker = %+v", last)
	}
	for _, a := range got[:MaxConfirmArgs] {
		if a.Kind == ConfirmArgKindOmitted || a.Name == "path" {
			t.Fatalf("unexpected entry among the shown arguments: %+v", a)
		}
	}
	if !ArgsIncomplete(got) {
		t.Fatal("ArgsIncomplete = false with arguments left out")
	}

	// Exactly MaxConfirmArgs: everything shown, no marker.
	delete(args, "path")
	full := DisplayArgs(args)
	if len(full) != MaxConfirmArgs || ArgsIncomplete(full) {
		t.Fatalf("at the cap: len %d, incomplete %v", len(full), ArgsIncomplete(full))
	}
}

// Bidi overrides and zero-width characters in names and values are shown
// as visible escapes, so an argument can't read differently from what it is.
func TestDisplayArgs_InvisibleCharactersEscaped(t *testing.T) {
	got := DisplayArgs(map[string]any{
		"pa​th": "invoice‮txt.exe",
		"list":       []any{"a⁦b"},
	})
	byName := map[string]ConfirmArg{}
	for _, a := range got {
		byName[a.Name] = a
	}
	p, ok := byName[`pa\u{200B}th`]
	if !ok {
		t.Fatalf("zero-width space in the name not escaped: %+v", got)
	}
	if p.Value != `invoice\u{202E}txt.exe` {
		t.Fatalf("RLO in the value not escaped: %q", p.Value)
	}
	if l := byName["list"]; !strings.Contains(l.Value, `a\u{2066}b`) {
		t.Fatalf("isolate inside a JSON value not escaped: %q", l.Value)
	}
	// Default-ignorable fillers that aren't Cf are escaped too.
	if got := escapeInvisible("a\u3164b\u034Fc"); got != `a\u{3164}b\u{34F}c` {
		t.Fatalf("Hangul filler / CGJ not escaped: %q", got)
	}
	// Plain text, including non-ASCII letters, emoji without joiners and an
	// emoji variation selector, is untouched.
	plain := DisplayArgs(map[string]any{"name": "Zoë 🚀 日本 ❤\uFE0F"})
	if plain[0].Value != "Zoë 🚀 日本 ❤\uFE0F" {
		t.Fatalf("plain text changed: %q", plain[0].Value)
	}
}

// The bus refuses to approve a call whose arguments couldn't all be shown,
// for a single approval, an always-allow, and approve-all; a denial passes
// through unchanged, and a complete call in the same batch is approved.
func TestConfirmBus_RefusesApprovalWhenArgsIncomplete(t *testing.T) {
	t.Parallel()
	incomplete := []ConfirmArg{{Name: "a", Kind: "string", Value: "x"},
		{Name: ConfirmArgOmittedName, Kind: ConfirmArgKindOmitted, Value: "3 more", Omitted: 3}}

	for _, tc := range []struct {
		name    string
		resolve func(*ConfirmBus) error
	}{
		{"approve", func(b *ConfirmBus) error {
			return b.Resolve("sess", "c1", ConfirmDecision{Approved: true, RememberSession: true})
		}},
		{"always", func(b *ConfirmBus) error {
			return b.Resolve("sess", "c1", ConfirmDecision{Approved: true, Persist: true})
		}},
		{"approve-all", func(b *ConfirmBus) error {
			b.ResolveBatch("batch-1", ConfirmDecision{Approved: true})
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := NewConfirmBus((&recordingPublisher{}).publish)
			r := req("sess", "c1", "batch-1", "write_file")
			r.Args = incomplete
			done := park(t, bus, context.Background(), r)
			complete := req("sess", "c2", "batch-1", "write_file")
			complete.Args = []ConfirmArg{{Name: "a", Kind: "string", Value: "x"}}
			done2 := park(t, bus, context.Background(), complete)
			waitParked(t, bus, 2)
			if err := tc.resolve(bus); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-done:
				d := got.decision
				if d.Approved || d.Persist || d.RememberSession || d.Reason != ArgsIncompleteDenyReason {
					t.Fatalf("decision = %+v, want a plain denial", d)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Pending did not return")
			}
			if tc.name == "approve-all" {
				if got := <-done2; !got.decision.Approved {
					t.Fatalf("the complete call in the batch was not approved: %+v", got.decision)
				}
			} else {
				_ = bus.Cancel("sess", "c2", "")
			}
		})
	}

	// A denial of an incomplete call keeps its own reason.
	bus := NewConfirmBus((&recordingPublisher{}).publish)
	r := req("sess", "c3", "b", "write_file")
	r.Args = incomplete
	done := park(t, bus, context.Background(), r)
	waitParked(t, bus, 1)
	_ = bus.Resolve("sess", "c3", ConfirmDecision{Approved: false, Reason: "no thanks"})
	if got := <-done; got.decision.Approved || got.decision.Reason != "no thanks" {
		t.Fatalf("denial changed: %+v", got.decision)
	}
}

func waitParked(t *testing.T, bus *ConfirmBus, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for bus.PendingCount() < n {
		if time.Now().After(deadline) {
			t.Fatalf("only %d calls parked, want %d", bus.PendingCount(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
