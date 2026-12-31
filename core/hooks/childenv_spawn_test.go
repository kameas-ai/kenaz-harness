package hooks

import (
	"context"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
)

// R2 (2026-12-05 sweep): a shell hook is started through commandContext and
// must not inherit the served harness's session secrets.
func TestChildEnv_ShellHookHasNoSessionSecrets(t *testing.T) {
	for _, k := range childenv.Denied() {
		t.Setenv(k, "secret")
	}
	t.Setenv("CHILDENV_AMBIENT", "kept")
	out, err := commandContext(context.Background(), "env").Output()
	if err != nil {
		t.Fatalf("hook command: %v", err)
	}
	env := string(out)
	for _, k := range childenv.Denied() {
		if strings.Contains(env, "\n"+k+"=") || strings.HasPrefix(env, k+"=") {
			t.Errorf("hook inherited %s", k)
		}
	}
	if !strings.Contains(env, "CHILDENV_AMBIENT=kept") {
		t.Error("hook lost the ordinary environment")
	}
}
