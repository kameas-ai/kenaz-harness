//go:build !windows

package mlsidecar

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
)

// R2 (2026-12-05 sweep): the ML engine sidecar is started by the harness
// and must not inherit its session secrets. A stand-in engine dumps its
// env into engine.log (Spawn sends the child's stdout there).
func TestChildEnv_EngineSpawnHasNoSessionSecrets(t *testing.T) {
	for _, k := range childenv.Denied() {
		t.Setenv(k, "secret")
	}
	t.Setenv("CHILDENV_AMBIENT", "kept")
	root := t.TempDir()
	layout := NewLayout(root)
	if err := os.MkdirAll(layout.LeaseDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "fake-engine")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nenv\necho __done__\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (ProcessSpawner{Layout: layout}).Spawn(context.Background(), exe, 0); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	logPath := filepath.Join(root, "engine.log")
	var env string
	for deadline := time.Now().Add(10 * time.Second); ; {
		b, _ := os.ReadFile(logPath)
		if strings.Contains(string(b), "__done__") {
			env = "\n" + string(b)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stand-in engine never finished")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, k := range childenv.Denied() {
		if strings.Contains(env, "\n"+k+"=") {
			t.Errorf("engine inherited %s", k)
		}
	}
	if !strings.Contains(env, "\nCHILDENV_AMBIENT=kept") {
		t.Error("engine lost the ordinary environment")
	}
}
