package bash_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
	"github.com/kameas-ai/kenaz-harness/core/tools/bash"
)

// R2 (2026-12-05 sweep): in a workbench the served harness starts with the
// host auth-broker credentials and the session tokens in its environment.
// A process the agent starts through kenaz__bash must inherit none of
// them, on every path: foreground with and without an EnvProvider,
// background, and bash.Run called with an explicit env that carries one.

func setSessionSecrets(t *testing.T) {
	t.Helper()
	for _, k := range childenv.Denied() {
		t.Setenv(k, "secret-"+k)
	}
	t.Setenv("CHILDENV_AMBIENT", "kept")
}

func assertNoSessionSecrets(t *testing.T, path string, env map[string]string) {
	t.Helper()
	for _, k := range childenv.Denied() {
		if _, ok := env[k]; ok {
			t.Errorf("%s: child inherited %s", path, k)
		}
	}
	if env["CHILDENV_AMBIENT"] != "kept" {
		t.Errorf("%s: ordinary environment was not inherited", path)
	}
}

func TestChildEnv_BashForegroundHasNoSessionSecrets(t *testing.T) {
	for _, withProvider := range []bool{false, true} {
		setSessionSecrets(t)
		opts := bash.Options{SandboxRoot: t.TempDir(), Allowlist: []string{"env"}}
		if withProvider {
			opts.EnvProvider = markerProvider
		}
		raw, err := bash.New(opts).Call(context.Background(), json.RawMessage(`{"command":"env"}`))
		if err != nil {
			t.Fatalf("Call: %v", err)
		}
		var res struct {
			Stdout   string `json:"stdout"`
			ExitCode int    `json:"exit_code"`
		}
		if err := json.Unmarshal(raw, &res); err != nil || res.ExitCode != 0 {
			t.Fatalf("result %s (err %v)", raw, err)
		}
		name := "foreground"
		if withProvider {
			name += "+provider"
		}
		assertNoSessionSecrets(t, name, envLines(res.Stdout))
	}
}

func TestChildEnv_BashBackgroundHasNoSessionSecrets(t *testing.T) {
	setSessionSecrets(t)
	reg := newBgRegistry()
	out := filepath.Join(t.TempDir(), "env.txt")
	tool := bash.New(bash.Options{
		SandboxRoot:     t.TempDir(),
		Allowlist:       []string{"env", "sh"},
		BackgroundSpawn: reg.spawn,
		BackgroundEnd:   reg.end,
		EnvProvider:     markerProvider,
	})
	args, _ := json.Marshal(map[string]any{"command": "env > " + out, "run_in_background": true})
	if _, err := tool.Call(context.Background(), args); err != nil {
		t.Fatalf("Call: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, ended := reg.snapshot(); len(ended) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background process never ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read env dump: %v", err)
	}
	assertNoSessionSecrets(t, "background", envLines(string(b)))
}

func TestChildEnv_RunFiltersAnExplicitEnv(t *testing.T) {
	setSessionSecrets(t)
	envBin, err := exec.LookPath("env")
	if err != nil {
		t.Skip("no env binary")
	}
	res, err := bash.Run(context.Background(), bash.RunOpts{
		Argv: []string{envBin},
		Env:  append(os.Environ(), "KENAZ_AUTH_BROKER_TOKEN=copied-in"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	assertNoSessionSecrets(t, "Run(explicit env)", envLines(string(res.Stdout)))
}
