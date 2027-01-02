package mlcore

// deps_test.go — mlcore is the import surface for producers outside the
// harness (the Kenaz plugin). Its non-test dependency closure must stay
// inside an exact allowlist: the standard library,
// core/mlproducer/mlstore, and the OTLP proto modules (with the protobuf
// runtime they need). In particular no core/logging (it opens a log file
// and writes to stderr; producers pass their own logger to SetLogger), no
// core/agentgraph, core/tools,
// core/runposture, core/storage (any of it), and no gRPC.

import (
	"os/exec"
	"strings"
	"testing"
)

const modulePath = "github.com/kameas-ai/kenaz-harness"

// allowedModulePkgs are the only harness packages mlcore may depend on.
var allowedModulePkgs = map[string]bool{
	modulePath + "/core/mlproducer/mlstore": true,
	modulePath + "/core/mlproducer/mlcore":  true,
}

// allowedThirdPartyPrefixes are the only non-stdlib, non-harness import
// path prefixes allowed.
var allowedThirdPartyPrefixes = []string{
	"go.opentelemetry.io/proto/otlp/",
	"google.golang.org/protobuf/",
}

// closureViolations returns every dependency outside the allowlist. deps
// are "<importpath> <standard>" lines from go list.
func closureViolations(deps []string) []string {
	var bad []string
	for _, line := range deps {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		path, std := f[0], f[1] == "true"
		switch {
		case std:
		case path == modulePath || strings.HasPrefix(path, modulePath+"/"):
			if !allowedModulePkgs[path] {
				bad = append(bad, path)
			}
		default:
			ok := false
			for _, p := range allowedThirdPartyPrefixes {
				if strings.HasPrefix(path, p) {
					ok = true
					break
				}
			}
			if !ok {
				bad = append(bad, path)
			}
		}
	}
	return bad
}

func TestDependencyClosureIsImportLight(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH")
	}
	out, err := exec.Command(goBin, "list", "-deps", "-f", "{{.ImportPath}} {{.Standard}}", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}
	deps := strings.Split(strings.TrimSpace(string(out)), "\n")
	// Floor: the scan must have seen the packages it is guarding, or an
	// empty listing would pass.
	seen := map[string]bool{}
	for _, l := range deps {
		seen[strings.Fields(l)[0]] = true
	}
	for _, must := range []string{modulePath + "/core/mlproducer/mlcore", modulePath + "/core/mlproducer/mlstore", "go.opentelemetry.io/proto/otlp/logs/v1"} {
		if !seen[must] {
			t.Fatalf("go list -deps did not list %s; the check is not looking at mlcore", must)
		}
	}
	if bad := closureViolations(deps); len(bad) > 0 {
		t.Fatalf("mlcore's dependency closure left its allowlist (stdlib, core/mlproducer/mlstore, OTLP protos + protobuf runtime):\n  %s",
			strings.Join(bad, "\n  "))
	}
}

// Planted violations: the rule must fire for each forbidden class.
func TestClosureViolations_FiresOnForbiddenDeps(t *testing.T) {
	for _, dep := range []string{
		modulePath + "/core/agentgraph",
		modulePath + "/core/tools/bash",
		modulePath + "/core/runposture",
		modulePath + "/core/storage",
		modulePath + "/core/storage/sqlite",
		modulePath + "/core/storage/migrations",
		modulePath + "/core/fleet",
		modulePath + "/core/logging",
		"google.golang.org/grpc",
		"go.opentelemetry.io/proto/otlp/logs/v1", // allowed: not a violation
	} {
		got := closureViolations([]string{"fmt true", dep + " false"})
		wantViolation := !strings.HasPrefix(dep, "go.opentelemetry.io/")
		if (len(got) == 1) != wantViolation {
			t.Errorf("closureViolations(%s) = %v, want violation=%v", dep, got, wantViolation)
		}
	}
	if got := closureViolations([]string{"fmt true", modulePath + "/core/mlproducer/mlstore false"}); len(got) != 0 {
		t.Errorf("allowed deps flagged: %v", got)
	}
}
