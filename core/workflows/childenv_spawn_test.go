package workflows

import (
	"context"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
)

// R2 (2026-12-05 sweep): a workflow shell step must not inherit the served
// harness's session secrets.
func TestChildEnv_ShellStepHasNoSessionSecrets(t *testing.T) {
	for _, k := range childenv.Denied() {
		t.Setenv(k, "secret")
	}
	t.Setenv("CHILDENV_AMBIENT", "kept")
	v, err := shellRunner{}.Run(context.Background(), Step{Name: "dump", Cmd: "env"}, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	env := "\n" + v.Text
	for _, k := range childenv.Denied() {
		if strings.Contains(env, "\n"+k+"=") {
			t.Errorf("shell step inherited %s", k)
		}
	}
	if !strings.Contains(env, "\nCHILDENV_AMBIENT=kept") {
		t.Error("shell step lost the ordinary environment")
	}
}
