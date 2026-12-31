package stdio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
	coremcp "github.com/kameas-ai/kenaz-harness/core/mcp"
)

// R2 (2026-12-05 sweep): an MCP stdio server the pool spawns must not
// inherit the served harness's session secrets, on the inherited and the
// isolated env path, even when its recipe env names one of them.
func TestPoolOpen_SpawnedServerHasNoSessionSecrets(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	bin := buildFakeServer(t)
	for _, k := range childenv.Denied() {
		t.Setenv(k, "secret")
	}
	for _, isolate := range []bool{false, true} {
		dump := filepath.Join(t.TempDir(), "env.txt")
		p := NewPool(PoolOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := p.Open(ctx, []coremcp.ServerSpec{{
			Name: "zzchildenv", Transport: "stdio", IsolateEnv: isolate,
			Env:     map[string]string{"KENAZ_AUTH_ACCESS_TOKEN": "from-recipe", "ZZ_RECIPE": "kept"},
			Command: []string{sh, "-c", `env > "$0"; exec "$1"`, dump, bin},
		}})
		cancel()
		_ = p.Close(context.Background())
		if err != nil {
			t.Fatalf("isolate=%v: Open: %v", isolate, err)
		}
		b, err := os.ReadFile(dump)
		if err != nil {
			t.Fatalf("isolate=%v: env dump: %v", isolate, err)
		}
		env := "\n" + string(b)
		for _, k := range childenv.Denied() {
			if strings.Contains(env, "\n"+k+"=") {
				t.Errorf("isolate=%v: MCP server inherited %s", isolate, k)
			}
		}
		if !strings.Contains(env, "\nZZ_RECIPE=kept") {
			t.Errorf("isolate=%v: recipe env was dropped", isolate)
		}
	}
}
