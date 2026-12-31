package hooks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
	corehooks "github.com/kameas-ai/kenaz-harness/core/hooks"
)

// R2 (2026-12-05 sweep): the hook dry-run starts the user's hook command
// for real and must not hand it the served harness's session secrets.
func TestChildEnv_HookDryRunHasNoSessionSecrets(t *testing.T) {
	for _, k := range childenv.Denied() {
		t.Setenv(k, "secret")
	}
	t.Setenv("CHILDENV_AMBIENT", "kept")
	dump := filepath.Join(t.TempDir(), "env.txt")
	h := corehooks.Hook{Kind: corehooks.KindShell, Command: "env > '" + dump + "'; echo '{}'"}
	if _, err := shellDryRun(context.Background(), h, "{}"); err != nil {
		t.Fatalf("shellDryRun: %v", err)
	}
	b, err := os.ReadFile(dump)
	if err != nil {
		t.Fatalf("env dump: %v", err)
	}
	env := "\n" + string(b)
	for _, k := range childenv.Denied() {
		if strings.Contains(env, "\n"+k+"=") {
			t.Errorf("dry-run hook inherited %s", k)
		}
	}
	if !strings.Contains(env, "\nCHILDENV_AMBIENT=kept") {
		t.Error("dry-run hook lost the ordinary environment")
	}
}
