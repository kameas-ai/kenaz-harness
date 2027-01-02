//go:build darwin

package fsbuiltins_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/tools/fsbuiltins"
)

// A forbid on Outer/Secret (its on-disk case) holds for a grep rooted at
// outer, another spelling of the same directory on a case-insensitive
// volume: the walk's entry outer/Secret is judged on its on-disk case.
func TestGrep_ForbidMatchesOnDiskCaseInWalk(t *testing.T) {
	base := t.TempDir()
	outer := filepath.Join(base, "Outer")
	secret := filepath.Join(outer, "Secret")
	if err := os.MkdirAll(secret, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "outer")); err != nil {
		t.Skip("temp volume is case-sensitive")
	}
	if err := os.WriteFile(filepath.Join(secret, "s.txt"), []byte(forbiddenText), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outer, "a.txt"), []byte("needle plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	g := forbidGate(t, forbidDir(secret))

	m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": filepath.Join(base, "outer")})
	wantNoForbidden(t, m, "a.txt", 1, "s.txt", "Secret")

	// Rooted at a case variant of the forbidden directory itself, the
	// gate refuses the root.
	m = call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": filepath.Join(base, "outer", "secret")})
	if !isError(m) || !strings.Contains(m["error"].(string), "on disk") {
		t.Fatalf("grep of a case variant of the forbidden dir = %v, want denied by the on-disk pass", m)
	}
}
