//go:build darwin

package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
)

// caseFoldingDir returns a mixed-case directory in a temp dir, skipping
// the test when the temp volume is case-sensitive.
func caseFoldingDir(t *testing.T) (dir string) {
	t.Helper()
	root := canon(t, t.TempDir())
	dir = filepath.Join(root, "MixedCase")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "mixedcase")); err != nil {
		t.Skip("temp volume is case-sensitive")
	}
	return dir
}

func TestOnDiskCase(t *testing.T) {
	t.Parallel()
	dir := caseFoldingDir(t)
	lower := filepath.Join(filepath.Dir(dir), "mixedcase")
	for in, want := range map[string]string{
		lower:                                  dir,
		filepath.Join(lower, "secret.txt"):     filepath.Join(dir, "Secret.txt"),
		filepath.Join(lower, "new", "Sub.txt"): filepath.Join(dir, "new", "Sub.txt"), // missing remainder kept
		filepath.Join(dir, "Secret.txt"):       filepath.Join(dir, "Secret.txt"),
	} {
		if got := onDiskCase(resolvedOrSelf(in)); got != want {
			t.Errorf("onDiskCase(%s) = %s, want %s", in, got, want)
		}
	}
}

// A forbid written in the on-disk case holds for any spelling of the path
// on a case-insensitive volume, through Evaluate and through Forbidden.
func TestGate_ForbidMatchesOnDiskCase(t *testing.T) {
	t.Parallel()
	dir := caseFoldingDir(t)
	g := NewGate(GateOptions{Engine: forbidEngine(t, dir)})
	ctx := context.Background()
	lower := filepath.Join(filepath.Dir(dir), "mixedcase")

	for _, p := range []string{
		lower,
		filepath.Join(lower, "secret.txt"),
		filepath.Join(lower, "not-there-yet"),
		filepath.Join(filepath.Dir(dir), "MIXEDCASE", "SECRET.TXT"),
	} {
		d, err := g.Evaluate(ctx, OpRead, p)
		if err != nil {
			t.Fatal(err)
		}
		if d.Outcome != cedar.Deny {
			t.Fatalf("Evaluate(%s) = %v (%s), want Deny", p, d.Outcome, d.Reason)
		}
		// Planted violation: it is the on-disk pass that denies — the
		// lexical spelling matches no forbid on its own.
		if !strings.Contains(d.Reason, "on disk") {
			t.Fatalf("Evaluate(%s) denied for %q, not by the on-disk pass", p, d.Reason)
		}
		resolved, _ := resolveFor(OpRead, p)
		if f, _ := g.Forbidden(ctx, OpRead, p, resolved, ""); !f {
			t.Fatalf("Forbidden(%s) = false", p)
		}
	}
	// A sibling that only shares a prefix is not caught.
	other := filepath.Join(filepath.Dir(dir), "mixedcaseother")
	if d, _ := g.Evaluate(ctx, OpRead, other); d.Outcome == cedar.Deny {
		t.Fatalf("Evaluate(%s) = Deny (%s)", other, d.Reason)
	}
}
