package fsbuiltins

import (
	"context"
	"fmt"
	"io/fs"
	"strings"

	corefs "github.com/kameas-ai/kenaz-harness/core/tools/fs"
)

// policySkipper judges every entry a recursive tool walks. The gate judges
// the root a tool is called on, once; without this a Cedar forbid on
// /srv/secret and everything below it did not hold for a grep of /srv, a
// forbid written only as `canonical_path like "/srv/secret/*"` did not
// hold for a grep of /srv/secret itself, and a grep of ~ under the starter
// policy read ~/.ssh, which a direct read_file would have prompted for.
//
// An entry is skipped when corefs.Gate.Forbidden denies it (deny only: no
// prompt, no grant) or when it is in the dangerous tier and the walk root
// is not (a dangerous root was already judged, with its own prompt). The
// tools ask before they descend into, read, report or list an entry: a
// skipped directory is pruned with everything below it. An in-tree link
// is judged on the exact target the tool then uses (forbidsTarget), never
// on a separate resolution. A nil skipper (no gate) skips nothing.
type policySkipper struct {
	ctx  context.Context
	gate *corefs.Gate
	// root is the resolved location the tool walks; shown is the caller's
	// spelling of it, the lexical path the forbids are judged on; rootDisk
	// is root in on-disk case, folded once: the names the walk reads are
	// already in on-disk case, so joining them onto it needs no lookup.
	root, shown, rootDisk string
	rootDangerous         bool
	skipped               int
}

func policySkipperFor(ctx context.Context, gate *corefs.Gate, root, shown string) *policySkipper {
	if gate == nil {
		return nil
	}
	disk := corefs.OnDiskCase(root)
	return &policySkipper{
		ctx: ctx, gate: gate, root: root, shown: shown, rootDisk: disk,
		rootDangerous: corefs.IsDangerousAny(shown, root, disk),
	}
}

// forbids judges the entry at path (below root, not a link), and counts it
// when it is skipped.
func (s *policySkipper) forbids(path string) bool {
	if s == nil {
		return false
	}
	return s.judge(underShown(path, s.root, s.shown), path, underShown(path, s.root, s.rootDisk))
}

// forbidsTarget judges the in-tree link at path as a read of target, the
// location the caller resolved and will use.
func (s *policySkipper) forbidsTarget(path, target string) bool {
	if s == nil {
		return false
	}
	return s.judge(underShown(path, s.root, s.shown), target, corefs.OnDiskCase(target))
}

// forbidsEntry is forbids, or for a link forbidsTarget on where it points
// now, for the tools that report a link without reading through it
// (list_dir, glob). A link that cannot be resolved is judged on its own
// path.
func (s *policySkipper) forbidsEntry(path string, d fs.DirEntry) bool {
	if s == nil {
		return false
	}
	if d.Type()&fs.ModeSymlink != 0 {
		target, ok := corefs.ResolveFor(corefs.OpRead, path)
		if !ok {
			target = path
		}
		return s.forbidsTarget(path, target)
	}
	return s.forbids(path)
}

func (s *policySkipper) judge(canonical, resolved, disk string) bool {
	skip := !s.rootDangerous && corefs.IsDangerousAny(canonical, resolved, disk)
	if !skip {
		skip, _ = s.gate.Forbidden(s.ctx, corefs.OpRead, canonical, resolved, disk)
	}
	if skip {
		s.skipped++
	}
	return skip
}

// note is the result text for the entries the skipper kept the tool out
// of: a count only. Naming them would disclose what policy hides.
func (s *policySkipper) note() string {
	if s == nil || s.skipped == 0 {
		return ""
	}
	if s.skipped == 1 {
		return "1 entry skipped by policy"
	}
	return fmt.Sprintf("%d entries skipped by policy", s.skipped)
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

// grepLinkHook, when set (tests only), runs in grep's link branch before
// the link is resolved ("resolve") and after its target is judged, before
// it is opened ("open"): the windows in which a link can be retargeted.
var grepLinkHook func(stage, path string)
