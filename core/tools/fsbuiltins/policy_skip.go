package fsbuiltins

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	corefs "github.com/kameas-ai/kenaz-harness/core/tools/fs"
)

// policySkipper judges every entry a recursive tool walks against the
// gate's path forbids. The gate judges the root a tool is called on, once;
// without this a Cedar forbid on /srv/secret and everything below it did
// not hold for a grep of /srv, and a forbid written only as
// `canonical_path like "/srv/secret/*"` did not hold for a grep of
// /srv/secret itself. Each entry is asked of corefs.Gate.Forbidden (deny
// only: no prompt, no grant) before the walk descends into it, reads it or
// lists it; a forbidden directory is pruned with everything below it, a
// forbidden file or link is skipped. An in-tree link is judged on where it
// points as well as on its own path. A nil skipper (no gate) skips nothing.
type policySkipper struct {
	ctx  context.Context
	gate *corefs.Gate
	// root is the resolved location the tool walks; shown is the caller's
	// spelling of it, the lexical path the forbids are judged on.
	root, shown string
	skipped     []string
}

func policySkipperFor(ctx context.Context, gate *corefs.Gate, root, shown string) *policySkipper {
	if gate == nil {
		return nil
	}
	return &policySkipper{ctx: ctx, gate: gate, root: root, shown: shown}
}

// forbids reports whether policy forbids reading the entry d at path (a
// path below root), and records it when so.
func (s *policySkipper) forbids(path string, d fs.DirEntry) bool {
	if s == nil {
		return false
	}
	resolved := path
	if d.Type()&fs.ModeSymlink != 0 {
		// Where the link leads: reading or listing through it is a read
		// of that location. A link that cannot be resolved is judged on
		// its own path.
		if t, ok := corefs.ResolveFor(corefs.OpRead, path); ok {
			resolved = t
		}
	}
	if forbidden, _ := s.gate.Forbidden(s.ctx, corefs.OpRead, underShown(path, s.root, s.shown), resolved); !forbidden {
		return false
	}
	s.skipped = append(s.skipped, path)
	return true
}

// wrap puts the policy check in front of a walkNoFollow callback: a
// forbidden directory is not descended into (filepath.SkipDir), a
// forbidden file never reaches fn.
func (s *policySkipper) wrap(fn func(string, fs.DirEntry, *os.File) error) func(string, fs.DirEntry, *os.File) error {
	if s == nil {
		return fn
	}
	return func(path string, d fs.DirEntry, parent *os.File) error {
		if s.forbids(path, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		return fn(path, d, parent)
	}
}

// maxPolicyNotePaths bounds how many skipped paths the note names; a
// forbid on a large tree would otherwise put every one in the result.
const maxPolicyNotePaths = 20

// note is the result text for the entries policy kept the tool out of,
// each shown through show (the caller's spelling); empty when none was.
func (s *policySkipper) note(show func(string) string) string {
	if s == nil || len(s.skipped) == 0 {
		return ""
	}
	n := len(s.skipped)
	if n > maxPolicyNotePaths {
		n = maxPolicyNotePaths
	}
	shown := make([]string, n)
	for i, p := range s.skipped[:n] {
		shown[i] = show(p)
	}
	out := "skipped by policy: " + strings.Join(shown, ", ")
	if more := len(s.skipped) - n; more > 0 {
		out += fmt.Sprintf(" and %d more", more)
	}
	return out
}

// joinNotes joins the non-empty notes with "; ".
func joinNotes(notes ...string) string {
	var out []string
	for _, n := range notes {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, "; ")
}
