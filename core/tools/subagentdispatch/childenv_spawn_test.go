package subagentdispatch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
)

// R2 (2026-12-05 sweep): git, run for sub-agent worktrees, must not inherit
// the served harness's session secrets. A stand-in "git" dumps its env.
func TestChildEnv_WorktreeGitHasNoSessionSecrets(t *testing.T) {
	for _, k := range childenv.Denied() {
		t.Setenv(k, "secret")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "fakegit")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nenv\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := (&GitWorktrees{}).run(context.Background(), fake, dir, "status")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	env := "\n" + out
	for _, k := range childenv.Denied() {
		if strings.Contains(env, "\n"+k+"=") {
			t.Errorf("git inherited %s", k)
		}
	}
	if !strings.Contains(env, "\nGIT_TERMINAL_PROMPT=0") {
		t.Error("git lost GIT_TERMINAL_PROMPT=0")
	}
}
