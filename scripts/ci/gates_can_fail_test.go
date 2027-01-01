// This file is the regression test for the bug class the 2026-08-08 CI-gate
// sweep found: gates that pass because they inspected nothing.
//
// Four instances turned up in one night — tag-on-merge fire-and-forgetting the
// release workflow, kenaz-fleet's `go vet` on a module with no packages,
// check-bundle-size.mjs resolving dist/assets against the wrong root, and
// check-css-tokens.mjs crashing ENOENT under a `continue-on-error: true` step.
// The shared shape is a gate whose "clean" verdict is indistinguishable from
// "did not look".
//
// Two properties are asserted here, per gate:
//
//  1. CWD-INDEPENDENCE. Every gate must produce the same verdict from the repo
//     root and from an unrelated directory. Six of these scripts used to print
//     "clean" and exit 0 when run from scripts/ci/, because their hardcoded
//     relative paths (core/, frontend/src) resolved to nothing.
//
//  2. IT ACTUALLY FIRES. A planted violation must make the gate exit non-zero.
//     Testing this is the only way to know; every gate in this directory
//     "looked correct" while being incapable of failing.
//
// THIS TEST RUNS IN CI as its own "gate meta-tests" step in pr.yml's
// test-go job (`go test ./scripts/... -count=1`), separated from the
// `-race` suite deliberately: these tests shell out to mutate a scratch
// tree, and running them concurrently with `-race` poisons the Go
// build cache (sources hashed mid-edit — see CLAUDE.md's "Cross-cutting
// risks" note and spec.md §7 for upgrade-path-coverage-01PMUG01, which
// hit this directly while writing its own planted-violation cases).

package ci_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// repoRoot resolves the repository root from this test file's location.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// runGate executes scripts/ci/<script> with the given working directory and
// returns its exit code plus combined output.
func runGate(t *testing.T, script, workdir string) (int, string) {
	t.Helper()
	scriptPath := filepath.Join(repoRoot(t), "scripts", "ci", script)
	cmd := exec.Command("bash", scriptPath)
	cmd.Dir = workdir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	var exitErr *exec.ExitError
	if ok := asExitError(err, &exitErr); ok {
		return exitErr.ExitCode(), string(out)
	}
	t.Fatalf("running %s: %v (output: %s)", script, err, out)
	return -1, ""
}

// runGateEnv is runGate with extra environment variables layered on top
// of the current process's environment. nil/empty env behaves exactly
// like runGate.
func runGateEnv(t *testing.T, script, workdir string, env map[string]string) (int, string) {
	t.Helper()
	if len(env) == 0 {
		return runGate(t, script, workdir)
	}
	scriptPath := filepath.Join(repoRoot(t), "scripts", "ci", script)
	cmd := exec.Command("bash", scriptPath)
	cmd.Dir = workdir
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	var exitErr *exec.ExitError
	if ok := asExitError(err, &exitErr); ok {
		return exitErr.ExitCode(), string(out)
	}
	t.Fatalf("running %s: %v (output: %s)", script, err, out)
	return -1, ""
}

func asExitError(err error, target **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError)
	if ok {
		*target = e
	}
	return ok
}

// cwdSensitiveGates are the gates that scan a hardcoded repo-relative path.
// Each one previously reported success when invoked from the wrong directory.
var cwdSensitiveGates = []string{
	"check-binding-names.sh",
	"check-emitter-isolation.sh",
	"check-wailsjs-isolation.sh",
	"check-single-persistence-file.sh",
	"check-test-only-symbols.sh",
	"check-no-credential-in-ui.sh",
	"check-no-user-content-in-slog.sh",
	"check-no-credential-in-fleet-logs.sh",
	"check-serve-dispatch-drift.sh",
	"check-builtin-tool-registration.sh",
	"check-single-move-writer.sh",
	"check-session-message-writers.sh",
	"check-cedar-gate-arguments.sh",
	"check-cedar-engine-singleton.sh",
	"check-broker-topic-consumers.sh",
	"check-served-mode-topic-forwarding.sh",
	"check-listpending-coverage.sh",
	"check-upgrade-snapshots-locked.sh",
	"check-destructive-migration-coverage.sh",
	"check-tool-containment-unconditional.sh",
	"check-upgrade-snapshot-present.sh",
	"check-graph-write-paths.sh",
	"check-entrypoint-coverage.sh",
	"check-installer-payload.sh",
	"check-audit-store-before-retention.sh",
	"check-fts-sync.sh",
	"check-bundle-verify-ordering.sh",
	"check-bundle-channel-kinds-sync.sh",
	"check-serve-gap-classification.sh",
	"check-secret-lookup-wiring.sh",
	// controls-and-readouts-that-tell-the-truth-01PMZ808 WP22, AC-063:
	// its old `git rev-parse --show-toplevel 2>/dev/null || pwd` fallback
	// silently used the CALLER's cwd (not the repo root) when invoked
	// from outside any git repository — proven live from a mktemp'd
	// /tmp directory (exit 3 there, exit 0 from the repo root, before
	// the fix). Fixed by switching to lib/ci-gate.sh's BASH_SOURCE[0]
	// self-location, same as every other gate in this list.
	"check-knob-coverage.sh",

	"check-transport-parity.sh",
	"check-recipe-token-substitution.sh",

	// check-dead-nil-branch.sh (UNIT-12, subagent-control-and-
	// background-tasks-01PMZB11): its first draft copied check-nil-
	// optional-deps.sh's `git rev-parse --show-toplevel 2>/dev/null ||
	// pwd` fallback verbatim and hit this exact class during
	// development — from /tmp (outside any git repo) it silently fell
	// back to /tmp itself, then failed with a `go.mod not found` build
	// error instead of scanning the repo. Fixed by sourcing
	// lib/ci-gate.sh (BASH_SOURCE[0] self-location) before this line
	// existed to catch a regression; added here so it stays caught.
	"check-dead-nil-branch.sh",

	// check-risk-gate-decides.sh (WP08, risk-rated-autonomy-01PMRA01):
	// sources lib/ci-gate.sh like every gate in this list, and delegates
	// to a `go run` invocation whose own repoRoot() falls back to
	// os.Getwd() if `git rev-parse --show-toplevel` fails — the same
	// class every other entry here was added to catch.
	"check-risk-gate-decides.sh",

	// check-advice-kinds.sh (WP03, laya-advisors-01LAYA001): sources
	// lib/ci-gate.sh like every gate in this list and delegates to a
	// `go run` invocation whose own repoRoot() falls back to
	// os.Getwd() if `git rev-parse --show-toplevel` fails — the same
	// class every other entry here was added to catch.
	"check-advice-kinds.sh",

	// check-install-provider-coverage.sh (install-framework-01DOGF0B
	// WP03): scans core/install, core/fleet and core/rpc by repo-relative
	// path; sources lib/ci-gate.sh so the verdict is cwd-independent.
	"check-install-provider-coverage.sh",

	// check-semver-lib.sh (release-infra hardening, 2026-10-07): sources
	// lib/ci-gate.sh and then lib/semver.sh by repo-relative path.
	"check-semver-lib.sh",

	// check-ml-producer-minimisation.sh (ml-producer-01MLPRD01 WP04):
	// sources lib/ci-gate.sh and delegates to a `go run` whose repoRoot()
	// falls back to the cwd when git is unavailable — the class this
	// list exists to catch.
	"check-ml-producer-minimisation.sh",

	// check-go-test-shards.sh (2026-10-22, sharded -race suite): sources
	// lib/ci-gate.sh and runs `go list` + the shard lister by repo-relative
	// path.
	"check-go-test-shards.sh",

	// check-child-env.sh (R2, 2026-12-05 sweep): sources lib/ci-gate.sh
	// and runs a checker whose repoRoot() falls back to the cwd when git
	// is unavailable.
	"check-child-env.sh",
}

// TestGates_VerdictIsIndependentOfWorkingDirectory is the direct regression
// test for the class. A gate invoked from a foreign cwd must reach the same
// conclusion it reaches from the repo root — never a vacuous pass.
func TestGates_VerdictIsIndependentOfWorkingDirectory(t *testing.T) {
	// NOT t.Parallel(). TestGates_PlantedViolationFires mutates the REAL
	// repo tree (it writes and removes probe files under root), and this
	// test reads that tree twice — once from the root, once from a foreign
	// cwd — expecting both reads to see the same thing. Running the two in
	// parallel meant the two reads could straddle a plant: PR #294 failed
	// in CI with the root run reporting clean and the foreign run failing
	// on a topic whose subscriber exists (DeferredAskPill.vue). The gate
	// was innocent; the harness was racing itself.
	root := repoRoot(t)

	// NOT t.Parallel() on the SUBTESTS either, and that is the half the
	// PR #294 fix missed. Dropping it from the parent alone is not enough:
	// a parallel subtest pauses and resumes only after the parent function
	// RETURNS, so these subtests were still in flight when the next
	// top-level test — TestGates_PlantedViolationFires — began writing
	// probe files into the real tree. The same symptom recurred on
	// release/v0.65.0 (run 32279405838): root clean, foreign cwd failing on
	// menu:cmd-palette:open, whose subscriber is right there at
	// frontend/src/App.vue:74. The gate was innocent again.
	//
	// These subtests are cheap (two gate invocations each) and there is no
	// reason to overlap them with a test that mutates the tree they read.
	for _, gate := range cwdSensitiveGates {
		t.Run(gate, func(t *testing.T) {
			foreign := t.TempDir()

			rootCode, rootOut := runGate(t, gate, root)
			awayCode, awayOut := runGate(t, gate, foreign)

			if rootCode != awayCode {
				t.Fatalf("%s reaches different verdicts depending on cwd: "+
					"exit %d from the repo root, exit %d from %s.\n"+
					"A gate whose answer depends on where it was invoked can be "+
					"silenced by moving the call site.\n"+
					"root output:\n%s\nforeign-cwd output:\n%s",
					gate, rootCode, awayCode, foreign, rootOut, awayOut)
			}
		})
	}
}

// TestGates_PlantedViolationFires plants a real violation for each gate and
// asserts the gate rejects it. Reading a gate is not evidence it works; every
// no-op found in this sweep read as correct.
func TestGates_PlantedViolationFires(t *testing.T) {
	root := repoRoot(t)

	cases := []struct {
		name       string
		gate       string
		file       string // repo-relative path to create, or "" to append
		append     string // when file already exists, append this instead
		content    string
		env        map[string]string // extra env vars for this case's runGate call, if any
		wantOutput string            // optional: substring the failure output must contain
		// file2/append2/content2: a SECOND plant, applied after the
		// first and cleaned up before it (LIFO). Some violation classes
		// span two files by construction — e.g. I13 clause 4 needs both
		// a `With<Name>(cedar.Gate)` declaration AND a call site in
		// core/rpc/api.go, and the omitted-argument shape only exists
		// once both are present. Empty file2 means "one plant only",
		// leaving every existing case above untouched.
		file2    string
		append2  string
		content2 string
	}{
		{
			name:    "binding-names/double-underscore",
			gate:    "check-binding-names.sh",
			file:    "core/rpc/bindings.go",
			append:  "\nfunc (bnd *Bindings) Zz__Injected() {}\n",
			content: "",
		},
		{
			name: "emitter-isolation/third-caller",
			gate: "check-emitter-isolation.sh",
			file: "core/rpc/views/zz_gate_probe.go",
			// The forbidden call is assembled at runtime rather than written
			// out. check-emitter-isolation.sh greps the whole repo for the
			// literal, so spelling it here would make this test file itself a
			// violation — and it has no allowlist marker to opt out with.
			// (Confirmed the hard way: the gate flagged this file.)
			content: "package views\n\nfunc zzGateProbe() { runtime." + "EventsEmit(nil, \"x\") }\n",
		},
		{
			name:    "wailsjs-isolation/unauthorized-import",
			gate:    "check-wailsjs-isolation.sh",
			file:    "frontend/src/zz_gate_probe.ts",
			content: "import { X } from '../wailsjs/go/rpc/Bindings';\n",
		},
		{
			name:    "single-persistence-file/second-path",
			gate:    "check-single-persistence-file.sh",
			file:    "core/rpc/views/settings/impl.go",
			append:  "\nconst zzGateProbe = \"shadow-settings.json\"\n",
			content: "",
		},
		{
			name:    "test-only-symbols/exported-fake",
			gate:    "check-test-only-symbols.sh",
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\ntype FakeGateProbe struct{}\n",
		},
		{
			name:    "no-credential-in-ui/value-on-credential-type",
			gate:    "check-no-credential-in-ui.sh",
			file:    "frontend/src/zz_gate_probe.ts",
			content: "export interface ZzGateProbeCredential {\n  value: string;\n}\n",
		},
		{
			// 2026-08-25 review finding: a reviewer planted
			// `client_secret?: string;` directly into WireRecipeAuth in
			// harnessClient.ts and this gate reported clean, exit 0, for
			// two independent reasons. (1) WireRecipeAuth doesn't end in
			// Reference/Credential/Secret, so the type-name regex never
			// selected its block. (2) Even for a selected block, the old
			// field regex matched only the BARE words value/secret/
			// password/apiKey/token — "client_secret" doesn't start with
			// "secret", so it slipped the field check too. This plants
			// both gaps together in one isolated file: an Auth-suffixed
			// type carrying a compound client_secret field, the same
			// shape the review found in production.
			name:    "no-credential-in-ui/client-secret-on-auth-type",
			gate:    "check-no-credential-in-ui.sh",
			file:    "frontend/src/zz_gate_probe_auth.ts",
			content: "interface ZzGateProbeAuth {\n  client_id?: string;\n  client_secret?: string;\n}\n",
		},
		{
			// 2026-08-25 hardening: the type-name regex demanded the
			// literal `interface` keyword, so a `type X = {...}` alias
			// with an identical shape was invisible even though TS
			// treats the two forms interchangeably for object shapes.
			name:    "no-credential-in-ui/type-alias-evasion",
			gate:    "check-no-credential-in-ui.sh",
			file:    "frontend/src/zz_gate_probe_alias.ts",
			content: "export type ZzGateProbeAliasAuth = {\n  client_id?: string;\n  client_secret?: string;\n};\n",
		},
		{
			// 2026-08-25 round-5 hardening: the field regexes anchored on
			// `^\s*`, which cannot cross the space after a TS member
			// modifier. `readonly clientSecret: string` therefore evaded
			// every trigger word. `readonly` is an ordinary TS idiom, so
			// this was a plausible non-adversarial miss rather than a
			// contrived evasion.
			name:    "no-credential-in-ui/readonly-modifier-evasion",
			gate:    "check-no-credential-in-ui.sh",
			file:    "frontend/src/zz_gate_probe_readonly.ts",
			content: "export interface ZzGateProbeReadonlyAuth {\n  readonly clientSecret: string;\n}\n",
		},
		{
			// Same round: a leading quote on a quoted key matched neither
			// `\s` nor `[a-zA-Z0-9_]`, so `'client_secret': string` was
			// invisible to the trigger regex.
			name:    "no-credential-in-ui/quoted-key-evasion",
			gate:    "check-no-credential-in-ui.sh",
			file:    "frontend/src/zz_gate_probe_quoted.ts",
			content: "export interface ZzGateProbeQuotedAuth {\n  'client_secret': string;\n}\n",
		},
		{
			// 2026-08-25 hardening: the field regex needed `^\s*` at the
			// start of a physical LINE, so an entire single-line
			// declaration — `interface FooAuth { client_secret: string }`
			// all on one row — put the field after the `interface`
			// keyword on that same line and never matched at line-start.
			name:    "no-credential-in-ui/single-line-body-evasion",
			gate:    "check-no-credential-in-ui.sh",
			file:    "frontend/src/zz_gate_probe_oneline.ts",
			content: "interface ZzGateProbeOnelineAuth { client_secret: string }\n",
		},
		{
			// 2026-08-25 hardening: the type-name regex only matched
			// "Auth" as a literal SUFFIX of the identifier, so a real
			// production type — DeviceAuthBeginResult
			// (frontend/src/lib/harnessClient.ts:2515), the OAuth
			// device-flow result and the single most likely place a
			// token would actually land — was never selected because
			// "Auth" sits in the middle of the name, not at the end.
			// This plants the same shape: "Auth" as a mid-word
			// PascalCase component.
			name:    "no-credential-in-ui/auth-mid-word-evasion",
			gate:    "check-no-credential-in-ui.sh",
			file:    "frontend/src/zz_gate_probe_midword.ts",
			content: "export interface DeviceAuthZzGateProbeResult {\n  userCode: string;\n  accessToken: string;\n}\n",
		},
		{
			name: "slog-privacy/non-slog-receiver",
			gate: "check-no-user-content-in-slog.sh",
			file: "core/rpc/zz_gate_probe.go",
			// `logger.` not `slog.` — the receiver spelling the gate was blind
			// to, and the one 86% of this codebase's log calls actually use.
			content: "package rpc\n\nfunc zzGateProbe(p string) { logger.Info(\"saved\", \"Path\", p) }\n",
		},
		{
			// provider-credentials-client-01PCCLI01 WP04. The probe file
			// name puts it in the namespace store's own scope
			// (core/secrets/fleet_credentials*.go).
			name:       "fleet-cred-logs/one-line-value",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(plaintext []byte) { logger.Info(\"stored\", \"value\", string(plaintext)) }\n",
			wantOutput: "forbidden attribute key",
		},
		{
			// A multi-line call — the shape the line-oriented slog-privacy
			// gate cannot see — logging a locator variable.
			name:       "fleet-cred-logs/multi-line-locator",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(loc string) {\n\tslog.Warn(\n\t\t\"fleet key write failed\",\n\t\t\"where\", loc,\n\t)\n}\n",
			wantOutput: "raw-secret identifier loc",
		},
		{
			// Spec §10.4: uck_auth is never logged, including as a typed
			// attribute built out of line.
			name:       "fleet-cred-logs/typed-attr-uck-auth",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nvar zzGateProbe = slog.String(\"uck_auth\", \"x\")\n",
			wantOutput: "forbidden attribute key \"uck_auth\"",
		},
		{
			// A new file anywhere under core/ joins the scope the moment it
			// names the namespace store — no script edit needed.
			name:       "fleet-cred-logs/new-caller-joins-scope",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/rpc/zz_gate_probe.go",
			content:    "package rpc\n\nfunc zzGateProbe(_ *secrets.FleetCredentialStore, secret string) { log.Printf(\"got %s\", secret) }\n",
			wantOutput: "raw-secret identifier secret",
		},
		{
			// Review shape 1: logging.L().Info — the repo's dominant spelling, a call (not an identifier) before the dot.
			name:       "fleet-cred-logs/review-1-logging-chain",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(v []byte) { logging.L().Info(\"stored\", \"value\", string(v)) }\n",
			wantOutput: "forbidden attribute key \"value\"",
		},
		{
			// Review shape 2: an apiKey identifier.
			name:       "fleet-cred-logs/review-2-apikey-ident",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(apiKey string) { slog.Info(\"x\", \"k\", apiKey) }\n",
			wantOutput: "raw-secret identifier apiKey",
		},
		{
			// Review shape 3: a bare key identifier.
			name:       "fleet-cred-logs/review-3-key-ident",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(key string) { slog.Info(\"x\", \"k\", key) }\n",
			wantOutput: "raw-secret identifier key",
		},
		{
			// Review shape 4: pt (plaintext) identifier.
			name:       "fleet-cred-logs/review-4-pt-ident",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(pt string) { logger.Warn(\"x\", \"k\", pt) }\n",
			wantOutput: "raw-secret identifier pt",
		},
		{
			// Review shape 5: a token identifier.
			name:       "fleet-cred-logs/review-5-token-ident",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(token string) { logging.L().Debug(\"x\", \"t\", token) }\n",
			wantOutput: "raw-secret identifier token",
		},
		{
			// Review shape 6: a key-shaped literal in the message (assembled at runtime; matched by core/fleet/secretshape.go's patterns).
			name:       "fleet-cred-logs/review-6-key-shaped-message",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe() { logging.L().Info(\"loaded " + zzFakeAnthropicKey() + "\") }\n",
			wantOutput: "key-shaped literal",
		},
		{
			// Review shape 7: fmt.Sprintf building the message inline.
			name:       "fleet-cred-logs/review-7-inline-sprintf",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(secret string) { logging.L().Info(fmt.Sprintf(\"got %s\", secret)) }\n",
			wantOutput: "raw-secret identifier secret",
		},
		{
			// Review shape 8: a Sprintf result bound to a variable, then logged.
			name:       "fleet-cred-logs/review-8-sprintf-variable",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(plaintext string) {\n\tmsg := fmt.Sprintf(\"%s\", plaintext)\n\tlogger.Info(msg)\n}\n",
			wantOutput: "\"msg\" assigned from fmt.Sprintf",
		},
		{
			// Review shape 9: logger.With(...) attrs.
			name:       "fleet-cred-logs/review-9-logger-with",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(x string) { logger.With(\"value\", x).Info(\"y\") }\n",
			wantOutput: "forbidden attribute key \"value\"",
		},
		{
			// Review shape 10: log.Printf / fmt.Fprintf(os.Stderr) feeding a stream.
			name:       "fleet-cred-logs/review-10-printf",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nfunc zzGateProbe(locator string) { log.Printf(\"%s\", locator); fmt.Fprintf(os.Stderr, \"%s\", locator) }\n",
			wantOutput: "raw-secret identifier locator",
		},
		{
			// Round-2 review 1: a struct with a secret field rendered whole by %+v.
			name:       "fleet-cred-logs/round2-1a-struct-sprintf-v",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\ntype zzProbeCfg struct {\n\tName   string\n\tAPIKey string\n}\n\nfunc zzGateProbe(c zzProbeCfg) { slog.Info(fmt.Sprintf(\"cfg %+v\", c)) }\n",
			wantOutput: "secret field APIKey",
		},
		{
			// Round-2 review 1: the same struct as a slog value, secret only by its json tag.
			name:       "fleet-cred-logs/round2-1b-struct-slog-value-json-tag",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\ntype zzProbeCfg struct {\n\tName string\n\tCred string `json:\"access_token\"`\n}\n\nfunc zzGateProbe(c *zzProbeCfg) { slog.Info(\"cfg\", \"c\", c) }\n",
			wantOutput: "secret field Cred",
		},
		{
			// Round-2 review 2: an error built from a key, logged later.
			name:       "fleet-cred-logs/round2-2a-errors-new",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\nfunc zzGateProbe(apiKey string) {\n\terr := errors.New(apiKey)\n\tslog.Warn(\"failed\", \"err\", err)\n}\n",
			wantOutput: "\"err\" assigned from errors.New(...) of raw-secret identifier apiKey",
		},
		{
			// Round-2 review 2: fmt.Errorf wrapping a key, logged via .Error().
			name:       "fleet-cred-logs/round2-2b-errorf-error-string",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\nfunc zzGateProbe(plaintext string) {\n\terr := fmt.Errorf(\"bad key %s\", plaintext)\n\tslog.Warn(\"failed\", \"e\", err.Error())\n}\n",
			wantOutput: "Error() of \"err\" assigned from fmt.Errorf",
		},
		{
			// Round-2 review 3: s := string(buf); log(s).
			name:       "fleet-cred-logs/round2-3a-string-conversion-assigned",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\nfunc zzGateProbe(buf []byte) {\n\ts := string(buf)\n\tslog.Info(\"read\", \"s\", s)\n}\n",
			wantOutput: "\"s\" assigned from bytes-to-text conversion",
		},
		{
			// Round-2 review 3: taint through :=, var and = in one function.
			name:       "fleet-cred-logs/round2-3b-alias-chain",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\nfunc zzGateProbe(key string) {\n\tx := key\n\tvar y = x\n\tvar z string\n\tz = y\n\tslog.Info(\"x\", \"v\", z)\n}\n",
			wantOutput: "\"z\" assigned from \"y\" assigned from \"x\" assigned from raw-secret identifier key",
		},
		{
			// Round-2 review 4: a key literal split with + (folded by the type checker before shape-matching).
			name:       "fleet-cred-logs/round2-4-split-literal",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\nconst zzPrefix = \"sk-\" + \"ant-\"\n\nfunc zzGateProbe() { slog.Info(\"loaded \" + zzPrefix + \"" + zzFakeAnthropicKeyTail() + "\") }\n",
			wantOutput: "key-shaped literal",
		},
		{
			// Round-2 review 5: a method value, f := l.Info; f(..., key).
			name:       "fleet-cred-logs/round2-5-method-value",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/secrets/fleet_credentials_zz_gate_probe.go",
			content:    "package secrets\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\n\nfunc zzGateProbe(apiKey string) {\n\tf := slog.Default().Info\n\tf(\"k\", \"v\", apiKey)\n}\n",
			wantOutput: "raw-secret identifier apiKey",
		},
		{
			// A *credref.Cred passed straight to slog, under a name (h) no identifier rule knows. Cred redacts itself, but logging a credential handle at all is the violation.
			name:       "fleet-cred-logs/round3-cred-slog-pointer",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/llm/credref/zz_gate_probe.go",
			content:    "package credref\n\nimport (\n\t\"fmt\"\n\t\"log\"\n\t\"log/slog\"\n)\n\nvar _ = fmt.Sprint\nvar _ = log.Print\nvar _ = slog.Info\n\nfunc zzGateProbe(h *Cred) { slog.Info(\"resolved\", \"h\", h) }\n",
			wantOutput: "credential handle credref.Cred rendered (pointer)",
		},
		{
			// A Cred value formatted by %v into a message that is logged later.
			name:       "fleet-cred-logs/round3-cred-sprintf-value",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/llm/credref/zz_gate_probe.go",
			content:    "package credref\n\nimport (\n\t\"fmt\"\n\t\"log\"\n\t\"log/slog\"\n)\n\nvar _ = fmt.Sprint\nvar _ = log.Print\nvar _ = slog.Info\n\nfunc zzGateProbe(h Cred) {\n\tmsg := fmt.Sprintf(\"got %v\", h)\n\tslog.Info(msg)\n}\n",
			wantOutput: "credential handle credref.Cred rendered (value)",
		},
		{
			// The handle's own String() in a log attribute.
			name:       "fleet-cred-logs/round3-cred-string-method",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/llm/credref/zz_gate_probe.go",
			content:    "package credref\n\nimport (\n\t\"fmt\"\n\t\"log\"\n\t\"log/slog\"\n)\n\nvar _ = fmt.Sprint\nvar _ = log.Print\nvar _ = slog.Info\n\nfunc zzGateProbe(h *Cred) { slog.Warn(\"x\", \"h\", h.String()) }\n",
			wantOutput: "String() of credential handle credref.Cred",
		},
		{
			// A struct holding a *Cred, rendered whole by %+v into log.Printf.
			name:       "fleet-cred-logs/round3-cred-in-struct",
			gate:       "check-no-credential-in-fleet-logs.sh",
			file:       "core/llm/credref/zz_gate_probe.go",
			content:    "package credref\n\nimport (\n\t\"fmt\"\n\t\"log\"\n\t\"log/slog\"\n)\n\nvar _ = fmt.Sprint\nvar _ = log.Print\nvar _ = slog.Info\n\ntype zzHolder struct {\n\tID string\n\tC  *Cred\n}\n\nfunc zzGateProbe(z zzHolder) { log.Printf(\"%+v\", z) }\n",
			wantOutput: "field C pointer",
		},
		{
			name: "agentgraph-convergence/I5-second-ask-store",
			gate: "check-agentgraph-convergence.sh",
			// A second store forks by declaring the AskBus read half
			// somewhere that does not ride core/elicitation. Planted in
			// an existing package (rather than a new one) so it trips I5
			// specifically and not I7's orphan-package rule.
			file:   "core/rpc/views/sessions/impl.go",
			append: "\ntype zzGateProbeAskStore struct{}\n\nfunc (zzGateProbeAskStore) LookupAnswer(runID, nodeID string) (string, bool) {\n\treturn \"\", false\n}\n",
		},
		{
			name: "builtin-tool-registration/unregistered-tool-package",
			gate: "check-builtin-tool-registration.sh",
			// The kenaz__monitor class: a package under core/tools/ that
			// declares a model-facing tool name and that no wiring site
			// ever imports, so no model can call it. Invisible to the
			// registered-tools tripwire, which only walks the tools that
			// DID register.
			file:    "core/tools/zzgateprobe/tool.go",
			content: "package zzgateprobe\n\nconst ToolName = \"kenaz__zz_gate_probe\"\n",
		},
		{
			name: "builtin-tool-registration/mcp-builtin-unregistered-tool-package",
			gate: "check-builtin-tool-registration.sh",
			// FR-008/AC-009 (mcp-connector-lifecycle-01PMMC01 WP05): before
			// this WP, TOOLS_ROOT pinned the scan to core/tools/, so
			// core/mcp/builtin/ was invisible to I11 — the exact blind
			// spot the harness-self MCP server (core/mcp/builtin/harness)
			// sat in. Plants a sibling package under core/mcp/builtin/
			// that no production file imports.
			file:    "core/mcp/builtin/zzgateprobe/tool.go",
			content: "package zzgateprobe\n\nconst ToolName = \"zz_gate_probe\"\n",
		},
		{
			name: "builtin-tool-registration/harness-self-manager-never-assigned",
			gate: "check-builtin-tool-registration.sh",
			// model-harness-toolset-01MHTS001 WP03 (H-2): the
			// harness_read_get_status / harness_write_install_mcp_recipe
			// class — a registered harness-self handler nil-checks a
			// Managers field that buildHarnessManagers never assigns, so
			// the tool is advertised and always fails "not configured".
			file:       "core/mcp/builtin/harness/handlers.go",
			append:     "\nfunc (m Managers) handleZzGateProbe() (any, error) {\n\tif m.ZzGateProbe == nil {\n\t\treturn nil, errNotConfigured\n\t}\n\treturn nil, nil\n}\n",
			wantOutput: "harness-self-manager:ZzGateProbe",
		},
		{
			// Security review L5: a compound nil-check used to yield only
			// its FIRST field (m.Providers, which is wired), so the second
			// — never assigned — slipped through.
			name:       "builtin-tool-registration/harness-self-manager-compound-nil-check",
			gate:       "check-builtin-tool-registration.sh",
			file:       "core/mcp/builtin/harness/handlers.go",
			append:     "\nfunc (m Managers) handleZzGateProbeCompound() (any, error) {\n\tif m.Providers == nil || nil == m.ZzGateProbeCompound {\n\t\treturn nil, errNotConfigured\n\t}\n\treturn nil, nil\n}\n",
			wantOutput: "harness-self-manager:ZzGateProbeCompound",
		},
		{
			// Security review L5: a commented-out assignment in the wiring
			// file used to count as wiring.
			name:       "builtin-tool-registration/harness-self-manager-comment-assignment",
			gate:       "check-builtin-tool-registration.sh",
			file:       "core/mcp/builtin/harness/handlers.go",
			append:     "\nfunc (m Managers) handleZzGateProbeComment() (any, error) {\n\tif m.ZzGateProbeComment == nil {\n\t\treturn nil, errNotConfigured\n\t}\n\treturn nil, nil\n}\n",
			file2:      "core/rpc/harness_wiring.go",
			append2:    "\n// m.ZzGateProbeComment = notWiredYet{}\n",
			wantOutput: "harness-self-manager:ZzGateProbeComment",
		},
		{
			// WP02 re-review: a TRAILING comment that contains an
			// assignment used to count as wiring.
			name:       "builtin-tool-registration/harness-self-manager-trailing-comment-assignment",
			gate:       "check-builtin-tool-registration.sh",
			file:       "core/mcp/builtin/harness/handlers.go",
			append:     "\nfunc (m Managers) handleZzGateProbeTrailing() (any, error) {\n\tif m.ZzGateProbeTrailing == nil {\n\t\treturn nil, errNotConfigured\n\t}\n\treturn nil, nil\n}\n",
			file2:      "core/rpc/harness_wiring.go",
			append2:    "\nvar _ = 0 // m.ZzGateProbeTrailing = later\n",
			wantOutput: "harness-self-manager:ZzGateProbeTrailing",
		},
		{
			// WP02 re-review: an assignment inside a /* */ block used to
			// count as wiring.
			name:       "builtin-tool-registration/harness-self-manager-block-comment-assignment",
			gate:       "check-builtin-tool-registration.sh",
			file:       "core/mcp/builtin/harness/handlers.go",
			append:     "\nfunc (m Managers) handleZzGateProbeBlock() (any, error) {\n\tif m.ZzGateProbeBlock == nil {\n\t\treturn nil, errNotConfigured\n\t}\n\treturn nil, nil\n}\n",
			file2:      "core/rpc/harness_wiring.go",
			append2:    "\n/*\n\tm.ZzGateProbeBlock = notYet{}\n*/\n",
			wantOutput: "harness-self-manager:ZzGateProbeBlock",
		},
		{
			name: "single-move-writer/second-seam-caller",
			gate: "check-single-move-writer.sh",
			// The convergence violation the transcript-move seam exists
			// to prevent: a second production caller of
			// Manager.AppendTranscriptEntry, i.e. a second path by which
			// move-kind rows reach session_messages. Two writers means
			// two definitions of what a move IS, and the pair that
			// drifts is the one that ships an orphaned tool_use to a
			// provider (the classic 400).
			//
			// Planted in an existing package so it does not also trip
			// I7's orphan-package rule.
			file:   "core/rpc/views/sessions/impl.go",
			append: "\nfunc zzGateProbeSecondMoveWriter(m *session.Manager) {\n\t_, _ = m.AppendTranscriptEntry(nil, \"\", session.TranscriptEntry{})\n}\n",
		},
		{
			name: "single-move-writer/move-field-assigned-outside-the-seam",
			gate: "check-single-move-writer.sh",
			// The in-package half the compiler cannot see: session.Message's
			// move fields are unexported, so only core/session can touch
			// them — and inside core/session, only moves.go may.
			file:   "core/session/manager.go",
			append: "\nfunc zzGateProbeMoveAssign(m *Message) { m.moveKind = MoveKindFinal }\n",
		},
		{
			name: "single-move-writer/inline-struct-literal",
			gate: "check-single-move-writer.sh",
			// The same violation gofmt would actually produce. A short
			// composite literal stays on one line, so the struct-literal
			// key is NOT at the start of its line — the shape the
			// original line-anchored pattern waved through.
			file:   "core/session/manager.go",
			append: "\nfunc zzGateProbeInlineLiteral() Message { return Message{moveKind: MoveKindFinal, moveTurnSpanID: \"t\"} }\n",
		},
		{
			name: "single-move-writer/column-helper-called-elsewhere",
			gate: "check-single-move-writer.sh",
			// Minting move metadata with zero characters matching the
			// assignment pattern: the assignment lives in moves.go, so
			// only the CALL is out of place. A helper any core/session
			// file can reach is the single-writer rule with a hole in it.
			file:   "core/session/manager.go",
			append: "\nfunc zzGateProbeHelperMint(m *Message) {\n\tapplyMoveColumns(m, sql.NullString{String: \"final\", Valid: true}, sql.NullInt64{}, sql.NullString{})\n}\n",
		},
		{
			name: "single-move-writer/direct-sql-on-the-move-columns",
			gate: "check-single-move-writer.sh",
			// The bypass that never touches session.Message at all:
			// unexported fields, the seam and every Go-level clause are
			// blind to an UPDATE that names the columns directly.
			file:    "core/session/zz_gate_probe.go",
			content: "package session\n\nconst zzGateProbeSQL = \"UPDATE session_messages SET move_index = ?, turn_span_id = ?\"\n",
		},
		{
			name: "single-move-writer/sql-with-a-json-tag-in-a-trailing-comment",
			gate: "check-single-move-writer.sh",
			// Clause 2c skips struct-tag lines so the stream event's
			// json:"move_index" tag can mirror the column. The first cut
			// of that skip matched `.*json:"` ANYWHERE on the line, which
			// meant a trailing comment naming the tag switched the clause
			// off for a line of real SQL. The skip is now shape-anchored;
			// this pins that it stays so.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nconst zzGateProbeSQL = \"UPDATE session_messages SET move_index = 1\" // mirrors json:\"move_index\"\n",
		},
		{
			name: "single-move-writer/sql-with-a-json-tag-in-an-sql-comment",
			gate: "check-single-move-writer.sh",
			// The same bypass without needing a Go comment at all: `--`
			// is SQL's comment marker, so this is one valid statement in
			// a raw string that the substring skip waved through.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nconst zzGateProbeSQL = `\nUPDATE session_messages SET turn_span_id = ? -- json:\"turn_span_id\"\n`\n",
		},
		{
			name: "single-move-writer/model-layer-args-assigned-outside-the-seam",
			gate: "check-single-move-writer.sh",
			// model-moves-transcript-01PMCH01 WP03 widened the gate to the
			// MODEL LAYER's raw tool arguments. A second writer for those
			// is worse than one for the display metadata: raw arguments
			// stamped off-seam skip AppendTranscriptEntry's
			// tool_call-only validation, so they can land on a row the
			// display surface renders.
			file:   "core/session/manager.go",
			append: "\nfunc zzGateProbeModelArgsMint(m *Message) {\n\tm.modelToolArgs = map[string]string{\"x\": \"y\"}\n}\n",
		},
		{
			name: "single-move-writer/direct-sql-on-the-model-args-column",
			gate: "check-single-move-writer.sh",
			// The SQL-level bypass for the same field: an UPDATE naming
			// model_tool_args reaches the durable row without touching
			// session.Message at all.
			file:    "core/session/zz_gate_probe.go",
			content: "package session\n\nconst zzGateProbeSQL = \"UPDATE session_messages SET model_tool_args = ?\"\n",
		},
		{
			name: "single-move-writer/map-key-line-carrying-sql",
			gate: "check-single-move-writer.sh",
			// 2026-10-05 (release/v0.87.0) narrowed clause 2c to skip a
			// map-key assignment naming a column as an EVENT-LOG payload
			// key (agentgraph's startPayload["turn_span_id"] = env.TurnSpanID).
			// The skip admits only a bare identifier/selector on the RHS;
			// this pins that a line of the same opening shape whose RHS is
			// SQL text is still caught, so the narrowing is not a bypass.
			// The negative half (the event-key shape alone stays clean) is
			// TestSingleMoveWriterGate_EventLogMapKeyIsNotSQL.
			file:       "core/rpc/zz_gate_probe.go",
			content:    "package rpc\n\nfunc zzGateProbe(m map[string]any) {\n\tm[\"turn_span_id\"] = \"UPDATE session_messages SET move_index = 1\"\n}\n",
			wantOutput: "core/rpc/zz_gate_probe.go",
		},
		{
			name: "single-move-writer/map-key-shape-in-a-raw-sql-string",
			gate: "check-single-move-writer.sh",
			// The same narrowing seen from inside a multi-line raw string:
			// a line that LOOKS like the skipped map-key shape must not
			// switch the clause off for the SQL lines around it.
			file:       "core/rpc/zz_gate_probe.go",
			content:    "package rpc\n\nconst zzGateProbeSQL = `\np[\"turn_span_id\"] = x\nUPDATE session_messages SET turn_span_id = ?\n`\n",
			wantOutput: "core/rpc/zz_gate_probe.go",
		},
		{
			name: "cedar-gate-arguments/allowall-as-call-argument",
			gate: "check-cedar-gate-arguments.sh",
			// The A1 shape: a gate handed cedar.AllowAll{} at the point
			// of construction, so it can never be replaced by a real
			// engine. Every Gate*/Check* helper still HAS call sites, so
			// I10 sees nothing wrong — the defect is the argument.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nvar zzGateProbe = cedar.NewLLMPolicyGuard(cedar.AllowAll{})\n",
		},
		{
			name: "cedar-gate-arguments/allowall-as-struct-field",
			gate: "check-cedar-gate-arguments.sh",
			// Same defect wearing a composite literal — the exact shape
			// of the memory-write gate before 2026-08-16.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nvar zzGateProbe = memoryGateAdapter{gate: cedar.AllowAll{}}\n",
		},
		{
			name: "cedar-gate-arguments/placeholder-never-replaced",
			gate: "check-cedar-gate-arguments.sh",
			// Clause 1 wearing a variable name. The legitimate idiom
			// (`var g cedar.Gate = AllowAll{}` THEN `if e != nil { g = e }`)
			// is deliberately not flagged, so the gate has to check that
			// the replacement actually exists — otherwise renaming the
			// literal into a variable silences it.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nfunc zzGateProbe() cedar.Gate {\n\tvar g cedar.Gate = cedar.AllowAll{}\n\treturn g\n}\n",
		},
		{
			name: "cedar-gate-arguments/config-gate-field-omitted",
			gate: "check-cedar-gate-arguments.sh",
			// The A2 half, and the reason a string-grep for AllowAll is
			// not enough: an omitted Config field leaves a nil gate,
			// which every helper short-circuits to
			// Allow("no engine wired (default-allow)"). There is no
			// literal anywhere to find — only the absence of one.
			file:    "core/rpc/views/zzgateprobe/impl.go",
			content: "package zzgateprobe\n\nimport \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\ntype Config struct {\n\tCedar cedar.Gate\n}\n",
		},
		{
			name: "cedar-gate-arguments/allowall-as-wrapped-call-argument",
			gate: "check-cedar-gate-arguments.sh",
			// gofmt's own output for a call too long for one line puts the
			// argument on its own line, where there is no '(' to anchor
			// on. The first cut of this gate anchored on '(' or ':' and
			// was therefore silenced by formatting the exact call its
			// header cites as defect A1. Caught by exclusion instead:
			// AllowAll is a violation unless it is an assignment RHS or a
			// return.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nvar zzGateProbe = cedar.NewLLMPolicyGuard(\n\tcedar.AllowAll{},\n)\n",
		},
		{
			name: "cedar-gate-arguments/allowall-in-slice-literal",
			gate: "check-cedar-gate-arguments.sh",
			// A composite-literal ELEMENT rather than a field value: '{'
			// precedes it, not '(' or ':'.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nvar zzGateProbe = []cedar.Gate{cedar.AllowAll{}}\n",
		},
		{
			name: "cedar-gate-arguments/config-gate-field-hidden-by-comment",
			gate: "check-cedar-gate-arguments.sh",
			// Field discovery used to anchor the type at end-of-line, so a
			// single trailing comment on the declaration removed the field
			// from clause 3's view — and adding one is a natural thing to
			// do while introducing the omission. Same for a struct tag.
			file:    "core/rpc/views/zzgateprobe/impl.go",
			content: "package zzgateprobe\n\nimport \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\ntype Config struct {\n\tCedar cedar.Gate // the policy gate\n}\n",
		},
		{
			// I13 clause 4 (model-authored-graphs-01PMGA01 UNIT-8(b)):
			// a cedar.Gate wired through a functional option rather than
			// a Config struct field — the shape clause 3 cannot see
			// because the agentgraph Manager has no Config struct
			// (C-010, manager.go:153's NewManager takes ...ManagerOption).
			// This plants a With<Name>(cedar.Gate) option that api.go
			// never references at all, mirroring the sibling
			// config-gate-field-omitted case one level up (a func
			// instead of a struct field).
			name:       "cedar-gate-arguments/with-option-never-called",
			gate:       "check-cedar-gate-arguments.sh",
			wantOutput: "WithZzGateProbeNeverCalled",
			file:       "core/rpc/views/zzgateprobe2/impl.go",
			content: "package zzgateprobe2\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"type Option func()\n\n" +
				"func WithZzGateProbeNeverCalled(g cedar.Gate) Option {\n" +
				"\treturn func() { _ = g }\n" +
				"}\n",
		},
		{
			// The other clause-4 branch: the option IS called at
			// api.go's wiring site, but with a literal nil — the exact
			// mutation tasks.md names ("drop the WithCedarGate(...)
			// argument from api.go"). This is what reverting
			// graphview.WithGraphCedarGate(graphCedarGate) to
			// graphview.WithGraphCedarGate(nil) at api.go:6941 looks
			// like, without hand-editing the real production wiring
			// line (a reversible-by-construction two-file plant
			// instead: file2 declares the option in an EXISTING
			// imported package/alias — graphview — so the api.go append
			// is genuinely valid Go, not merely gate-shaped text).
			name:       "cedar-gate-arguments/with-option-called-with-nil",
			gate:       "check-cedar-gate-arguments.sh",
			wantOutput: "core/rpc/api.go",
			file:       "core/rpc/views/agentgraph/zz_gate_probe_cedar_option.go",
			content: "package agentgraph\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"func WithZzGateProbeCalledWithNil(g cedar.Gate) ManagerOption {\n" +
				"\treturn func(m *Manager) { _ = g }\n" +
				"}\n",
			file2:   "core/rpc/api.go",
			append2: "\n\nvar zzGateProbeCalledWithNil = graphview.WithZzGateProbeCalledWithNil(nil)\n",
		},
		{
			// Finding #96 (CI-gate-hardening, 2026-09-14): clause 4's
			// "nested-call permit" sub-check — resolve a With*(cedar.Gate)
			// option's NESTED-CALL argument one level and flag it if the
			// callee unconditionally returns cedar.AllowAll{} — had NO
			// planted-violation proof anywhere in this file before this
			// commit, despite being the exact mechanism PR #302's review
			// finding motivated (see this clause's own header comment in
			// check-cedar-gate-arguments.sh). That gap hid a real bug: the
			// callee-name extraction sed script was double-quoted with a
			// bare `$#` inside it — bash's special "argument count"
			// parameter, not two literal characters — so bash silently
			// mangled the script before sed ever ran it, and the mangled
			// script failed identically on both BSD and GNU sed. The
			// failure was masked by a trailing `|| true`, so `callee` came
			// back empty and this whole detection branch fell through to
			// `continue` — the gate reported clean on every nested-call
			// With* site in the tree, including the real
			// `bundle.WithGate(a.cedarGate())` production call, without
			// ever checking what the callee actually returns.
			//
			// This plant reproduces the real shape: a With*(cedar.Gate)
			// option called with `<receiver>.<Method>()` where Method is
			// a real method (not a free function — see
			// check-cedar-gate-arguments.sh's own comment on this plant
			// for why the callee must have a receiver) whose body
			// unconditionally returns cedar.AllowAll{}. Two files, same
			// two-plant shape as with-option-called-with-nil above: file
			// declares the option against the EXISTING graphview alias;
			// file2 appends both the AllowAll-returning receiver method
			// AND the call site to core/rpc/api.go, since the callee-body
			// scan (`find core -name '*.go' ...`) reads real files on
			// disk, not an overlay.
			name:       "cedar-gate-arguments/with-option-nested-call-permit",
			gate:       "check-cedar-gate-arguments.sh",
			wantOutput: "clause 4, nested-call permit",
			file:       "core/rpc/views/agentgraph/zz_gate_probe_nested_permit.go",
			content: "package agentgraph\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"func WithZzGateProbeNestedPermit(g cedar.Gate) ManagerOption {\n" +
				"\treturn func(m *Manager) { _ = g }\n" +
				"}\n",
			file2: "core/rpc/api.go",
			append2: "\n\ntype zzGateProbeNestedPermitReceiver struct{}\n\n" +
				"func (z zzGateProbeNestedPermitReceiver) NestedPermitCallee() cedar.Gate {\n" +
				"\treturn cedar.AllowAll{}\n" +
				"}\n\n" +
				"var zzGateProbeNestedPermitRecv zzGateProbeNestedPermitReceiver\n\n" +
				"var zzGateProbeNestedPermitCalled = graphview.WithZzGateProbeNestedPermit(zzGateProbeNestedPermitRecv.NestedPermitCallee())\n",
		},
		{
			// B4 (unwired sweep, release/v0.72.0), clause 5's type-widening
			// half: a Config-struct field whose type is NOT literally
			// cedar.Gate but IS witnessed as *cedar.Engine-satisfied in the
			// SAME FILE (`var _ <Type> = (*cedar.Engine)(nil)`) — the exact
			// shape permissions.Config.Engine has (impl.go:23). Clause 3
			// alone is blind to this: it only matches a field typed
			// literally `cedar.Gate`. api.go's real permissionsview.Config
			// literal IS caught this way — this plant proves the mechanism
			// fires on an orphan package too, not just the real one.
			name: "cedar-gate-arguments/clause5-config-witnessed-engine-field-omitted",
			gate: "check-cedar-gate-arguments.sh",
			file: "core/rpc/views/zzgateprobe3/impl.go",
			content: "package zzgateprobe3\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"type Engine interface{ Reload() error }\n\n" +
				"var _ Engine = (*cedar.Engine)(nil)\n\n" +
				"type Config struct {\n\tEngine Engine\n}\n",
		},
		{
			// B4, clause 5's struct-name-widening half: a cedar.Gate-typed
			// field in a struct named Impl, not Config — the exact shape
			// contextsync.Impl.Gate has (impl.go:33). Clause 3 only scans
			// `type Config struct` blocks, so it cannot see this at all;
			// nothing else in the gate family could until clause 5.
			name: "cedar-gate-arguments/clause5-impl-gate-field-never-constructed",
			gate: "check-cedar-gate-arguments.sh",
			file: "core/rpc/views/zzgateprobe4/impl.go",
			content: "package zzgateprobe4\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"type Impl struct {\n\tGate cedar.Gate\n}\n",
		},
		{
			// B4's third field: chat.Config.SecretLookup, wired inside
			// buildChatRunner (core/rpc/api.go). This has no witness (its
			// concrete implementer, *secrets.ExposureIndex, lives in a
			// different package with no compile-time assertion anywhere)
			// and no cedar.Gate typing, so it does not fit
			// check-cedar-gate-arguments.sh's charter at all — it is
			// covered by the standalone check-secret-lookup-wiring.sh
			// instead. That script checks EVERY chat.Config{} literal in
			// api.go, not just the first, specifically so a planted second
			// literal can prove the field-omission detection fires without
			// touching buildChatRunner's real, correct one — appended
			// as an unreachable top-level var so it is valid Go, not
			// merely gate-shaped text.
			name:       "secret-lookup-wiring/second-literal-omits-field",
			gate:       "check-secret-lookup-wiring.sh",
			wantOutput: "literal #2",
			file:       "core/rpc/api.go",
			append:     "\n\nvar zzGateProbeSecondChatConfig = chat.Config{\n\tKernel: nil,\n}\n",
		},
		{
			name: "cedar-engine-singleton/second-call-site",
			gate: "check-cedar-engine-singleton.sh",
			// The WP05 defect exactly (consent-surfaces-truth-01PMTR01): a
			// second buildCedarGate/buildCedarEngineOrNil call site outside
			// the one construction call in rpc.New produces a SECOND,
			// independent *cedar.Engine with its own private PolicySet —
			// invisible to check-cedar-gate-arguments.sh (I13), which
			// checks the ARGUMENT at a call (is it AllowAll{}/nil?), not
			// the instance count. Thirteen such sites passed I13 clean
			// pre-hoist because every one of them passed a real, non-
			// AllowAll argument.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nvar zzGateProbeSecondEngine = buildCedarGate(\"/tmp/zz-gate-probe\")\n",
			// A non-zero exit alone would also be satisfied by a gate that
			// is permanently broken — the exact weak form the runner's
			// comment below warns about, and which this campaign has
			// already shipped once (check-tests-are-hermetic.sh). Pin the
			// message check 1 produces so the proof is about THIS
			// violation.
			wantOutput: "call sites construct a Cedar engine independently",
		},
		{
			name: "cedar-engine-singleton/direct-newengine-bypass",
			gate: "check-cedar-engine-singleton.sh",
			// The escape hatch check 1 alone cannot see: a hand-built
			// cedar.NewEngine(...) call that never goes through
			// buildCedarGate/buildCedarEngineOrNil at all, so counting
			// calls to those two names would miss it.
			file: "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"var zzGateProbeDirectEngine, _ = cedar.NewEngine(cedar.Options{})\n",
			// Must be check 2's message specifically: check 1 still sees
			// exactly one builder call here, so a failure mentioning call
			// sites would mean the gate fired for the wrong reason.
			wantOutput: "NewEngine( appears 3 time(s)",
		},
		{
			name: "cedar-engine-singleton/aliased-import-newengine-bypass",
			gate: "check-cedar-engine-singleton.sh",
			// The alias hole: `cedarpolicy "…/core/policy/cedar"` is an
			// idiom this repo already uses (core/rpc/contextbootstrap_
			// wiring.go:41, core/rpc/views/settings/fleet.go:15), so a
			// second engine can be constructed under any local name. A
			// gate anchored on the literal `cedar.NewEngine(` is blind to
			// it — verified by planting this exact file and watching the
			// pre-fix gate exit 0.
			file: "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\n" +
				"import cedarpolicy \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"var zzGateProbeAliasEngine, _ = cedarpolicy.NewEngine(cedarpolicy.Options{})\n",
			wantOutput: "NewEngine( appears 3 time(s)",
		},
		{
			// engine-publication-01ENPUB01 WP-H1 follow-up: the signer CLI's
			// trust.NewEngine forced an allowlist onto Check 2 (the broad
			// pattern's first true non-cedar NewEngine). This case proves
			// the allowlist is SELECTOR-scoped, not file-scoped: a
			// different constructor planted in the allowlisted file is
			// still counted. Proven live during the gate change (manual
			// plant → "appears 3 time(s)" → restored clean).
			name:       "cedar-engine-singleton/allowlisted-file-different-selector-still-counted",
			gate:       "check-cedar-engine-singleton.sh",
			file:       "cmd/kenaz-ml-sign/main.go",
			append:     "\n\nvar zzGateProbeOtherEngine, _ = zzprobe.NewEngine(struct{}{})\n",
			wantOutput: "NewEngine( appears 3 time(s)",
		},
		{
			// Same change, other direction: an allowlist line whose
			// file+selector matches NOTHING must fail the gate — the
			// shrink-monotonically rule enforced mechanically, so a
			// deleted construction cannot leave a dangling excuse that
			// would silently cover a future hit. The path must be a real
			// file (otherwise the malformed-path rejection fires first).
			name:       "cedar-engine-singleton/stale-allowlist-entry-fails",
			gate:       "check-cedar-engine-singleton.sh",
			file:       "scripts/ci/allowlists/cedar-engine-singleton.txt",
			append:     "\ncmd/kenaz-ml-sign/main.go:zzprobe.NewEngine(\n",
			wantOutput: "stale allowlist entry",
		},
		{
			// Review F7 of the allowlist change: an entry with no
			// ':<selector>' excused the WHOLE file (e_sel degenerated to
			// the path itself under the old substring matching) — proven
			// by planting cedar.NewEngine beside it. Malformed entries
			// are rejected, never skipped.
			name:       "cedar-engine-singleton/allowlist-entry-without-selector-rejected",
			gate:       "check-cedar-engine-singleton.sh",
			file:       "scripts/ci/allowlists/cedar-engine-singleton.txt",
			append:     "\ncmd/kenaz-ml-sign/main.go\n",
			wantOutput: "malformed allowlist entry (no ':<selector>')",
		},
		{
			// F7's worst shape: an empty selector made `grep -F ""` match
			// every hit line, turning the entry into a file-wide (and with
			// an unanchored path, directory-wide) excuse. The selector must
			// be exactly '<pkg>.NewEngine('.
			name:       "cedar-engine-singleton/allowlist-empty-selector-rejected",
			gate:       "check-cedar-engine-singleton.sh",
			file:       "scripts/ci/allowlists/cedar-engine-singleton.txt",
			append:     "\ncmd/kenaz-ml-sign/main.go:\n",
			wantOutput: "malformed allowlist entry (selector",
		},
		{
			// F7: a path that is not an existing regular file (deleted,
			// moved, or a directory prefix) is rejected rather than
			// matched as a substring — under the old matching,
			// "kenaz-ml-sign/:NewEngine(" excused an entire directory.
			name:       "cedar-engine-singleton/allowlist-nonfile-path-rejected",
			gate:       "check-cedar-engine-singleton.sh",
			file:       "scripts/ci/allowlists/cedar-engine-singleton.txt",
			append:     "\nzz/nonexistent/probe.go:zzprobe.NewEngine(\n",
			wantOutput: "malformed allowlist entry (path",
		},
		{
			name: "cedar-engine-singleton/engine-built-outside-core-rpc",
			gate: "check-cedar-engine-singleton.sh",
			// The scope hole: the singleton promise is process-wide, but a
			// gate scanning only core/rpc cannot see a second engine built
			// in any other package under core/. Verified the same way.
			file: "core/policy/zzgateprobe/probe.go",
			content: "package zzgateprobe\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"var ZzGateProbeEngine, _ = cedar.NewEngine(cedar.Options{})\n",
			wantOutput: "NewEngine( appears 3 time(s)",
		},
		{
			// vm-execution-surface-truth-01PMZD14 WP03 (HV-03/UNIT-1, G-1).
			// The cmd/ scope hole this WP closes: before widening Check 2's
			// scan root from core/ alone to core/+cmd/, a hand-built
			// *cedar.Engine anywhere under cmd/ — most concretely
			// cmd/harness-vm, which owns its own Cedar-gated model-call
			// path (agentexec.go) — bypassed the singleton exactly as
			// completely as one built under core/, and this gate could not
			// see it. VERIFIED pre-widening: with CORE_ROOT="core" alone,
			// the gate reported "no other production caller under core"
			// with this exact construction sitting one directory over
			// (spec.md §0.3, §4.1 D-2 — the evasion R-4 rejects).
			name: "cedar-engine-singleton/engine-built-under-cmd",
			gate: "check-cedar-engine-singleton.sh",
			file: "cmd/zzgateprobe/probe.go",
			content: "package zzgateprobe\n\n" +
				"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
				"var ZzGateProbeEngine, _ = cedar.NewEngine(cedar.Options{})\n",
			wantOutput: "NewEngine( appears 3 time(s)",
		},
		{
			name: "slog-privacy/typed-attr-constructor",
			gate: "check-no-user-content-in-slog.sh",
			file: "core/rpc/zz_gate_probe.go",
			// slog.String(...) is how a multi-line log call spells its keys.
			content: "package rpc\n\nvar zzGateProbe = slog.String(\"Prompt\", p)\n",
		},
		{
			name: "onboarding-starter-tools/unregistered-tool-name",
			// The planted tool name itself — printed only in the gate's
			// unregistered-names listing, so a gate that fails for any
			// other reason (or crashes) does not satisfy this proof.
			wantOutput: "harness_nonexistent_tool",
			gate:       "check-onboarding-starter-tools.sh",
			// The code.md:23 class (first-run-onboarding-01PMOB01 WP04): a
			// shipped starter prompt naming a harness_* tool register.go
			// does not register — the exact shape that let
			// harness_write_propose_cedar_policy survive its own deletion.
			// Appended to an existing starter (chat.md) rather than a new
			// file so the planted name lands inside the *.md glob the gate
			// actually scans.
			file:   "core/mcp/builtin/harness/onboarding/chat.md",
			append: "\n\nCall `harness_nonexistent_tool` to finish up.\n",
		},
		{
			name: "broker-topic-consumers/unconsumed-topic-const",
			// The planted const's own violation line — the gate prints
			// `ident = "value" (file:line) has no frontend subscriber…`
			// only when it actually derived and rejected this topic.
			wantOutput: `TopicNobodyReads = "nobody:reads-this"`,
			gate:       "check-broker-topic-consumers.sh",
			// self-update-repair-01PMUP01 WP06, spec §6: the planted-violation
			// proof the spec names by its exact variable name. A Topic* const
			// with no frontend subscriber, no Go subscriber, no
			// passthroughTopics entry, and no allowlist line — nobody
			// annotates it, so the gate's derived input set must catch it
			// on its own, not because someone declared it a violation.
			file:    "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\nconst TopicNobodyReads = \"nobody:reads-this\"\n",
		},
		{
			// G-0 (connector-lifecycle-truth-01PMZ303 UNIT-8, spec.md §1.12
			// R-6). Before this correction, a topic const's OWN
			// declaring/subscribing call satisfied the gate's pass-2
			// window — this is EXACTLY UNIT-0's independently-reproduced
			// ★3 shape (a Topic* const + one Subscribe call + no
			// publisher, no other consumer) that the register's stated
			// gate-extension obligation ("declaring the topic constant
			// enables the gate to cover it") turned out not to fix. The
			// unconsumed-topic-const case above tests a topic with NO
			// Subscribe call anywhere; this one specifically tests a topic
			// WITH a Subscribe call — self-registration only — which the
			// pre-correction gate treated as covered (exit 0, "clean").
			name: "broker-topic-consumers/self-subscribe-only",
			// The planted const's own violation line — same requirement
			// as unconsumed-topic-const above: the gate must have
			// actually derived and rejected THIS topic, not failed for an
			// unrelated reason.
			wantOutput: `TopicGateProbeSelfSubscribe = "gate-probe:self-subscribe"`,
			gate:       "check-broker-topic-consumers.sh",
			file:       "core/rpc/zz_gate_probe.go",
			content: "package rpc\n\n" +
				"const TopicGateProbeSelfSubscribe = \"gate-probe:self-subscribe\"\n\n" +
				"type zzGateProbeSubscriber interface {\n" +
				"\tSubscribe(view, kind string, ch chan any) (string, error)\n" +
				"}\n\n" +
				"func zzGateProbeWireSelfSubscribe(s zzGateProbeSubscriber, ch chan any) {\n" +
				"\t_, _ = s.Subscribe(\"gate-probe\", TopicGateProbeSelfSubscribe, ch)\n" +
				"}\n",
		},
		{
			// PR #336 review item 2. check-served-mode-topic-forwarding.sh's
			// FIRST EVER planted-violation proof: a Topic* const with a real
			// frontend `useEventStream` subscriber, no entry in
			// core/serve/wsstream.go's passthroughTopics, and no allowlist
			// line — exactly the mcp:health-changed shape MUST FIX 1 found.
			// Two plants, same reason I13 clause 4 needs two: the defect
			// only exists once BOTH the Go const and the frontend
			// subscriber are present (either half alone is inert — a const
			// nobody subscribes to is I14's problem, not this gate's; a
			// subscriber with no matching const can't happen, there is
			// nothing to look up).
			name: "served-mode-topic-forwarding/subscribed-not-forwarded",
			// The planted const's own violation line — the gate must have
			// actually derived and rejected THIS topic, not failed for an
			// unrelated reason (e.g. a syntax error in the probe files).
			wantOutput: `TopicZzGateProbeServedForward = "zzgateprobe:served-forward"`,
			gate:       "check-served-mode-topic-forwarding.sh",
			file:       "core/rpc/zz_gate_probe_servedtopic.go",
			content: "package rpc\n\n" +
				"// TopicZzGateProbeServedForward is planted by gates_can_fail_test.go's\n" +
				"// check-served-mode-topic-forwarding.sh proof and removed after the\n" +
				"// test runs.\n" +
				"const TopicZzGateProbeServedForward = \"zzgateprobe:served-forward\"\n",
			file2: "frontend/src/zz_gate_probe_servedtopic.ts",
			content2: "// Planted by gates_can_fail_test.go's\n" +
				"// check-served-mode-topic-forwarding.sh proof; removed after the test\n" +
				"// runs.\n" +
				"import { useEventStream } from './lib/useEventStream';\n\n" +
				"useEventStream<null>('zzgateprobe:served-forward', () => {});\n",
		},
		{
			name: "listpending-coverage/no-client-reader",
			// The planted binding's own failure line ("<fam>_ListPending
			// has no reader in …") — exit-code-only would also pass for
			// a gate that dies parsing bindings.go.
			wantOutput: "ZzGateProbe_ListPending has no reader",
			gate:       "check-listpending-coverage.sh",
			// The A11 shape exactly: a *_ListPending binding whose body
			// compiles and whose doc comment (if any) reads correctly, with
			// zero callers anywhere in harnessClient.ts. This is precisely
			// what let Permissions_ListPending sit dead for as long as it
			// did — the method LOOKED wired because it existed end to end
			// on the Go side.
			file:   "core/rpc/bindings.go",
			append: "\nfunc (b *Bindings) ZzGateProbe_ListPending() ([]FlatPermissionRequest, error) {\n\treturn nil, nil\n}\n",
		},
		{
			// upgrade-path-coverage-01PMUG01 WP02. Byte-mutate an already
			// COMMITTED snapshot file (core/storage/sqlite/testdata/
			// upgrade/v0.63.0/dump.sql — committed in this mission's own
			// WP01 commit, so it is present at HEAD by the time this test
			// runs) and confirm the gate rejects the mismatch. The gate's
			// real comparison base in CI is origin/main (see the script's
			// header) — UPGRADE_SNAPSHOTS_BASE_REF=HEAD here points it at
			// this branch's own last commit instead, which already
			// contains the unmutated file, so this exercises the SAME
			// git-diff codepath the CI gate uses, not a mock of it.
			name: "upgrade-snapshots-locked/byte-mutation",
			// The mutated file's own violation line, not the gate's
			// "[upgrade-snapshots-locked]" label — the label prefixes
			// EVERY failure this gate can emit, including "BASE_REF does
			// not resolve", so matching it would still pass for a gate
			// that can no longer find its comparison base at all.
			wantOutput: "v0.63.0/dump.sql differs from its merge-base",
			gate:       "check-upgrade-snapshots-locked.sh",
			file:       "core/storage/sqlite/testdata/upgrade/v0.63.0/dump.sql",
			append:     "-- zzGateProbe: this byte must not be here\n",
			env:        map[string]string{"UPGRADE_SNAPSHOTS_BASE_REF": "HEAD"},
		},
		{
			// upgrade-path-coverage-01PMUG01 WP03 (I14). A migration
			// whose Up() runs DROP TABLE with no populated-table test
			// referencing its ID and no allowlist entry must fail.
			name: "destructive-migration-coverage/uncovered-drop-table",
			// The planted migration's own ID, not the gate's
			// "[destructive-migration-coverage]" label — the label also
			// prefixes "checkdestructivemigrations failed to build", so
			// matching it would let a compile-broken checker satisfy
			// this proof.
			wantOutput: "storage/97-zz-gate-probe",
			gate:       "check-destructive-migration-coverage.sh",
			file:       "core/rpc/views/zzgateprobe/migration_probe.go",
			content: "package zzgateprobe\n\n" +
				"import (\n" +
				"\t\"context\"\n\n" +
				"\t\"github.com/kameas-ai/kenaz-harness/core/storage/migrations\"\n" +
				")\n\n" +
				"func zzGateProbeMigration() migrations.Migration {\n" +
				"\treturn migrations.Migration{\n" +
				"\t\tID:            \"storage/97-zz-gate-probe\",\n" +
				"\t\tVersion:       97,\n" +
				"\t\tOwningMission: \"storage\",\n" +
				"\t\tUpSource:      \"DROP " + "TABLE zz_gate_probe_table\",\n" +
				"\t\tUp: func(ctx context.Context, tx migrations.WriteTx) error {\n" +
				"\t\t\t_, err := tx.Exec(ctx, \"DROP " + "TABLE zz_gate_probe_table\")\n" +
				"\t\t\treturn err\n" +
				"\t\t},\n" +
				"\t}\n" +
				"}\n",
		},
		{
			// upgrade-path-coverage-01PMUG01 WP05 (FR-4b). Replants the
			// exact shape core/rpc/api_narrative_gate_boot_test.go had
			// before its fix: rpc.New(c) with no WithSettingsStore
			// override, so the settings store resolves through
			// settings.NewFileStoreFromEnv() -> os.UserConfigDir() (the
			// gate's sentinel HOME while this test runs; the developer's
			// real config dir on an unguarded run) and then a real write
			// (SetMemoryNarrativeEnabled) lands in it. This is a NEW
			// probe file rather than an edit to the real (now-fixed)
			// test file, matching the house convention elsewhere in this
			// table (zz_gate_probe.go) of planting the violation
			// alongside the real code rather than mutating it in place.
			name: "tests-are-hermetic/unsandboxed-settings-write",
			// Deliberately the PLANTED write's own path, not the gate's
			// generic header. The header appears for any sentinel change
			// at all — including the .kenaz/harness.log write that made
			// this gate fail unconditionally before it was carved out —
			// so matching on it would still pass for a gate that is
			// simply broken. settings.json is written only by the probe.
			wantOutput: "kenaz-harness/settings.json",
			gate:       "check-tests-are-hermetic.sh",
			file:       "core/rpc/zz_gate_probe_unsandboxed_settings_test.go",
			content: "package rpc\n\n" +
				"import (\n" +
				"\t\"context\"\n" +
				"\t\"testing\"\n\n" +
				"\t\"github.com/kameas-ai/kenaz-harness/core\"\n" +
				")\n\n" +
				"func TestZzGateProbeUnsandboxedSettingsWrite(t *testing.T) {\n" +
				"\tc, err := core.New(core.Options{DataDir: t.TempDir()})\n" +
				"\tif err != nil {\n" +
				"\t\tt.Fatalf(\"core.New: %v\", err)\n" +
				"\t}\n" +
				"\tapi := New(c)\n" +
				"\tif err := api.Settings().SetMemoryNarrativeEnabled(context.Background(), true); err != nil {\n" +
				"\t\tt.Fatalf(\"SetMemoryNarrativeEnabled: %v\", err)\n" +
				"\t}\n" +
				"}\n",
		},
		{
			// trust-surfaces-that-fire-01PMZ202 WP08 (UNIT-7), G-2 leg c: an
			// AllEvents entry with no firer AND no allowlist row — the
			// planted-violation shape the WP's own spec names ("an
			// AllEvents entry with no firer and no allowlist row"). A new
			// event is added to core/hooks.AllEvents via an
			// `AllEvents = append(AllEvents, ...)` reassignment (legal Go —
			// AllEvents is a package-level var, and this is not a second
			// `var AllEvents = []string{...}` declaration) so the plant can
			// land as a pure end-of-file append, the only shape the shared
			// plant() helper supports for an existing file. The gate's
			// leg-c parser is deliberately not limited to the hand-written
			// literal block for exactly this reason.
			name:       "hook-event-fire-sites/allevents-entry-no-firer-no-allowlist-row",
			gate:       "check-hook-event-fire-sites.sh",
			wantOutput: "zz_gate_probe_event",
			file:       "core/hooks/hooks.go",
			append: "\n\nconst EventZzGateProbe = \"zz_gate_probe_event\"\n\n" +
				"func zzGateProbeAppendsAnEventlessEvent() {\n" +
				"\tAllEvents = append(AllEvents, EventZzGateProbe)\n" +
				"}\n",
		},
		{
			// The absence gate. Unlike every other case in this table,
			// the violation cannot be planted as a file: the defect is a
			// snapshot directory that does NOT exist for a tag that DOES.
			// Adding a file cannot create that; advancing the tag can.
			//
			// UPGRADE_SNAPSHOT_PRESENT_MAX_TAG=v99.0.0 stands in for "a
			// release was just tagged and nobody ran upgrade-snapshot.sh"
			// — the exact situation that shipped on v0.63.2, v0.64.0 and
			// v0.64.1. It is not a suppression knob and cannot make a
			// real violation pass; it only chooses which tag counts as
			// newest, so the gate's real comparison runs against the real
			// committed snapshot directories.
			name: "upgrade-snapshot-present/chain-behind-newest-tag",
			// The gate's specific diagnosis, not its "[upgrade-snapshot-
			// present]" label — the label also prefixes "no stable release
			// tag is reachable" and "no snapshot directories", so matching
			// it would let a gate that cannot see tags at all satisfy this
			// proof.
			wantOutput: "chain is behind the newest release tag",
			gate:       "check-upgrade-snapshot-present.sh",
			env:        map[string]string{"UPGRADE_SNAPSHOT_PRESENT_MAX_TAG": "v99.0.0"},
		},
		{
			// The v0.89.4 shape (PR #382): the snapshot DIRECTORY exists,
			// PROVENANCE.md is in it, and no dump.sql was ever committed —
			// the ritual half-executed one step further along than the
			// absence case above. The gate keyed on the directory NAME, so
			// it reported the chain level at v0.89.4 while TestUpgradePath
			// silently skipped the dump-less directory; the chain actually
			// stopped at v0.89.3 and the newest release's upgrade path was
			// untested with everything green. Caught by the v0.90.0
			// release review (2026-10-06).
			//
			// UPGRADE_SNAPSHOT_PRESENT_MAX_TAG=v99.0.0 makes the planted
			// directory stand for the newest shipped tag, reproducing the
			// live defect exactly — though the completeness check
			// deliberately fails a dump-less directory at ANY position in
			// the chain, so the env override is framing, not a
			// precondition.
			name: "upgrade-snapshot-present/dump-missing",
			// The completeness check's specific diagnosis, which names the
			// offending directory — not the gate label, and not the
			// sibling case's "chain is behind" message, which this plant
			// must NOT be satisfied by (a gate that only excluded dump-
			// less directories from the newest-snapshot computation would
			// emit that one without ever naming the broken directory).
			wantOutput: "v99.0.0/ has no dump.sql",
			gate:       "check-upgrade-snapshot-present.sh",
			env:        map[string]string{"UPGRADE_SNAPSHOT_PRESENT_MAX_TAG": "v99.0.0"},
			file:       "core/storage/sqlite/testdata/upgrade/v99.0.0/PROVENANCE.md",
			content: "# zzGateProbe — planted provenance-only snapshot directory\n\n" +
				"Planted by gates_can_fail_test.go (upgrade-snapshot-present/dump-missing).\n" +
				"If this file survives a test run, delete this directory.\n",
		},
		{
			// structured-output-is-reachable-01PMZE14 WP03 (spec §7 G-1):
			// the class is a codegen'd manifest attr, declared and
			// authored, with no reader — ModelAttrs.JsonSchema (spec
			// §1.2) and ModelAttrs.StreamToChat (docs/unwired-
			// ledger.md:1674) are two real instances of it, both found
			// by hand because no gate saw node attrs at all before this
			// WP. Rather than editing the real ModelAttrs registration
			// (which check-knob-coverage.sh's own case-table convention
			// avoids — see the tests-are-hermetic case above), this
			// plants a new probe struct with one field registered and
			// one left untouched: the exact shape "someone adds a field
			// and forgets the registration" produces. AC-013/AC-014's
			// falsification (removing the real JsonSchema registration
			// and confirming TestKnobCoverage_ModelAttrs goes red) was
			// performed by hand against the real struct during WP02/
			// WP03 development; this case is the CI-enforced,
			// repeatable proof that the general mechanism — the one any
			// future mission's ModelAttrs-shaped struct rides — can
			// fail.
			name:       "knob-coverage/unregistered-field",
			wantOutput: "Unregistered",
			gate:       "check-knob-coverage.sh",
			file:       "core/agentgraph/zz_gate_probe_knob_coverage_test.go",
			content: "package agentgraph\n\n" +
				"import (\n" +
				"\t\"testing\"\n\n" +
				"\t\"github.com/kameas-ai/kenaz-harness/core/wiring/knobcoverage\"\n" +
				")\n\n" +
				"// zzGateProbeAttrs mirrors ModelAttrs' shape for gate-probe purposes:\n" +
				"// a struct with one field registered and one left untouched, the exact\n" +
				"// class ModelAttrs.JsonSchema was before WP02/WP03.\n" +
				"type zzGateProbeAttrs struct {\n" +
				"\tRegistered   string\n" +
				"\tUnregistered string\n" +
				"}\n\n" +
				"func init() {\n" +
				"\tknobcoverage.Register[zzGateProbeAttrs](\"Registered\", \"gate-probe: deliberately leaves Unregistered untouched\")\n" +
				"}\n\n" +
				"func TestKnobCoverage_ZZGateProbe(t *testing.T) {\n" +
				"\tif got := knobcoverage.Uncovered[zzGateProbeAttrs](); len(got) != 0 {\n" +
				"\t\tt.Fatalf(\"gate-probe: uncovered fields %v (expected — this is the planted violation)\", got)\n" +
				"\t}\n" +
				"}\n",
		},
		{
			// entry-points-and-crash-reporting-01PMZD13 UNIT-2. A built,
			// signed, zipped .exe with no installer payload line
			// reproduces the kenaz-updater.exe defect: shipped in the zip,
			// silently absent from the NSIS installer.
			name:       "installer-payload/unlisted-build-target",
			wantOutput: "zzgateprobe.exe",
			gate:       "check-installer-payload.sh",
			file:       ".github/workflows/release.yml",
			append:     "\n      # zzGateProbe: -o \"build/bin/zzgateprobe.exe\"\n",
		},
		{
			// release-infra hardening (2026-10-07). lib/semver.sh decides
			// whether publish-s3 may move an env's stable manifest.json
			// pointer; a wrong ordering silently points every
			// auto-updater at an older release. The plant redefines
			// semver_cmp as a plain string compare — the realistic
			// mistake, which orders v0.9.0 above v0.10.0 — by appending a
			// second definition that shadows the real one when sourced.
			name:       "semver-lib/lexical-compare",
			wantOutput: "semver_cmp v0.10.0 v0.9.0",
			gate:       "check-semver-lib.sh",
			file:       "scripts/ci/lib/semver.sh",
			append: "\n# zzGateProbe: lexical compare shadows the real semver_cmp\n" +
				"semver_cmp() { if [[ \"$1\" == \"$2\" ]]; then echo 0; elif [[ \"$1\" < \"$2\" ]]; then echo -1; else echo 1; fi; }\n",
		},
		{
			// entry-points-and-crash-reporting-01PMZD13 UNIT-1. Deviates
			// from the mission's spec §5 gate table, which prescribes a
			// PLAIN `package main` file with no build tag as the planted
			// violation. That content is NOT a sound violation: `./cmd/...`
			// (added to pr.yml by this same unit) prefix-covers any bare
			// `cmd/<name>`, so a tagless probe is genuinely, correctly
			// covered and the gate must NOT fail on it — confirmed by
			// running exactly that probe first, which left the gate green.
			// The real defect class this gate exists to catch (spec §1.1)
			// is a build-TAG-gated entry point — cmd/harness-served's own
			// `serve` tag — that no pr.yml step passes -tags for, which a
			// same-build-tag probe reproduces soundly: `zzgateprobe` is
			// gated behind a tag no pr.yml step ever requests, so it is
			// genuinely uncovered under real Go build-constraint semantics.
			name:       "entrypoint-coverage/tagged-package-with-no-covering-step",
			wantOutput: "cmd/zzgateprobe",
			gate:       "check-entrypoint-coverage.sh",
			file:       "cmd/zzgateprobe/main.go",
			content:    "//go:build zzgateprobe\n\npackage main\n\nfunc main() {}\n",
		},
		{
			// entry-points-and-crash-reporting-01PMZD13 UNIT-4.
			// check-seam-implementers.sh's FIRST EVER planted-violation
			// proof (spec §5). ZzGateProbeUnsatisfiableSeam's method takes
			// a brand-new unexported param type defined nowhere else in
			// the tree, so no real type — production or test — can
			// possibly implement it. The gate must name the interface,
			// not just exit non-zero.
			name:       "seam-implementers/unsatisfiable-interface",
			wantOutput: "ZzGateProbeUnsatisfiableSeam",
			gate:       "check-seam-implementers.sh",
			file:       "core/agentgraph/seams.go",
			append: "\n" +
				"// zzGateProbeUniqueParam and ZzGateProbeUnsatisfiableSeam are planted by\n" +
				"// gates_can_fail_test.go's check-seam-implementers.sh proof and removed\n" +
				"// after the test runs.\n" +
				"type zzGateProbeUniqueParam struct{}\n\n" +
				"type ZzGateProbeUnsatisfiableSeam interface {\n" +
				"\tZzGateProbeMethod(zzGateProbeUniqueParam) error\n" +
				"}\n",
		},
		{
			// automation-actually-runs-01PMZ404 UNIT-17, G-1a. The case
			// above proves checkseams's IMPLEMENTER CHECK can fail; this
			// one proves the newer DERIVATION path can too — G-1a's
			// whole point is that the input set is derived from every
			// exported *Config/*Options/*Deps struct field under core/,
			// not a hand-curated list like seams.go. Planted in a
			// throwaway package the seams.go allowlist (and every other
			// gate) has never heard of, per spec §8's own requirement
			// ("plant a field on a struct the allowlist has never heard
			// of and it must still fire") — a plant inside seams.go
			// itself would only re-prove the case above, not the
			// derivation logic.
			name:       "seam-implementers/derived-config-field-unsatisfiable",
			wantOutput: "ZzGateProbeDerivedSeam",
			gate:       "check-seam-implementers.sh",
			file:       "core/rpc/zz_gate_probe_derived_seam.go",
			content: "package rpc\n\n" +
				"// zzGateProbeDerivedParam and ZzGateProbeDerivedSeam are planted by\n" +
				"// gates_can_fail_test.go's G-1a proof and removed after the test runs.\n" +
				"// No real type anywhere in core/ can satisfy ZzGateProbeDerivedSeam — its\n" +
				"// method takes a brand-new unexported param type defined nowhere else.\n" +
				"type zzGateProbeDerivedParam struct{}\n\n" +
				"type ZzGateProbeDerivedSeam interface {\n" +
				"\tZzGateProbeDerivedMethod(zzGateProbeDerivedParam) error\n" +
				"}\n\n" +
				"// ZzGateProbeDerivedDeps is the *Deps-suffixed struct G-1a's derivation\n" +
				"// pass scans for. The field name and struct suffix are what makes this\n" +
				"// interface part of the DERIVED input set rather than requiring an edit\n" +
				"// to seams.go or any allowlist.\n" +
				"type ZzGateProbeDerivedDeps struct {\n" +
				"\tSeam ZzGateProbeDerivedSeam\n" +
				"}\n",
		},
		{
			// v0.86.0 unwired sweep (2026-10-04): the derivation now also
			// scans exported *Env structs. agentgraph.Env.PendingContext
			// (PendingContextAppender) had zero non-test implementers for
			// its whole life while this gate stayed green, because "Env"
			// is not a Config/Options/Deps suffix. The plant is an
			// unsatisfiable interface reachable ONLY through an *Env
			// struct's field — no seams.go entry, no *Deps struct — so
			// it fires only if the *Env widening is live.
			name:       "seam-implementers/derived-env-field-unsatisfiable",
			wantOutput: "ZzGateProbeEnvSeam",
			gate:       "check-seam-implementers.sh",
			file:       "core/rpc/zz_gate_probe_env_seam.go",
			content: "package rpc\n\n" +
				"// Planted by gates_can_fail_test.go's *Env-widening proof and removed\n" +
				"// after the test runs. No type anywhere can satisfy ZzGateProbeEnvSeam.\n" +
				"type zzGateProbeEnvParam struct{}\n\n" +
				"type ZzGateProbeEnvSeam interface {\n" +
				"\tZzGateProbeEnvMethod(zzGateProbeEnvParam) error\n" +
				"}\n\n" +
				"// ZzGateProbeRunEnv mirrors agentgraph.Env's shape: an *Env struct\n" +
				"// carrying an optional collaborator interface field.\n" +
				"type ZzGateProbeRunEnv struct {\n" +
				"\tSeam ZzGateProbeEnvSeam\n" +
				"}\n",
		},
		{
			// automation-actually-runs-01PMZ404 UNIT-17, G-2. Plants a
			// seventh InputKind constant with no matching v-if/v-else-if
			// arm in WorkflowsView.vue — the exact shape that shipped
			// for five of six kinds before U14 (a new/changed enum value
			// silently falls through to the bare v-else plain-text box,
			// discarding whatever constraint the author declared). The
			// gate's one-exception budget is already spent on "string"
			// (verified against the live file at run time, not
			// hardcoded), so a seventh value with no arm must fire even
			// though a bare v-else already exists in WorkflowsView.vue —
			// proving this is a genuine SET check that a stray catch-all
			// v-else cannot trivially satisfy.
			name:       "input-kind-coverage/seventh-kind-no-arm",
			wantOutput: "zzgateprobe",
			gate:       "check-input-kind-coverage.sh",
			file:       "core/workflows/types.go",
			append:     "\n// InputKindZzGateProbe is planted by gates_can_fail_test.go's G-2 proof and removed after the test runs.\nconst InputKindZzGateProbe InputKind = \"zzgateprobe\"\n",
		},
		{
			// entry-points-and-crash-reporting-01PMZD13 UNIT-5.
			// check-csp.sh's FIRST EVER planted-violation proof (spec §5).
			// This gate reads a BUILT artifact (frontend/dist/index.html),
			// which the test harness does not produce, so the case plants
			// a throwaway fixture HTML file with a weakened CSP and points
			// the gate at it via CSP_CHECK_DIST_HTML / CSP_CHECK_MODE —
			// env overrides added in this same unit, mirroring the
			// UPGRADE_SNAPSHOTS_BASE_REF precedent, so the SAME comparison
			// the gate runs against a real build runs here too.
			name:       "csp/unsafe-eval-in-script-src",
			wantOutput: "script-src contains unsafe-eval",
			gate:       "check-csp.sh",
			file:       "scripts/ci/testdata/zz_gate_probe_csp/index.html",
			content: "<!doctype html>\n<html><head>\n" +
				"<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; " +
				"connect-src 'none'; script-src 'self' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; " +
				"img-src 'self' data:; font-src 'self'; base-uri 'none'; form-action 'none'; " +
				"frame-ancestors 'none'; object-src 'none'\">\n</head><body></body></html>\n",
			env: map[string]string{
				"CSP_CHECK_DIST_HTML": "scripts/ci/testdata/zz_gate_probe_csp/index.html",
				"CSP_CHECK_MODE":      "desktop",
			},
		},
		{
			// model-authored-graphs-01PMGA01 UNIT-8. UNIT-2 stopped the
			// manager persisting graphs the validator rejects and UNIT-4
			// made graph writes ask Cedar — both inside Manager.saveGraph.
			// Neither survives a SECOND writer: an os.WriteFile against the
			// library bypasses the validator AND the consent gate, and every
			// existing test still passes because they all drive saveGraph.
			// That is what this gate exists for, and this plants exactly it.
			name: "graph-write-paths/second-writer-bypasses-validation",
			// The probe's own file, not the gate's "[graph-write-paths]"
			// label — the label also prefixes "no production .go files" and
			// "saveGraph not found", so matching it would let a gate that
			// is simply pointed at the wrong package satisfy this proof.
			wantOutput: "zz_gate_probe.go",
			gate:       "check-graph-write-paths.sh",
			file:       "core/rpc/views/agentgraph/zz_gate_probe.go",
			content: "package agentgraph\n\n" +
				"import \"os\"\n\n" +
				"func zzGateProbeSecondWriter(path string, b []byte) error {\n" +
				"\treturn os." + "WriteFile(path, b, 0o644)\n" +
				"}\n",
		},
		{
			// audit-that-tells-the-truth-01PMZA10 WP12 (G-3, new class). An
			// external-content FTS5 table with an AFTER INSERT sync trigger
			// and no AFTER DELETE trigger (and no direct 'delete'-command
			// sync) is the exact defect events_fts shipped with at 0001 and
			// migration 0007 corrected — and the same class sessions/0335
			// exists to fix for messages_fts. Plants a fresh table+trigger
			// pair reproducing only the AFTER INSERT half.
			name: "fts-sync/external-content-table-no-delete-sync",
			// The probe table's own name, not the gate's "[fts-sync]" label
			// — the label also prefixes "checkftssync failed to build",
			// which would let a compile-broken checker satisfy this proof.
			wantOutput: "zz_probe_fts",
			gate:       "check-fts-sync.sh",
			file:       "core/rpc/views/zzgateprobe/migration_probe.sql",
			content: "CREATE VIRTUAL TABLE IF NOT EXISTS zz_probe_fts USING fts5(\n" +
				"    payload,\n" +
				"    content='zz_probe_table',\n" +
				"    content_rowid='rowid'\n" +
				");\n\n" +
				"CREATE TRIGGER IF NOT EXISTS zz_probe_ai AFTER INSERT ON zz_probe_table BEGIN\n" +
				"    INSERT INTO zz_probe_fts(rowid, payload) VALUES (new.rowid, new.payload);\n" +
				"END;\n",
		},
		{
			// THE CLASS CI COULD NOT SEE. An independent review of PR #300
			// broke v1 of this gate against the real production file: move
			// the write OUT of saveGraph into an unvalidated sibling method
			// and v1 reported OK — the package still held exactly one
			// mutator, and its bare line-number comparison still "passed".
			// The gate reported clean for precisely the bypass its own
			// docstring warns about.
			//
			// The case above only ever planted an ADDITIVE second writer in
			// a NEW file, so this table could not see the hole either. This
			// plants a sibling method in manager.go ITSELF — same file,
			// outside saveGraph's line range — which is the shape a real
			// refactor produces.
			name:       "graph-write-paths/write-moved-out-of-savegraph",
			wantOutput: "outside Manager.saveGraph",
			gate:       "check-graph-write-paths.sh",
			file:       "core/rpc/views/agentgraph/manager.go",
			append: "\n\nfunc (m *Manager) zzGateProbeBypassPersist(path string, b []byte) error {\n" +
				"\treturn os." + "WriteFile(path, b, 0o644)\n" +
				"}\n",
		},
		{
			// served-mode-is-a-real-mode-01PMZ707 WP02 (I15, forward
			// direction), CLAUDE.md's gate-extension rule + spec §5.2
			// deliverable 4. A new exported Bindings method with no serve
			// dispatch case and no allowlist entry — the exact shape 419
			// real desktop bindings were in before this WP, invisible to
			// every PR because the pre-promotion script exited 0
			// unconditionally. GATE is the new default (no env override
			// needed) — this case is also the proof the default itself
			// gates, not just --gate/SERVE_DRIFT_GATE=1 opted in by hand.
			name:       "serve-dispatch-drift/forward-unallowlisted-binding",
			wantOutput: "Zz_Injected",
			gate:       "check-serve-dispatch-drift.sh",
			file:       "core/rpc/bindings.go",
			append:     "\nfunc (bnd *Bindings) Zz_Injected() {}\n",
		},
		// serve-gap-classification/untriaged-entry-missing-date-and-owner
		// used to live here as a table case using the shared plant()
		// helper's EOF-append semantics. That only proved the gate could
		// fail while the allowlist's LAST section happened to be
		// untriaged -- see #67 and
		// TestServeGapClassificationGate_PlantedUntriagedEntryFiresRegardlessOfSectionOrder
		// below, which anchors the plant to the
		// `# CLASS: untriaged --` header by CONTENT rather than by file
		// position, so it fires regardless of section order.
		{
			// chat-turn-integrity-01PMZ606 WP14 (G-1, spec.md §6): "no
			// writer to session_messages outside the sanctioned set." This
			// mission's own P0 (UNIT-1/CHAT-01) was exactly this class — a
			// durability mechanism (runPeriodicFlush's partial-message
			// flush) writing an unplanned row into the transcript, and no
			// existing gate had any vocabulary for "a new call site of
			// AppendMessage/AppendContinuation/ApplyCompaction appeared".
			// Plants a second, unallowlisted call site of AppendMessage in
			// core/session/manager.go — the exact shape a future background
			// job or "just call the writer directly" shortcut would take —
			// in the SAME package the sanctioned call already lives in, so
			// this does not also trip I7's orphan-package rule (same
			// convention as the single-move-writer cases above).
			name: "session-message-writers/second-append-message-call-site",
			wantOutput: "core/session/manager.go calls .AppendMessage( 2 time(s); " +
				"allowlist permits 1",
			gate: "check-session-message-writers.sh",
			file: "core/session/manager.go",
			append: "\nfunc zzGateProbeSecondAppendMessageCaller(m *Manager, ctx context.Context, sessionID string, msg Message) {\n" +
				"\t_, _ = m.AppendMessage(ctx, sessionID, msg)\n" +
				"}\n",
		},
		{
			// F2 fix (2026-09-09): the case above plants the EASY shape — a
			// direct, own-line call to a leaf writer (AppendMessage) in a
			// file that already calls it. It never probed the shape that
			// actually escaped review: a NEW caller reaching
			// session_messages through an INTERFACE SEAM whose production
			// implementation is an already-allowlisted leaf call elsewhere.
			// That is exactly what the mission's own P0 was — runPeriodicFlush
			// called PartialPersister.PersistPartial, not AppendMessage
			// directly, and the closure in core/rpc/api.go that implements
			// PersistPartial by calling AppendMessage did not change, so
			// the pre-widening gate (SYMBOLS = AppendMessage /
			// AppendContinuation / ApplyCompaction only) exited 0 against
			// the verbatim pre-fix file. This plants a second PersistPartial
			// caller in partial_flush.go itself — the real file, the real
			// seam, the real shape — to prove the widened SYMBOLS list
			// (which now includes PersistPartial) actually sees it.
			name: "session-message-writers/indirect-persist-partial-via-seam",
			wantOutput: "core/rpc/views/agentgraph/chat/partial_flush.go calls .PersistPartial( 1 time(s); " +
				"allowlist permits 0",
			gate: "check-session-message-writers.sh",
			file: "core/rpc/views/agentgraph/chat/partial_flush.go",
			append: "\nfunc zzGateProbeIndirectPartialPersistCaller(p PartialPersister, ctx context.Context, sessionID, text string) {\n" +
				"\t_, _ = p.PersistPartial(ctx, sessionID, text, \"transient\", true)\n" +
				"}\n",
		},
		{
			// 2026-10-05 (model fork tool, review H1): ReplayTranscript
			// joined SYMBOLS when the fork replay was consolidated into
			// session.Manager. Same F2 shape as the case above: a second
			// caller replaying rows through the seam changes no leaf
			// AppendMessage line, so only the seam symbol can see it.
			// Planted in the seam's one sanctioned caller file.
			name: "session-message-writers/second-replay-transcript-caller",
			wantOutput: "core/conversation/manager.go calls .ReplayTranscript( 2 time(s); " +
				"allowlist permits 1",
			gate: "check-session-message-writers.sh",
			file: "core/conversation/manager.go",
			append: "\nfunc zzGateProbeSecondReplayCaller(m *Manager, ctx context.Context, sessionID string, msgs []session.Message) {\n" +
				"\t_, _ = m.sessions.ReplayTranscript(ctx, sessionID, msgs)\n" +
				"}\n",
		},
		// ---- 2026-09-11: closing finding #48 (10 of 51 gates had no
		// planted-violation proof at all — nothing demonstrated they could
		// fail). The seven cases below are the grep/test-shaped gates from
		// that list; the two structural ones (check-codegen,
		// check-manifest-version-bump) are standalone functions further
		// down in this file (they share one plant on
		// core/agentgraph/nodes/manifests/sleep.yaml, since both react to
		// the same "fingerprint changed without a commensurate commit"
		// class), and check-release-integrity.sh — which needs REPO set
		// and hits api.github.com on a real run — has its own standalone
		// function further down (TestReleaseIntegrityGate_PlantedMissingReleaseFires)
		// that fakes `gh` on PATH instead of touching the network.
		//
		// While investigating the no-fleet-imports case below, this sweep
		// also found and documented (did NOT silently fix) a real,
		// currently-live vacuity in check-no-fleet-imports.sh's allowlist
		// matching — see docs/unwired-ledger.md's 2026-09-11 entry.
		{
			// check-fleet-log-export-fence.sh part 3: no un-annotated
			// OTLP *log* exporter constructor call anywhere under
			// core/fleet/ — re-opening the lane that once shipped plain
			// slog bodies to Fleet's /v1/logs requires an explicit
			// `fleet-log-fence-allow: <reason>` comment on the same or
			// the two preceding lines (core/fleet/otlp_log_fence_test.go
			// itself carries exactly one, annotated, for this reason).
			// Plants a second, deliberately UN-annotated
			// otlploghttp.New(...) call — a real, compiling call against
			// the same package the annotated one already imports, so
			// this is the actual shape a careless re-introduction would
			// take, not a synthetic string match.
			name:       "fleet-log-export-fence/unannotated-otlp-log-exporter",
			wantOutput: "zz_gate_probe_otlp_test.go",
			gate:       "check-fleet-log-export-fence.sh",
			file:       "core/fleet/zz_gate_probe_otlp_test.go",
			content: "package fleet\n\n" +
				"import (\n" +
				"\t\"context\"\n" +
				"\t\"testing\"\n\n" +
				"\t\"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp\"\n" +
				")\n\n" +
				"// TestZZGateProbeReopensLogLane exists only to prove\n" +
				"// check-fleet-log-export-fence.sh can fail — see\n" +
				"// gates_can_fail_test.go's fleet-log-export-fence case.\n" +
				"// Deliberately UN-annotated: no fleet-log-fence-allow comment\n" +
				"// on this line or the two immediately above it.\n" +
				"func TestZZGateProbeReopensLogLane(t *testing.T) {\n" +
				"\tctx := context.Background()\n" +
				"\t_, _ = otlploghttp.New(ctx)\n" +
				"}\n",
		},
		{
			// check-no-fleet-imports.sh (OSS-first boundary): only
			// core/rpc, core/rpc/views/settings, core/rpc/views/fleet,
			// core/rpc/middleware and core/mcp/builtin/sites may import
			// core/fleet. This is the exact class that fired FOR REAL on
			// release/v0.78.1 (core/serve importing core/fleet) — this
			// plant reproduces that shape in an isolated new package
			// OUTSIDE core/rpc entirely so it cannot collide with the real
			// violation's own fix landing in the same release.
			//
			// NOT planted under core/rpc/views/ — while investigating this
			// case (2026-09-11) that shape exposed a REAL vacuity: the
			// bare "${MODULE}/core/rpc" allowlist entry matches via the
			// same "${a}/"* prefix wildcard as every other entry, so it
			// silently exempts EVERY package under core/rpc/ (not just
			// core/rpc itself), including core/rpc/views/sessions,
			// core/rpc/views/agentgraph, etc. Confirmed live and NOT
			// hypothetical: core/rpc/views/{catalog,cedar,compliance,
			// contexts,sites,slashcmd,sync} all import core/fleet in
			// impl.go today and are none of them in the ALLOWLIST array —
			// they pass ONLY because of this prefix hole. A locally-tested
			// fix (exact-match the bare core/rpc entry, keep prefix
			// matching for the other four) is technically correct but
			// turns FAIL for those 7 real, currently-shipping packages,
			// which is a product/architecture call (are they meant to be
			// fleet-facing, or is this OSS-first drift that predates
			// anyone noticing?) this sweep is not positioned to resolve
			// unilaterally — see docs/unwired-ledger.md's dated entry.
			// Escalated rather than silently fixed or silently left,
			// per CLAUDE.md's disposition rules. The gate as shipped
			// still correctly catches the field-proven class (an
			// unrelated package importing fleet), which is what this
			// proof demonstrates.
			name:       "no-fleet-imports/unauthorized-package-imports-fleet",
			wantOutput: "core/sessions/zzgateprobefleetimport",
			gate:       "check-no-fleet-imports.sh",
			file:       "core/sessions/zzgateprobefleetimport/probe.go",
			content: "package zzgateprobefleetimport\n\n" +
				"import _ \"github.com/kameas-ai/kenaz-harness/core/fleet\"\n",
		},
		{
			// check-keyring-seam.sh (keyring-seam-01): only core/keyring/
			// may import github.com/zalando/go-keyring directly. This is
			// the exact shape all seven prior per-package MockInit patches
			// grew from — a new file reaching around the seam and importing
			// the vendor SDK itself, most recently core/rpc/views/catalog
			// and core/rpc/views/contexts (PR #348). Planted in an isolated
			// new package outside core/keyring/ entirely so it cannot
			// collide with real production files.
			name:       "keyring-seam/unauthorized-package-imports-go-keyring",
			wantOutput: "core/sessions/zzgateprobekeyring",
			gate:       "check-keyring-seam.sh",
			file:       "core/sessions/zzgateprobekeyring/probe.go",
			content: "package zzgateprobekeyring\n\n" +
				"import _ \"github.com/zalando/go-keyring\"\n",
		},
		{
			// check-no-cred-bytes-in-rpc.sh check 1: the literal `cred
			// []byte` outside core/credstore/, core/secrets/, core/llm/
			// and *_test.go files. Planted in a brand-new file under
			// core/rpc/ (not one of the allowlisted directories).
			name:       "no-cred-bytes-in-rpc/cred-bytes-outside-allowlist",
			wantOutput: "zz_gate_probe_credbytes.go",
			gate:       "check-no-cred-bytes-in-rpc.sh",
			file:       "core/rpc/zz_gate_probe_credbytes.go",
			content: "package rpc\n\n" +
				"func zzGateProbeCredBytes(cred []byte) {\n\t_ = cred\n}\n",
		},
		{
			// check-no-cred-bytes-in-rpc.sh check 2: a current-format
			// (hyphenated) provider key literal in production source. The
			// pre-2026-10-14 regex missed sk-or-v1- / sk-proj- /
			// sk-ant-api03- keys entirely. The literal is assembled here
			// so this file holds none.
			name:       "no-cred-bytes-in-rpc/hyphenated-provider-key-literal",
			wantOutput: "zz_gate_probe_apikey.go",
			gate:       "check-no-cred-bytes-in-rpc.sh",
			file:       "core/rpc/zz_gate_probe_apikey.go",
			content: "package rpc\n\n" +
				"const zzGateProbeAPIKey = \"" + "sk" + "-or-v1-" + strings.Repeat("zZ09-_", 8) + "\"\n",
		},
		{
			// check-no-forbidden-compaction-symbols.sh (I4): exactly one
			// compaction entry point. SuppressAutomaticCompaction and
			// runPreSendCompaction are grep-forbidden outside
			// scripts/ci/allowlists/i4-forbidden-compaction-symbols.txt's
			// two allowed (already-tracked) production call sites. This
			// plants a THIRD, unallowlisted textual occurrence of the
			// forbidden symbol in a brand-new production file.
			name:       "no-forbidden-compaction-symbols/symbol-outside-allowlist",
			wantOutput: "zz_gate_probe_compaction.go",
			gate:       "check-no-forbidden-compaction-symbols.sh",
			file:       "core/rpc/zz_gate_probe_compaction.go",
			content: "package rpc\n\n" +
				"// zzGateProbeMentionsForbiddenSymbol exists only to prove\n" +
				"// check-no-forbidden-compaction-symbols.sh can fail — see\n" +
				"// gates_can_fail_test.go's no-forbidden-compaction-symbols case.\n" +
				"const zzGateProbeMentionsForbiddenSymbol = \"SuppressAutomaticCompaction\"\n",
		},
		{
			// check-output-ports.sh (I-existing): every agentgraph node
			// Outputs["k"] write must be read by Go, a shipped/tested YAML
			// graph, the frontend, or carry a //wiring:deferred directive.
			// Plants a write-only port with a name unique enough (the
			// zz_gate_probe_dead_port key) that it cannot accidentally be
			// "read" by an unrelated quoted-string match anywhere else in
			// the tree.
			name:       "output-ports/write-only-no-reader-anywhere",
			wantOutput: "zz_gate_probe_dead_port",
			gate:       "check-output-ports.sh",
			file:       "core/agentgraph/zz_gate_probe_output.go",
			content: "package agentgraph\n\n" +
				"// zzGateProbeDeadOutputWrite writes a port nothing ever reads —\n" +
				"// the write-only defect check-output-ports.sh exists to catch.\n" +
				"func zzGateProbeDeadOutputWrite(res *Result) {\n" +
				"\tres.Outputs[\"zz_gate_probe_dead_port\"] = nil\n" +
				"}\n",
		},
		{
			// check-oss-first.sh: with HARNESS_FLEET_DISABLED=1, every
			// non-fleet core package it names (including ./core/mcp/...,
			// which core/mcp/builtin/sites lives under) must pass `go
			// test`. The gate's whole reason to exist is catching a defect
			// reachable ONLY in that mode — an ordinary `go test
			// ./core/mcp/...` run (no env var) would never see it. This
			// plants exactly that shape: a test that fails if and only if
			// HARNESS_FLEET_DISABLED=1 is set, which check-oss-first.sh is
			// the only CI step that ever sets.
			name:       "oss-first/fails-only-under-fleet-disabled",
			wantOutput: "TestZZGateProbeOSSFirstRegression",
			gate:       "check-oss-first.sh",
			file:       "core/mcp/builtin/sites/zz_gate_probe_test.go",
			content: "package sites\n\n" +
				"import (\n" +
				"\t\"os\"\n" +
				"\t\"testing\"\n" +
				")\n\n" +
				"// TestZZGateProbeOSSFirstRegression exists only to prove\n" +
				"// check-oss-first.sh can fail — see gates_can_fail_test.go's\n" +
				"// oss-first case. It reproduces the exact class the gate exists\n" +
				"// for: a defect reachable ONLY when HARNESS_FLEET_DISABLED=1,\n" +
				"// which no ordinary 'go test' run (without the env var) would\n" +
				"// ever catch.\n" +
				"func TestZZGateProbeOSSFirstRegression(t *testing.T) {\n" +
				"\tif os.Getenv(\"HARNESS_FLEET_DISABLED\") == \"1\" {\n" +
				"\t\tt.Fatal(\"zz_gate_probe: planted OSS-first-only regression — check-oss-first.sh should have caught this\")\n" +
				"\t}\n" +
				"}\n",
		},
		{
			// check-node-dispatch.sh's manifest-side half
			// (TestBundledCatalog_DispatchDeclarations): every shipped,
			// callable manifest's dispatch: value must be "graph" or
			// "builtin_tool" (paired correctly with tool_name). Plants a
			// standalone manifest (no extends: chain, so no archetype
			// inheritance is needed to make it loadable) with a nonsense
			// dispatch value — the "unknown dispatch value" shape
			// dispatch_test.go's own synthetic-catalog table already
			// covers for a throwaway fixture dir; this proves the SAME
			// validator rejects it when it is a real bundled manifest,
			// which is what check-node-dispatch.sh actually runs against.
			name:       "node-dispatch/unknown-dispatch-value-on-bundled-manifest",
			wantOutput: "zz_gate_probe_dispatch",
			gate:       "check-node-dispatch.sh",
			file:       "core/agentgraph/nodes/manifests/zz_gate_probe_dispatch.yaml",
			content: "schema_version: \"1\"\n" +
				"manifest_version: \"1.0.0\"\n" +
				"id: zz_gate_probe_dispatch\n" +
				"display_name: ZZ Gate Probe Dispatch\n" +
				"description: \"Planted by gates_can_fail_test.go's node-dispatch case; dispatch value is deliberately invalid.\"\n" +
				"dispatch: sometimes\n" +
				"budget: none\n",
		},
		{
			// Finding #72 (2026-09-11): check-no-fleet-imports.sh's
			// ALLOWLIST held a single entry for the core/rpc chassis
			// ("${MODULE}/core/rpc") but the matcher applied a
			// prefix-wildcard to every entry ("$pkg" == "$a" ||
			// "$pkg" == "${a}/"*), so that one entry silently exempted
			// every package UNDER core/rpc/ too. Eleven packages relied
			// on the hole. The ad hoc verification cited in the script's
			// own comments planted its probe in core/sessions -- outside
			// core/rpc/ entirely -- so it could never have caught this.
			// This plants a NEW, unallowlisted package directly under
			// core/rpc/views/ that imports core/fleet, proving the split
			// EXACT_ALLOWLIST (core/rpc, exact-match only) /
			// PREFIX_ALLOWLIST (named subpackages) matcher actually
			// inspects core/rpc's subpackages instead of waving the whole
			// subtree through.
			name:       "no-fleet-imports/unallowlisted-subpackage-of-core-rpc",
			wantOutput: "core/rpc/views/zzgatefleetprobe",
			gate:       "check-no-fleet-imports.sh",
			file:       "core/rpc/views/zzgatefleetprobe/impl.go",
			content:    "package zzgatefleetprobe\n\nimport _ \"github.com/kameas-ai/kenaz-harness/core/fleet\"\n",
		},
		{
			// Finding #96 (CI-gate-hardening, 2026-09-14) meta-gate's own
			// planted-violation proof: reproduces instance 1's exact
			// shape (check-transport-parity.sh:92, before its fix) —
			// `\t` spelled as the two literal characters inside a
			// single-quoted grep -oE pattern, not a real tab via ANSI-C
			// quoting. Planted as a NEW check-*.sh file under
			// scripts/ci/ (the meta-gate's own scan root) rather than
			// editing a real gate, so this proof never touches tracked
			// gate logic. Not added to cwdSensitiveGates above (a fixed,
			// curated list, not a live glob), so this planted file
			// cannot be picked up by that unrelated test.
			name:       "bsd-gnu-escape-divergence/tab-escape-in-grep-pattern",
			wantOutput: "check-zz-gate-probe-escape.sh",
			gate:       "check-bsd-gnu-escape-divergence.sh",
			file:       "scripts/ci/check-zz-gate-probe-escape.sh",
			content: "#!/usr/bin/env bash\n" +
				"# planted probe for TestGates_PlantedViolationFires.\n" +
				"grep -oE '^\\tcase \"[a-z]+\":' somefile.go\n",
		},
		// install-framework-01DOGF0B WP03: check-install-provider-coverage.sh.
		// The badge-only catalog install's gate question (WP02 ledger entry)
		// becomes symbol-gateable once the provider contract exists; these
		// three plants prove each direction of the pairing can fail.
		{
			// A new install kind nobody registered or allowlisted — the
			// surface could advertise it with no install path.
			name:       "install-provider-coverage/unregistered-kind",
			gate:       "check-install-provider-coverage.sh",
			file:       "core/install/provider.go",
			append:     "\nconst KindZzGateProbe Kind = \"zz_gate_probe\"\n",
			wantOutput: "install.KindZzGateProbe (\"zz_gate_probe\") has no registered provider",
		},
		{
			// A provider registered with no consumer test — FR-1's "each
			// provider has an integration test asserting the consumer sees
			// the capability" would be a claim nothing checks.
			name:       "install-provider-coverage/registered-without-consumer-test",
			gate:       "check-install-provider-coverage.sh",
			file:       "core/rpc/zz_gate_probe_install.go",
			content:    "package rpc\n\nfunc zzGateProbeInstall(fw interface{ Register(any, any) error }) {\n\t_ = fw.Register(install.KindAgentPack, nil)\n}\n",
			wantOutput: "has no consumer test",
		},
		{
			// A fleet catalog kind with no install kind — the Capabilities
			// surface's catalog browse could list it and nothing could
			// install it.
			name:       "install-provider-coverage/catalog-kind-without-install-kind",
			gate:       "check-install-provider-coverage.sh",
			file:       "core/fleet/catalog.go",
			append:     "\nconst CatalogKindZzGateProbe CatalogItemKind = \"zz_gate_probe\"\n",
			wantOutput: "CatalogItemKind \"zz_gate_probe\" has no install.Kind",
		},
		{
			// R2 (2026-12-05): a new spawn site that leaves exec.Cmd.Env
			// unset inherits the served harness's environment, session
			// secrets included. The call is assembled so this file does
			// not need the import itself.
			name:       "child-env/unfiltered-exec-command",
			gate:       "check-child-env.sh",
			file:       "core/tools/bash/zz_gate_probe_childenv.go",
			content:    "package bash\n\nimport \"os/exec\"\n\nfunc zzGateProbeChildEnv() error {\n\tcmd := exec.Command(\"true\")\n\treturn cmd.Run()\n}\n",
			wantOutput: "cmd.Env is not set from core/childenv",
		},
		{
			// The other way in: building a child env from the raw process
			// environment.
			name:       "child-env/raw-os-environ",
			gate:       "check-child-env.sh",
			file:       "core/tools/bash/zz_gate_probe_childenv.go",
			content:    "package bash\n\nimport \"os\"\n\nfunc zzGateProbeChildEnv() []string { return os.Environ() }\n",
			wantOutput: "os.Environ() outside core/childenv",
		},
	}

	for _, tc := range cases {
		tc := tc
		// Not parallel: these mutate the working tree.
		t.Run(tc.name, func(t *testing.T) {
			var cleanup func()
			if tc.file != "" {
				full := filepath.Join(root, tc.file)
				cleanup = plant(t, full, tc.content, tc.append)
				defer cleanup()
			}
			if tc.file2 != "" {
				full2 := filepath.Join(root, tc.file2)
				cleanup2 := plant(t, full2, tc.content2, tc.append2)
				defer cleanup2()
			}

			violationDesc := tc.file
			if violationDesc == "" {
				// An ABSENCE-shaped violation (e.g. a missing snapshot
				// directory) has no file to name — describe it by env
				// instead so the failure message still says what was
				// actually varied.
				violationDesc = fmt.Sprintf("env %v", tc.env)
			}

			code, out := runGateEnv(t, tc.gate, root, tc.env)
			if code == 0 {
				t.Fatalf("%s exited 0 with a planted violation (%s) — the gate cannot fail.\noutput:\n%s",
					tc.gate, violationDesc, out)
			}
			// A non-zero exit alone is a weak proof: a gate that is
			// BROKEN (fails on every run, planted violation or not)
			// satisfies it. check-tests-are-hermetic.sh shipped in
			// exactly that state and this table passed anyway
			// (upgrade-path-coverage-01PMUG01 WP05 review, 2026-08-18).
			// Where a case names the message the gate is supposed to
			// produce, require it, so the proof is about THIS violation
			// rather than about the gate exiting non-zero for any reason.
			if tc.wantOutput != "" && !strings.Contains(out, tc.wantOutput) {
				t.Fatalf("%s failed with a planted violation (%s), but its output does not mention %q — "+
					"it may be failing for an unrelated reason.\noutput:\n%s",
					tc.gate, violationDesc, tc.wantOutput, out)
			}
		})
	}
}

// plant writes (or appends to) a file and returns a restore func.
func plant(t *testing.T, full, content, appendText string) func() {
	t.Helper()

	if appendText != "" {
		orig, err := os.ReadFile(full)
		if err != nil {
			t.Fatalf("reading %s: %v", full, err)
		}
		// Journal BEFORE touching the file — see plantguard_test.go. A
		// timeout kills the binary without unwinding defers, so the only
		// record that survives is one written first.
		journalPlant(plantRecord{Path: full, Orig: string(orig), Existed: true, Planted: string(orig) + appendText})
		if err := os.WriteFile(full, append(orig, []byte(appendText)...), 0o644); err != nil {
			t.Fatalf("appending to %s: %v", full, err)
		}
		return func() {
			if err := os.WriteFile(full, orig, 0o644); err != nil {
				t.Errorf("restoring %s: %v — WORKING TREE IS DIRTY", full, err)
			}
			journalClear(full)
		}
	}

	if _, err := os.Stat(full); err == nil {
		t.Fatalf("probe file %s already exists; refusing to clobber it", full)
	}
	// Some probes live in a package that does not exist yet (the
	// unregistered-builtin-tool case needs a fresh directory under
	// core/tools/). Track whether we created it so cleanup can undo it —
	// git ignores empty directories, but a leftover one confuses the next
	// run's "refusing to clobber" guard less than a leftover file would.
	dir := filepath.Dir(full)
	createdDir := ""
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("creating %s: %v", dir, err)
		}
		createdDir = dir
	}
	journalPlant(plantRecord{Path: full, Existed: false, Planted: content, CreatedDir: createdDir})
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", full, err)
	}
	return func() {
		if err := os.Remove(full); err != nil {
			t.Errorf("removing %s: %v — WORKING TREE IS DIRTY", full, err)
		}
		journalClear(full)
		if createdDir != "" {
			if err := os.Remove(createdDir); err != nil {
				t.Errorf("removing %s: %v — WORKING TREE IS DIRTY", createdDir, err)
			}
		}
	}
}

// plantReplace performs a journaled read-mutate-restore on an EXISTING
// file, replacing the first occurrence of target with mutated. plant()'s
// append mode can only add content at the very END of a file, which
// cannot express "an existing slice literal gains a new element in the
// middle of the file" — the shape check-served-mode-topic-forwarding.sh's
// reverse-direction proof needs (a new passthroughTopics entry has to
// land before the slice's closing brace, not after the whole file).
// Journaled exactly the way plant()'s append branch journals its own
// mutation, so a `-timeout` kill mid-plant heals on TestMain's next run
// the same way every other case in this file does — see
// plantguard_test.go. This intentionally does NOT retrofit the five
// pre-existing bare-os.WriteFile-plus-defer read-mutate-restore tests
// noted in TestStructuredOutputRowParityGate_PlantedEncoderDropFires's
// doc comment; it only avoids adding a sixth one.
func plantReplace(t *testing.T, full, target, mutated string) func() {
	t.Helper()
	orig, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("reading %s: %v", full, err)
	}
	if !strings.Contains(string(orig), target) {
		t.Fatalf("target text not found in %s — the anchor may have moved; update this test:\n%q", full, target)
	}
	newContent := strings.Replace(string(orig), target, mutated, 1)
	// Journal BEFORE touching the file — see plant()'s append branch and
	// plantguard_test.go for the rationale: a kill after the write but
	// before cleanup runs is exactly the case the journal exists for.
	journalPlant(plantRecord{Path: full, Orig: string(orig), Existed: true, Planted: newContent})
	if err := os.WriteFile(full, []byte(newContent), 0o644); err != nil {
		t.Fatalf("writing %s: %v", full, err)
	}
	return func() {
		if err := os.WriteFile(full, orig, 0o644); err != nil {
			t.Errorf("restoring %s: %v — WORKING TREE IS DIRTY", full, err)
		}
		journalClear(full)
	}
}

// TestInstallProviderCoverageGate_PackTranslationRemovedFires — fleet
// wire-contract WP04 (2026-10-06). Fleet's catalog kind "pack" maps to the
// harness install kind "agent_pack" ONLY through core/fleet's
// CatalogKindForCapability / CapabilityKindForCatalog. The gate honours the
// mapping while that translation exists; this plant deletes the translation
// helper and proves "pack" is reported unmapped again, so the exception in
// the gate cannot outlive the code that justifies it.
func TestInstallProviderCoverageGate_PackTranslationRemovedFires(t *testing.T) {
	root := repoRoot(t)
	catalog := filepath.Join(root, "core", "fleet", "catalog.go")
	defer plantReplace(t, catalog, "func CapabilityKindForCatalog(", "func capabilityKindForCatalogRemovedProbe(")()

	code, out := runGate(t, "check-install-provider-coverage.sh", root)
	if code == 0 {
		t.Fatalf("gate passed with the pack<->agent_pack translation removed:\n%s", out)
	}
	if !strings.Contains(out, `CatalogItemKind "pack" has no install.Kind`) {
		t.Fatalf("gate failed for an unexpected reason:\n%s", out)
	}
}

// TestInstallProviderCoverageGate_CommentedConsumerTestDoesNotCount — the
// 4th planted proof for check-install-provider-coverage.sh (review M2,
// install-framework-01DOGF0B). The reviewer's degenerate probe: a kind
// registered (here with a nil provider) and taken off the allowlist, whose
// only "consumer test" is a commented-out function. The unanchored grep
// accepted the comment and reported clean. With the allowlist line removed
// the only remaining violation is the missing consumer test, so the
// expected message discriminates the fix from any incidental failure.
func TestInstallProviderCoverageGate_CommentedConsumerTestDoesNotCount(t *testing.T) {
	root := repoRoot(t)
	allow := filepath.Join(root, "scripts", "ci", "allowlists", "install-provider-coverage.txt")
	orig, err := os.ReadFile(allow)
	if err != nil {
		t.Fatal(err)
	}
	var line string
	for _, l := range strings.Split(string(orig), "\n") {
		if strings.HasPrefix(l, "agent_pack ") {
			line = l + "\n"
		}
	}
	if line == "" {
		t.Fatal("agent_pack is no longer allowlisted — move this probe to a still-allowlisted kind")
	}
	defer plantReplace(t, allow, line, "")()
	defer plant(t, filepath.Join(root, "core", "rpc", "zz_gate_probe_install.go"),
		"package rpc\n\nfunc zzGateProbeInstall(fw interface{ Register(any, any) error }) {\n\t_ = fw.Register(install.KindAgentPack, nil)\n}\n", "")()
	defer plant(t, filepath.Join(root, "core", "rpc", "zz_gate_probe_install_test.go"),
		"package rpc\n\n// func TestInstallProvider_AgentPack_ConsumerSeesInstall(t *testing.T) {}\n", "")()

	code, out := runGate(t, "check-install-provider-coverage.sh", root)
	if code == 0 {
		t.Fatalf("gate passed with a nil-provider registration whose only consumer test is commented out:\n%s", out)
	}
	if !strings.Contains(out, "install.KindAgentPack (\"agent_pack\") is registered") || !strings.Contains(out, "has no consumer test") {
		t.Fatalf("gate failed, but not on the missing consumer test:\n%s", out)
	}
}

// TestServedModeTopicForwardingGate_PlantedOrphanBroadcastFires is the
// REVERSE-direction planted-violation proof for
// check-served-mode-topic-forwarding.sh's pass 2 (#69): a topic present
// in core/serve/wsstream.go's passthroughTopics with NO real frontend
// useEventStream subscriber. Before pass 2 existed, this shape was
// invisible: pass 1 only ever asked "does a subscribed topic reach
// passthroughTopics", never the reverse "does everything in
// passthroughTopics reach a subscriber" — dead weight forwarded to every
// served connection, and a passthroughTopics entry that no longer
// states real intent (the entries are the single hand-authored source
// of truth the TS list is generated from, so an orphan there is read as
// a statement of intent nobody meant).
//
// Two plants, both journaled so a `-timeout` kill mid-plant heals on the
// next run (mirrors the two-plant shape of
// "served-mode-topic-forwarding/subscribed-not-forwarded" above, which
// proves the FORWARD direction; this proves the reverse):
//  1. A brand-new Topic* const (plant(), create mode — already
//     journaled).
//  2. wsstream.go's passthroughTopics slice gains that const as a new
//     element (plantReplace, above — inserting into an existing slice
//     literal is not expressible through plant()'s append-to-end-of-file
//     mode).
//
// No frontend file is planted — the ABSENCE of a subscriber is the
// violation being proved.
func TestServedModeTopicForwardingGate_PlantedOrphanBroadcastFires(t *testing.T) {
	root := repoRoot(t)

	constFile := filepath.Join(root, "core", "rpc", "zz_gate_probe_orphan.go")
	constContent := "package rpc\n\n" +
		"// TopicZzGateProbeServedOrphan is planted by gates_can_fail_test.go's\n" +
		"// check-served-mode-topic-forwarding.sh pass-2 (reverse direction)\n" +
		"// proof and removed after the test runs. Deliberately has no\n" +
		"// frontend useEventStream subscriber — that absence is the point.\n" +
		"const TopicZzGateProbeServedOrphan = \"zzgateprobe:served-orphan\"\n"
	cleanupConst := plant(t, constFile, constContent, "")
	defer cleanupConst()

	wsstreamPath := filepath.Join(root, "core", "serve", "wsstream.go")
	// Anchored to the ENTRY LINE, not to "entry + closing brace". The
	// original anchor was "\tmcpview.TopicMCPHealthChanged,\n}\n", which
	// silently assumed that topic was the LAST element of passthroughTopics
	// -- it stopped being last the moment the #336 follow-up appended five
	// more, and this proof broke with "target text not found". Finding #67
	// is the same class (a planted proof depending on file ORDER rather than
	// content); anchor on content so appending to the slice cannot break it.
	const target = "\tmcpview.TopicMCPHealthChanged,\n"
	mutated := "\tmcpview.TopicMCPHealthChanged,\n\trpc.TopicZzGateProbeServedOrphan,\n"
	cleanupSlice := plantReplace(t, wsstreamPath, target, mutated)
	defer cleanupSlice()

	code, out := runGate(t, "check-served-mode-topic-forwarding.sh", root)
	if code == 0 {
		t.Fatalf("check-served-mode-topic-forwarding.sh exited 0 with a passthroughTopics entry "+
			"(TopicZzGateProbeServedOrphan) that has no useEventStream consumer — the reverse-direction "+
			"pass cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "TopicZzGateProbeServedOrphan") || !strings.Contains(out, "zzgateprobe:served-orphan") {
		t.Fatalf("gate failed, but its output does not name the planted orphan topic "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestServedModeTopicForwardingGate_PlantedPassthroughDiscoveryFloorFires
// is the planted-violation proof for the PASSTHROUGH_BLOCK floor guard
// (2026-09-11 hardening). Before the floor guard existed, reformatting
// core/serve/wsstream.go's `var passthroughTopics = []string{ ... }`
// declaration into a grouped `var (...)` block — a realistic
// gofmt-adjacent change, not a contrived one — silently broke the awk
// pattern this gate anchors discovery on (`/var passthroughTopics =
// \[\]string\{/`). PASSTHROUGH_BLOCK went empty, pass 1 (forward
// direction) fell back to "not forwarded" for every candidate, and pass 2
// (reverse direction, which reuses the same block) reported "0 entries
// checked... clean" — a gate malfunction indistinguishable from an
// actually-empty passthroughTopics list. The only reason the OLD gate
// still exited non-zero on this shape at all was incidental coupling: as
// long as pass 1 had at least one non-allowlisted forwarded+consumed
// topic, it still failed loudly for an unrelated reason. This test
// proves the NEW, explicit floor guard fires on its own terms, not by
// relying on that coupling.
//
// Two plantReplace calls on the SAME file (core/serve/wsstream.go),
// applied and cleaned up in sequence: the opening `var passthroughTopics
// = []string{` line gains a wrapping `var (`, and the closing `}` right
// after the last real entry (mcpview.TopicMCPHealthChanged) gains a
// matching `)` — kept syntactically valid Go throughout, mirroring the
// exact defect class described in BLOCKER 1's repro ("reformat
// passthroughTopics into a grouped var (...) block").
func TestServedModeTopicForwardingGate_PlantedPassthroughDiscoveryFloorFires(t *testing.T) {
	root := repoRoot(t)
	wsstreamPath := filepath.Join(root, "core", "serve", "wsstream.go")

	const openTarget = "var passthroughTopics = []string{\n"
	const openMutated = "var (\n\tpassthroughTopics = []string{\n"
	cleanupOpen := plantReplace(t, wsstreamPath, openTarget, openMutated)
	defer cleanupOpen()

	// Unlike the proof above, this one genuinely needs the DECLARATION'S
	// TERMINATOR: it wraps the whole declaration in a grouped var (...)
	// block, so it must close the slice and then the group. That makes it
	// inherently coupled to whatever entry is currently last -- it was
	// anchored on mcpview.TopicMCPHealthChanged and broke when the #336
	// follow-up appended five topics after it. Kept terminator-anchored on
	// purpose (the mutation has no other valid form), and the mitigation is
	// that plantReplace fails LOUDLY with "the anchor may have moved; update
	// this test" rather than silently planting nothing -- which is exactly
	// the difference between this and finding #67's silent version.
	// If you append to passthroughTopics, update the entry named here
	// (install-framework-01DOGF0B WP04 appended the two capability topics).
	const closeTarget = "\tinstall.TopicCapabilityUninstalled,\n}\n"
	const closeMutated = "\tinstall.TopicCapabilityUninstalled,\n\t}\n)\n"
	cleanupClose := plantReplace(t, wsstreamPath, closeTarget, closeMutated)
	defer cleanupClose()

	code, out := runGate(t, "check-served-mode-topic-forwarding.sh", root)
	if code == 0 {
		t.Fatalf("check-served-mode-topic-forwarding.sh exited 0 after passthroughTopics was "+
			"reformatted into a grouped var (...) block — PASSTHROUGH_BLOCK discovery silently broke "+
			"and the gate reported clean instead of a discovery malfunction.\noutput:\n%s", out)
	}
	if code != 2 {
		t.Fatalf("check-served-mode-topic-forwarding.sh exited %d, want 2 (the documented "+
			"discovery-malfunction exit code).\noutput:\n%s", code, out)
	}
	if !strings.Contains(out, "passthroughTopics discovery resolved 0 real Topic* token") {
		t.Fatalf("gate failed, but its output does not name the passthroughTopics discovery floor "+
			"failure (a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestServedModeTopicForwardingGate_PlantedFrontendDiscoveryFloorFires is
// the planted-violation proof for the FRONTEND_CALL_COUNT floor guard
// (2026-09-11 hardening, the other half of the same fix). Before the
// floor guard existed, renaming every real `useEventStream(...)` call
// site (a realistic wholesale-rename refactor of the composable, not a
// contrived one) silently zeroed FRONTEND_WINDOW. Because frontend_hit —
// computed by substring-matching against FRONTEND_WINDOW — determines
// CANDIDACY (not just pass/fail) for pass 1, an empty window did not
// fail every candidate; it disqualified them from candidacy entirely, so
// pass 1 reported "0 candidates... clean". Pass 2 (which also reads
// FRONTEND_WINDOW to decide whether a passthroughTopics entry is
// consumed) was the only thing still failing loudly on this shape,
// again incidental coupling rather than a guard.
//
// This defect class is fundamentally repo-wide (the check aggregates a
// count across every production frontend/src file), so — unlike the
// passthrough proof above, which is a two-line change to one file —
// proving it requires actually renaming every real call site the gate's
// own discovery would find, run the gate, and restore every file
// byte-for-byte afterward. That is a larger footprint than this file's
// usual plant()/plantReplace() single- or dual-file cases, but there is
// no smaller-footprint mutation that is faithful to what "FRONTEND_WINDOW
// resolves to zero real matches" actually requires: any topic-count
// floor on a repo-wide aggregate can only be driven to zero by
// eliminating every real match, regardless of how low the floor is set.
//
// Each touched file is journaled via journalPlant/journalClear (the same
// primitive plant()/plantReplace() use) before it is mutated, so a
// `-timeout` kill mid-run heals via TestMain on the next invocation
// exactly like every other case in this file — see plantguard_test.go.
func TestServedModeTopicForwardingGate_PlantedFrontendDiscoveryFloorFires(t *testing.T) {
	root := repoRoot(t)
	frontendSrc := filepath.Join(root, "frontend", "src")

	callSitePattern := regexp.MustCompile(`useEventStream(<[^>]*>)?\(`)

	type mutatedFile struct {
		path    string
		orig    string
		planted string
	}
	var mutated []mutatedFile

	err := filepath.WalkDir(frontendSrc, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".vue") {
			return nil
		}
		if strings.HasSuffix(name, ".spec.ts") || strings.HasSuffix(name, ".test.ts") {
			return nil
		}
		if strings.Contains(filepath.ToSlash(path), "/__tests__/") {
			return nil
		}
		orig, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !callSitePattern.MatchString(string(orig)) {
			return nil
		}
		planted := callSitePattern.ReplaceAllString(string(orig), "zzGateProbeRenamedUseEventStream${1}(")
		mutated = append(mutated, mutatedFile{path: path, orig: string(orig), planted: planted})
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s to find useEventStream call sites: %v", frontendSrc, err)
	}
	if len(mutated) == 0 {
		t.Fatalf("found zero production files containing a useEventStream(...) call site under %s — "+
			"the walk itself is broken (wrong path, or the pattern no longer matches this codebase); "+
			"cannot plant the floor-guard violation this test proves", frontendSrc)
	}

	// Journal every file BEFORE mutating (same discipline as plant()'s
	// append branch), then write the mutation. Two separate loops so the
	// journal is complete before any real write happens.
	for _, mf := range mutated {
		journalPlant(plantRecord{Path: mf.path, Orig: mf.orig, Existed: true, Planted: mf.planted})
	}
	defer func() {
		for i := len(mutated) - 1; i >= 0; i-- {
			mf := mutated[i]
			if err := os.WriteFile(mf.path, []byte(mf.orig), 0o644); err != nil {
				t.Errorf("restoring %s: %v — WORKING TREE IS DIRTY", mf.path, err)
				continue
			}
			journalClear(mf.path)
		}
	}()
	for _, mf := range mutated {
		if err := os.WriteFile(mf.path, []byte(mf.planted), 0o644); err != nil {
			t.Fatalf("planting renamed call sites into %s: %v", mf.path, err)
		}
	}

	code, out := runGate(t, "check-served-mode-topic-forwarding.sh", root)
	if code == 0 {
		t.Fatalf("check-served-mode-topic-forwarding.sh exited 0 after every real useEventStream(...) "+
			"call site (%d file(s)) was renamed — FRONTEND_WINDOW discovery silently broke and the gate "+
			"reported clean instead of a discovery malfunction.\noutput:\n%s", len(mutated), out)
	}
	if code != 2 {
		t.Fatalf("check-served-mode-topic-forwarding.sh exited %d, want 2 (the documented "+
			"discovery-malfunction exit code).\noutput:\n%s", code, out)
	}
	if !strings.Contains(out, "frontend useEventStream discovery found 0 call site") {
		t.Fatalf("gate failed, but its output does not name the frontend discovery floor failure "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestToolContainmentUnconditionalGate_PlantedConditionalWrapperFails is
// the planted-violation proof for
// check-tool-containment-unconditional.sh (AC-015,
// harness-self-attach-01PMHS01 UNIT-4). The shared plant() helper above
// only supports appending to, or creating, a file — this gate's defect
// class is specifically about an EXISTING line's indentation (nesting
// the merged-resolver construction back inside a conditional), which
// append cannot express, so this test does its own
// read-mutate-restore cycle on core/rpc/api.go directly rather than
// going through the cases table.
func TestToolContainmentUnconditionalGate_PlantedConditionalWrapperFails(t *testing.T) {
	root := repoRoot(t)
	apiPath := filepath.Join(root, "core", "rpc", "api.go")

	orig, err := os.ReadFile(apiPath)
	if err != nil {
		t.Fatalf("reading %s: %v", apiPath, err)
	}

	const target = "\tperms := toolloop.NewMergedResolver(staticPerms, sessionArm)\n"
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected line not found in api.go — the UNIT-4 wire may have moved; "+
			"update this test and the gate together:\n%q", target)
	}

	// Reproduce the pre-UNIT-4 shape: the construction nested one level
	// deeper inside a conditional. Still assigns via `perms := ...` — the
	// gate must catch the INDENTATION change (nesting), not merely a
	// renamed variable.
	mutated := "\tif c != nil && c.DataDir() != \"\" {\n" +
		"\t\tperms := toolloop.NewMergedResolver(staticPerms, sessionArm)\n" +
		"\t\t_ = perms\n" +
		"\t}\n" +
		"\tvar perms toolloop.PermissionResolver\n"
	newContent := strings.Replace(string(orig), target, mutated, 1)

	if err := os.WriteFile(apiPath, []byte(newContent), 0o644); err != nil {
		t.Fatalf("writing mutated api.go: %v", err)
	}
	defer func() {
		if err := os.WriteFile(apiPath, orig, 0o644); err != nil {
			t.Errorf("restoring api.go: %v — WORKING TREE IS DIRTY", err)
		}
	}()

	code, out := runGate(t, "check-tool-containment-unconditional.sh", root)
	if code == 0 {
		t.Fatalf("check-tool-containment-unconditional.sh exited 0 with the merged resolver "+
			"nested back inside a conditional — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "conditional-assignment shape") {
		t.Fatalf("gate failed, but its output does not mention the expected defect class "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestAuditStoreBeforeRetentionGate_PlantedStoreRemovalFails is the
// planted-violation proof for check-audit-store-before-retention.sh (G-1,
// audit-that-tells-the-truth-01PMZA10 WP12). The shared plant() helper
// above only supports appending to, or creating, a file — this gate's
// defect class is specifically about REMOVING an existing option from an
// existing call (`audit.WithStore(auditStore)` dropped from the
// auditOpts literal in core/rpc/api.go while
// `eventlog.NewLocalRetentionScheduler(` stays present, exactly the
// shape a future refactor that "simplifies" the option list without
// touching the sweeper could produce), which append cannot express — so
// this test does its own read-mutate-restore cycle on core/rpc/api.go
// directly, mirroring TestToolContainmentUnconditionalGate_
// PlantedConditionalWrapperFails above.
func TestAuditStoreBeforeRetentionGate_PlantedStoreRemovalFails(t *testing.T) {
	root := repoRoot(t)
	apiPath := filepath.Join(root, "core", "rpc", "api.go")

	orig, err := os.ReadFile(apiPath)
	if err != nil {
		t.Fatalf("reading %s: %v", apiPath, err)
	}

	const target = "auditOpts := []audit.Option{audit.WithSubscriber(a.broker), audit.WithGate(auditGate), audit.WithStore(auditStore)}"
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected line not found in api.go — the UNIT-4 wire may have moved; "+
			"update this test and the gate together:\n%q", target)
	}
	// Drop ONLY the WithStore option — the sweep construction site
	// (eventlog.NewLocalRetentionScheduler) and the frontend panel copy
	// both stay untouched, reproducing exactly the ordering violation
	// G-1 exists to catch: claims outliving the store that backs them.
	mutated := "auditOpts := []audit.Option{audit.WithSubscriber(a.broker), audit.WithGate(auditGate)}"
	newContent := strings.Replace(string(orig), target, mutated, 1)

	if err := os.WriteFile(apiPath, []byte(newContent), 0o644); err != nil {
		t.Fatalf("writing mutated api.go: %v", err)
	}
	defer func() {
		if err := os.WriteFile(apiPath, orig, 0o644); err != nil {
			t.Errorf("restoring api.go: %v — WORKING TREE IS DIRTY", err)
		}
	}()

	code, out := runGate(t, "check-audit-store-before-retention.sh", root)
	if code == 0 {
		t.Fatalf("check-audit-store-before-retention.sh exited 0 with audit.WithStore( removed "+
			"while a sweep construction site remains — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "NewLocalRetentionScheduler(") {
		t.Fatalf("gate failed, but its output does not mention the expected defect "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestSingleMoveWriterGate_EventLogMapKeyIsNotSQL is the negative half of
// the 2026-10-05 clause-2c narrowing: a map-key assignment naming the
// column as an event-log payload key — the exact shape of agentgraph's
// run_start payload in core/agentgraph/kernel.go — must NOT trip the
// gate. Its positive half (the same opening shape carrying SQL still
// fires) is single-move-writer/map-key-line-carrying-sql above.
func TestSingleMoveWriterGate_EventLogMapKeyIsNotSQL(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "rpc", "zz_gate_probe.go")
	if _, err := os.Stat(probe); err == nil {
		t.Fatalf("%s already exists — refusing to overwrite it", probe)
	}
	content := "package rpc\n\nfunc zzGateProbe(p map[string]any, env struct{ TurnSpanID string }) {\n" +
		"\tp[\"turn_span_id\"] = env.TurnSpanID\n" +
		"\tp[\"move_index\"] = env.TurnSpanID // mirrors the column\n" +
		"}\n"
	if err := os.WriteFile(probe, []byte(content), 0o644); err != nil {
		t.Fatalf("writing probe: %v", err)
	}
	defer func() {
		if err := os.Remove(probe); err != nil {
			t.Errorf("removing %s: %v — WORKING TREE IS DIRTY", probe, err)
		}
	}()

	code, out := runGate(t, "check-single-move-writer.sh", root)
	if code != 0 {
		t.Fatalf("check-single-move-writer.sh fired on an event-log map key (not SQL):\n%s", out)
	}
}

// TestTransportParityGate_PlantedCommentOnlyArmFails is
// connector-lifecycle-truth-01PMZ303 UNIT-15's G-1 planted-violation
// proof. Unlike the gates above, check-transport-parity.sh reads
// core/mcp/dispatch/pool.go via a test-only overlay env var
// (TRANSPORT_PARITY_POOL_GO), so this test never touches the real
// tracked file at all — no read/write/defer-restore cycle, no risk of
// leaving the working tree dirty on a crash mid-test.
//
// Reproduces the exact pre-UNIT-6 shape (spec.md §1.3): the http case's
// real `d.httpPool.CloseOne(ctx, id)` call replaced by a comment-only
// body, which would fall through to the function's shared error tail —
// or, in the pre-UNIT-6 code this mirrors, its shared `return nil`.
func TestTransportParityGate_PlantedCommentOnlyArmFails(t *testing.T) {
	root := repoRoot(t)
	poolPath := filepath.Join(root, "core", "mcp", "dispatch", "pool.go")

	orig, err := os.ReadFile(poolPath)
	if err != nil {
		t.Fatalf("reading %s: %v", poolPath, err)
	}

	const target = "\tcase \"http\":\n\t\tif d.httpPool != nil {\n\t\t\treturn d.httpPool.CloseOne(ctx, id)\n\t\t}"
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected http case block not found in pool.go — closeOneByTag's shape may have "+
			"moved; update this test and the gate together:\n%q", target)
	}
	const mutated = "\tcase \"http\":\n\t\t// TODO: http pool does not yet expose CloseOne"
	newContent := strings.Replace(string(orig), target, mutated, 1)

	scratch := t.TempDir()
	scratchPool := filepath.Join(scratch, "pool_mutated.go")
	if err := os.WriteFile(scratchPool, []byte(newContent), 0o644); err != nil {
		t.Fatalf("writing scratch mutated pool.go: %v", err)
	}

	code, out := runGateEnv(t, "check-transport-parity.sh", root, map[string]string{
		"TRANSPORT_PARITY_POOL_GO": scratchPool,
	})
	if code == 0 {
		t.Fatalf("check-transport-parity.sh exited 0 with the http case's CloseOne call replaced "+
			"by a bare comment — the gate cannot fail on the exact defect class it exists to "+
			"catch.\noutput:\n%s", out)
	}
	if !strings.Contains(out, `case "http"`) {
		t.Fatalf("gate failed, but its output does not name the http case "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}

	// True-negative companion, same run: the REAL (unmutated) file must
	// still pass, proving the gate does not fire on everything.
	realCode, realOut := runGate(t, "check-transport-parity.sh", root)
	if realCode != 0 {
		t.Fatalf("check-transport-parity.sh failed against the real, unmutated pool.go — "+
			"the gate is not correctly scoped:\n%s", realOut)
	}
}

// TestRecipeTokenSubstitutionGate_PlantedUnmanifestedTokenFails is
// connector-lifecycle-truth-01PMZ303 UNIT-15's G-2 planted-violation
// proof, first half: a "${...}" token on a JSON path with NO manifest
// entry must fail the gate. Reproduces the exact oauth-clientid-not-
// substituted shape (spec.md §1.2) on a different, deliberately
// uncovered path (env_keys[].display) so this test cannot accidentally
// pass just because auth.client_id already has real coverage.
//
// Uses the gate's G2_REGISTRY_JSON override so this never touches the
// real tracked registry.json.
func TestRecipeTokenSubstitutionGate_PlantedUnmanifestedTokenFails(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(root, "core", "mcp", "recipes", "registry.json")

	raw, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("reading %s: %v", registryPath, err)
	}
	var data struct {
		Recipes []map[string]any `json:"recipes"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("unmarshal registry.json: %v", err)
	}
	planted := false
	for _, r := range data.Recipes {
		envKeys, ok := r["env_keys"].([]any)
		if !ok || len(envKeys) == 0 {
			continue
		}
		first, ok := envKeys[0].(map[string]any)
		if !ok {
			continue
		}
		first["display"] = "${KAMEAS_TEST_PLANTED}"
		planted = true
		break
	}
	if !planted {
		t.Fatal("no registry recipe with a non-empty env_keys array found — cannot plant the violation")
	}
	mutated, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal mutated registry.json: %v", err)
	}

	scratch := t.TempDir()
	scratchRegistry := filepath.Join(scratch, "registry_planted.json")
	if err := os.WriteFile(scratchRegistry, mutated, 0o644); err != nil {
		t.Fatalf("writing scratch registry.json: %v", err)
	}

	code, out := runGateEnv(t, "check-recipe-token-substitution.sh", root, map[string]string{
		"G2_REGISTRY_JSON": scratchRegistry,
	})
	if code == 0 {
		t.Fatalf("check-recipe-token-substitution.sh exited 0 with a \\${...} token planted on "+
			"env_keys[].display, a path with no manifest entry — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "env_keys[].display") {
		t.Fatalf("gate failed, but its output does not name the uncovered path "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestRecipeTokenSubstitutionGate_PlantedStaleManifestEntryFails is G-2's
// second planted-violation proof: a manifest entry whose grep pattern
// matches nothing (the call site was deleted or renamed) must ALSO fail
// — this is what stops the manifest degrading into an opt-out list.
func TestRecipeTokenSubstitutionGate_PlantedStaleManifestEntryFails(t *testing.T) {
	root := repoRoot(t)
	manifestPath := filepath.Join(root, "scripts", "ci", "allowlists", "g2-recipe-substituted-paths.txt")

	orig, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("reading %s: %v", manifestPath, err)
	}
	const target = `auth.client_id|SubstituteString\(clientID`
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected manifest line not found — update this test and the manifest together:\n%q", target)
	}
	mutated := strings.Replace(string(orig), target,
		`auth.client_id|ThisFunctionDoesNotExistAnywhereZzGateProbe12345`, 1)

	scratch := t.TempDir()
	scratchManifest := filepath.Join(scratch, "manifest_stale.txt")
	if err := os.WriteFile(scratchManifest, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing scratch manifest: %v", err)
	}

	code, out := runGateEnv(t, "check-recipe-token-substitution.sh", root, map[string]string{
		"G2_MANIFEST": scratchManifest,
	})
	if code == 0 {
		t.Fatalf("check-recipe-token-substitution.sh exited 0 with auth.client_id's manifest "+
			"pattern pointing at a symbol that does not exist — a deleted call site whose "+
			"manifest entry survives must fail, not pass.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "auth.client_id") {
		t.Fatalf("gate failed, but its output does not name the stale path "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}

	// True-negative companion: the real manifest against the real tree
	// must still pass.
	realCode, realOut := runGate(t, "check-recipe-token-substitution.sh", root)
	if realCode != 0 {
		t.Fatalf("check-recipe-token-substitution.sh failed against the real manifest + catalogs — "+
			"the gate is not correctly scoped:\n%s", realOut)
	}
}

// TestServeGapClassificationGate_PlantedUntriagedEntryFiresRegardlessOfSectionOrder
// is the planted-violation proof for check-serve-gap-classification.sh's
// untriaged date/owner check (AC-717, #67).
//
// This case used to live in the shared cases table above, using plant()'s
// EOF-append semantics: `append` just tacked the plant onto whatever
// content happened to be the LAST byte in
// scripts/ci/allowlists/i15-serve-dispatch-gap.txt. That only proved the
// gate could fail while the file's last "# CLASS:" section happened to
// be `untriaged` — true when the case was written, but not a property
// of the gate, just an accident of file layout. When a later sweep
// (release/v0.78.0) made `boundary-panelled` the last section instead,
// the EOF-appended plant landed there: `boundary-panelled` has no
// date/owner check, so the `undated` per-entry check this test exists to
// pin never saw it. The gate still failed non-zero — but only because
// the injected quoted line bumped the boundary-panelled section's actual
// entry count one past its stated "# N entries." header, a REAL but
// different defect class whose message never names the planted entry.
// The proof kept "passing" (non-zero exit, `wantOutput` matched some
// prior run's cached expectation) while silently testing nothing about
// the class of bug it was written for — worked around once by reordering
// sections back (ordering only, no content change), which fixes nothing
// about the proof's fragility.
//
// Fixed here by anchoring the plant to the `# CLASS: untriaged --`
// header LINE, found by content (a prefix match), and inserting
// immediately after it — never at EOF. The plant lands inside the
// untriaged section no matter where that section sits in the file, so
// this proof cannot go quietly wrong the way the table-case version did.
//
// Not folded back into the shared cases table because plant() only
// supports "create a new file" or "append at EOF" — inserting after an
// interior anchor line needs its own read-mutate-restore cycle, the same
// reason TestToolContainmentUnconditionalGate_PlantedConditionalWrapperFails
// and TestAuditStoreBeforeRetentionGate_PlantedStoreRemovalFails above
// are also standalone. Uses journalPlant/journalClear (not a bare
// defer) for the same crash-safety reason plant() does: this mutates a
// real, currently-committed repo file directly on disk (unlike the
// go-toolchain-only overlay technique below, which does not apply here
// — check-serve-gap-classification.sh is a bash script that reads the
// allowlist straight off disk, not through `go build`/`go test`/`go vet`,
// so there is no overlay layer for a bash `cat`/`read` loop to honor).
func TestServeGapClassificationGate_PlantedUntriagedEntryFiresRegardlessOfSectionOrder(t *testing.T) {
	root := repoRoot(t)
	allowlistPath := filepath.Join(root, "scripts", "ci", "allowlists", "i15-serve-dispatch-gap.txt")

	orig, err := os.ReadFile(allowlistPath)
	if err != nil {
		t.Fatalf("reading %s: %v", allowlistPath, err)
	}

	const anchor = "# CLASS: untriaged -- "
	lines := strings.Split(string(orig), "\n")
	anchorIdx := -1
	for i, l := range lines {
		if strings.HasPrefix(l, anchor) {
			anchorIdx = i
			break
		}
	}
	if anchorIdx == -1 {
		t.Fatalf("no line starting %q found in %s — the untriaged class may have been "+
			"renamed or removed; update this test and the gate together", anchor, allowlistPath)
	}

	// Insert directly after the header line, before whatever comes next
	// (the header's own reason paragraph, or the section's "# N entries."
	// line — order among those does not matter to the gate's parser,
	// which tracks current_class/reason_block by content, not position).
	plantLines := []string{
		`# No date or owner mentioned anywhere in this reason.`,
		`"Zz_Injected"`,
	}
	mutatedLines := make([]string, 0, len(lines)+len(plantLines))
	mutatedLines = append(mutatedLines, lines[:anchorIdx+1]...)
	mutatedLines = append(mutatedLines, plantLines...)
	mutatedLines = append(mutatedLines, lines[anchorIdx+1:]...)
	mutated := strings.Join(mutatedLines, "\n")

	journalPlant(plantRecord{Path: allowlistPath, Orig: string(orig), Existed: true, Planted: mutated})
	if err := os.WriteFile(allowlistPath, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing mutated %s: %v", allowlistPath, err)
	}
	defer func() {
		if err := os.WriteFile(allowlistPath, orig, 0o644); err != nil {
			t.Errorf("restoring %s: %v — WORKING TREE IS DIRTY", allowlistPath, err)
		}
		journalClear(allowlistPath)
	}()

	code, out := runGate(t, "check-serve-gap-classification.sh", root)
	if code == 0 {
		t.Fatalf("check-serve-gap-classification.sh exited 0 with an undated/unowned "+
			"untriaged entry (Zz_Injected) planted right after the untriaged header — "+
			"the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "Zz_Injected") {
		t.Fatalf("check-serve-gap-classification.sh failed with a planted violation, but "+
			"its output does not mention %q — it may be failing for an unrelated reason "+
			"(e.g. only a section entry-count mismatch, the exact failure mode #67 found):\n%s",
			"Zz_Injected", out)
	}
}

// TestStructuredOutputRowParityGate_PlantedEncoderDropFires is the
// planted-violation proof for check-structured-output-row-parity.sh
// (G-3, structured-output-is-reachable-01PMZE14 UNIT-6/WP09).
//
// OVERLAY, NOT read-mutate-restore (PR #323 review; reproduced, not
// hypothesised: re-running the original version of this test with
// `-timeout 1s` killed the process while it was blocked inside the
// nested `go test ./core/llm/...` subprocess, and `git diff` showed
// core/llm/gemini/wire.go left carrying the planted mutation —
// `_ = translated // ZZ_GATE_PROBE: schema silently dropped` — i.e.
// the exact Gemini-structured-output-disabling defect this probe
// exists to catch, persisted into the working tree. A bare `defer`
// (or `t.Cleanup`) cannot run after a hard kill — SIGKILL, OOM, or
// CI's own `-timeout 25m` on a cold-cache run (pr.yml:616) — so the
// restore is not guaranteed. CLAUDE.md already names this class: an
// interrupted run left an orphaned `ci.test` binary that mutated a
// committed `dump.sql`.
//
// The fix is `go test -overlay=<json>`: write the MUTATED content to
// a scratch file under t.TempDir() (never the real path), point an
// overlay JSON's "Replace" map from the real
// core/llm/gemini/wire.go at that scratch file, and pass
// WP09_G3_OVERLAY through runGateEnv so
// check-structured-output-row-parity.sh forwards it as `go test
// -overlay=`. The real file is never opened for writing at any point
// in this test, so the hazard class disappears rather than being
// narrowed — a kill at any instant leaves core/llm/gemini/wire.go
// exactly as git has it, and t.TempDir()'s own cleanup (which also
// isn't kill-safe, but touches only a scratch dir, never a tracked
// file) is the only residue possible.
//
// NOTE for future gate authors: SEVEN other planted-violation tests in
// this file still carry a hazard this test used to have, in two
// different shapes — this fix does NOT convert any of them (doing so
// without studying each one's gate risks silently breaking a working
// planted-violation proof, which is worse than an unsafe-but-correct
// one); recorded here as a follow-up with the overlay technique named
// as the fix.
//
// FIVE use the bare os.WriteFile + defer pattern this test used to
// use — a hard kill (SIGKILL, OOM, a CI -timeout) skips the defer and
// leaves the real file mutated, exactly as reproduced above:
//   - TestToolContainmentUnconditionalGate_PlantedConditionalWrapperFails
//     -> core/rpc/api.go
//   - TestAuditStoreBeforeRetentionGate_PlantedStoreRemovalFails
//     -> core/rpc/api.go
//   - TestBundleVerifyOrderingGate_PlantedNilSignatureFires
//     -> core/trust/bundleadapter.go
//   - TestBundleChannelKindsSyncGate_PlantedDriftFires
//     -> frontend/src/views/bundles/BundlesView.vue
//   - TestServeDispatchDriftGate_PlantedReverseCaseFires
//     -> core/serve/server.go (this one's own docstring already says
//     it mirrors the two core/rpc/api.go probes above — it self-
//     identifies as the same class and was simply missing from an
//     earlier, undercounted version of this note)
//
// TWO more mutate real agentgraph paths through the JOURNALED plant()
// helper instead — safer than the five above, since plantguard_test.go
// can detect and roll back an unclean plant left by a killed process,
// but still NOT overlay-safe (plant() still writes the real file; it
// just also journals the write first so recovery is possible after
// the fact, rather than making the mutation impossible to begin with):
//   - TestCheckDeclaredOutputPorts_IgnoresPortsGenWrites creates
//     core/agentgraph/nodes/manifests/zz_gate_probe_gen.yaml AND
//     appends to core/agentgraph/ports_gen.go. The second target is
//     worth flagging specifically: ports_gen.go is a GENERATED file,
//     so a mutation stranded there by an unrecovered kill would trip
//     bash scripts/ci/check-codegen.sh as drift on top of leaving the
//     ports-declaration gate itself silently poisoned — a second,
//     unrelated failure mode compounding the first.
func TestStructuredOutputRowParityGate_PlantedEncoderDropFires(t *testing.T) {
	root := repoRoot(t)
	wirePath := filepath.Join(root, "core", "llm", "gemini", "wire.go")

	orig, err := os.ReadFile(wirePath)
	if err != nil {
		t.Fatalf("reading %s: %v", wirePath, err)
	}

	const target = "\t\t\tif len(req.ResponseFormat.Schema) > 0 {\n" +
		"\t\t\t\ttranslated, err := translateSchemaForGemini(req.ResponseFormat.Schema)\n" +
		"\t\t\t\tif err != nil {\n" +
		"\t\t\t\t\treturn nil, err\n" +
		"\t\t\t\t}\n" +
		"\t\t\t\tgc.ResponseSchema = translated\n" +
		"\t\t\t}\n"
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected block not found in wire.go — the WP04 arm may have moved; "+
			"update this test and the gate together:\n%q", target)
	}
	// Drop ONLY the schema assignment — the ResponseMimeType line just
	// above it, and gemini.yaml's structured_output rows, both stay
	// untouched. The gate's job is to notice that the row still
	// promises a schema-carrying response while the encoder that used
	// to produce one now silently no-ops. This mutated content is
	// written ONLY to a scratch file below — never to wirePath itself.
	mutated := "\t\t\tif len(req.ResponseFormat.Schema) > 0 {\n" +
		"\t\t\t\ttranslated, err := translateSchemaForGemini(req.ResponseFormat.Schema)\n" +
		"\t\t\t\tif err != nil {\n" +
		"\t\t\t\t\treturn nil, err\n" +
		"\t\t\t\t}\n" +
		"\t\t\t\t_ = translated // ZZ_GATE_PROBE: schema silently dropped\n" +
		"\t\t\t}\n"
	mutatedContent := strings.Replace(string(orig), target, mutated, 1)

	scratch := t.TempDir()
	scratchWire := filepath.Join(scratch, "wire_zz_gate_probe.go")
	if err := os.WriteFile(scratchWire, []byte(mutatedContent), 0o644); err != nil {
		t.Fatalf("writing scratch mutated wire.go: %v", err)
	}

	overlay := struct {
		Replace map[string]string
	}{Replace: map[string]string{wirePath: scratchWire}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	// No defer/restore: wirePath was never written. A kill at any
	// point up to here leaves nothing but an OS-cleaned scratch dir.
	code, out := runGateEnv(t, "check-structured-output-row-parity.sh", root, map[string]string{
		"WP09_G3_OVERLAY": overlayPath,
	})
	if code == 0 {
		t.Fatalf("check-structured-output-row-parity.sh exited 0 with gemini's json_schema arm "+
			"silently dropping the schema (via overlay) while gemini.yaml still advertises "+
			"structured_output: true — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "gemini") {
		t.Fatalf("gate failed, but its output does not mention gemini "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestBundleVerifyOrderingGate_PlantedNilSignatureFires is the
// planted-violation proof for check-bundle-verify-ordering.sh (G-1,
// bundle-download-and-verify-01PMZ909 UNIT-9, spec §2 / §7 G-1). The
// shared plant() helper's append-or-create mode cannot express this
// defect class — an EXISTING field literal (`Signature: req.SignatureBytes,`)
// reverting to the pre-UNIT-2 shape (`Signature: nil,`) while the
// verify call site in core/rpc/views/bundle/impl.go stays present — so
// this test does its own read-mutate-restore cycle on
// core/trust/bundleadapter.go directly, mirroring
// TestToolContainmentUnconditionalGate_PlantedConditionalWrapperFails
// and TestAuditStoreBeforeRetentionGate_PlantedStoreRemovalFails above.
func TestBundleVerifyOrderingGate_PlantedNilSignatureFires(t *testing.T) {
	root := repoRoot(t)
	adapterPath := filepath.Join(root, "core", "trust", "bundleadapter.go")

	orig, err := os.ReadFile(adapterPath)
	if err != nil {
		t.Fatalf("reading %s: %v", adapterPath, err)
	}

	const target = "Signature: req.SignatureBytes,"
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected line not found in bundleadapter.go — the UNIT-2 wire may have moved; "+
			"update this test and the gate together:\n%q", target)
	}
	// Reproduce the exact pre-UNIT-2 defect (spec §1.5): the envelope's
	// Signature field reverts to a hardcoded nil while
	// core/rpc/views/bundle/impl.go still calls VerifyManifestSignatures
	// — the ordering violation this gate exists to catch.
	mutated := "Signature: nil,"
	newContent := strings.Replace(string(orig), target, mutated, 1)

	if err := os.WriteFile(adapterPath, []byte(newContent), 0o644); err != nil {
		t.Fatalf("writing mutated bundleadapter.go: %v", err)
	}
	defer func() {
		if err := os.WriteFile(adapterPath, orig, 0o644); err != nil {
			t.Errorf("restoring bundleadapter.go: %v — WORKING TREE IS DIRTY", err)
		}
	}()

	code, out := runGate(t, "check-bundle-verify-ordering.sh", root)
	if code == 0 {
		t.Fatalf("check-bundle-verify-ordering.sh exited 0 with Signature: nil, restored "+
			"while the impl.go call site remains — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "Signature: nil,") {
		t.Fatalf("gate failed, but its output does not mention the expected defect "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestBundleChannelKindsSyncGate_PlantedDriftFires is the planted-violation
// proof for check-bundle-channel-kinds-sync.sh (bundle-download-and-
// verify-01PMZ909 UNIT-8/UNIT-9). BundlesView.vue's channel picker
// hardcodes CHANNEL_KINDS rather than querying a
// Bundle_ListChannelKinds RPC (none exists — adding one needs a
// frontend/wailsjs/** regen this campaign deliberately does not run);
// this gate is what keeps that hardcoded list from drifting from the
// backend's registered channels.Registry factories. Removes the
// http_mirror entry from CHANNEL_KINDS while
// core/bundle/channels/http/http.go's `const Kind = "http_mirror"`
// stays present — the shape "a real channel package a user cannot
// select from the UI".
func TestBundleChannelKindsSyncGate_PlantedDriftFires(t *testing.T) {
	root := repoRoot(t)
	vuePath := filepath.Join(root, "frontend", "src", "views", "bundles", "BundlesView.vue")

	orig, err := os.ReadFile(vuePath)
	if err != nil {
		t.Fatalf("reading %s: %v", vuePath, err)
	}

	const target = `{ kind: 'http_mirror', label: 'http_mirror — a URL served over HTTP(S)', field: 'url' },`
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected CHANNEL_KINDS entry not found in BundlesView.vue — the UNIT-8 "+
			"picker may have moved; update this test and the gate together:\n%q", target)
	}
	newContent := strings.Replace(string(orig), target, "", 1)

	if err := os.WriteFile(vuePath, []byte(newContent), 0o644); err != nil {
		t.Fatalf("writing mutated BundlesView.vue: %v", err)
	}
	defer func() {
		if err := os.WriteFile(vuePath, orig, 0o644); err != nil {
			t.Errorf("restoring BundlesView.vue: %v — WORKING TREE IS DIRTY", err)
		}
	}()

	code, out := runGate(t, "check-bundle-channel-kinds-sync.sh", root)
	if code == 0 {
		t.Fatalf("check-bundle-channel-kinds-sync.sh exited 0 with http_mirror removed from "+
			"the frontend picker while the backend package remains — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "http_mirror") {
		t.Fatalf("gate failed, but its output does not mention the expected defect "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestServeDispatchDriftGate_PlantedReverseCaseFires is the reverse-direction
// planted-violation proof for check-serve-dispatch-drift.sh (I15,
// served-mode-is-a-real-mode-01PMZ707 WP02, spec §5.2 deliverable 4). The
// shared plant() helper's append mode only supports appending at the END of
// a file, which for this gate's forward direction is fine (a new top-level
// func in bindings.go) but would leave server.go with a bare `case` clause
// outside any switch — syntactically foreign Go, sufficient for THIS gate
// (a pure grep, not a build) but a needlessly fragile plant when the real
// switch is one string-replace away. This does its own read-mutate-restore
// cycle, inserting the planted case INSIDE the dispatch switch, immediately
// before its `default:` arm, mirroring
// TestToolContainmentUnconditionalGate_PlantedConditionalWrapperFails and
// TestAuditStoreBeforeRetentionGate_PlantedStoreRemovalFails above.
//
// The case name (Zz_Injected) intentionally matches the forward-direction
// case's planted binding name in the table above — this test proves the
// REVERSE direction (a dispatch case with no Bindings method) independently
// of that one; the two never run with both plants live at once, so there is
// no real Zz_Injected binding for this case to (correctly) match against.
func TestServeDispatchDriftGate_PlantedReverseCaseFires(t *testing.T) {
	root := repoRoot(t)
	serverPath := filepath.Join(root, "core", "serve", "server.go")

	orig, err := os.ReadFile(serverPath)
	if err != nil {
		t.Fatalf("reading %s: %v", serverPath, err)
	}

	const target = "\tdefault:\n\t\t// FR-005: no fake success"
	if !strings.Contains(string(orig), target) {
		t.Fatalf("expected dispatch-switch default arm not found — server.go's dispatch switch "+
			"may have moved; update this test and the gate together:\n%q", target)
	}
	// A case with no Bindings method of the same name — the exact shape a
	// typo'd case string, or an orphaned served-only method whose binding
	// was since deleted, produces.
	mutated := "\tcase \"Zz_Injected\":\n\t\treturn nil, nil\n\n" + target
	newContent := strings.Replace(string(orig), target, mutated, 1)

	if err := os.WriteFile(serverPath, []byte(newContent), 0o644); err != nil {
		t.Fatalf("writing mutated server.go: %v", err)
	}
	defer func() {
		if err := os.WriteFile(serverPath, orig, 0o644); err != nil {
			t.Errorf("restoring server.go: %v — WORKING TREE IS DIRTY", err)
		}
	}()

	code, out := runGate(t, "check-serve-dispatch-drift.sh", root)
	if code == 0 {
		t.Fatalf("check-serve-dispatch-drift.sh exited 0 with a dispatch case (Zz_Injected) that "+
			"has no matching Bindings method and no reverse-allowlist entry — the gate cannot fail "+
			"on the reverse direction.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "Zz_Injected") {
		t.Fatalf("gate failed, but its output does not mention the planted case name "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
	if !strings.Contains(out, "REVERSE") {
		t.Fatalf("gate failed, but not on the REVERSE-direction check — the forward-direction "+
			"check may have coincidentally also failed, which would not prove this direction works:\n%s", out)
	}
}

// TestCSSTokensGate_SameVerdictFromAnyCWD covers the .mjs gate that started
// this sweep. It resolved `src` against process.cwd(), so under pr.yml
// (working-directory: repo root) it threw ENOENT on every run — an uncaught
// Node stack trace swallowed by `continue-on-error: true`. From frontend/ it
// worked. Same script, two answers, and CI only ever saw the broken one.
func TestCSSTokensGate_SameVerdictFromAnyCWD(t *testing.T) {
	// NOT t.Parallel() — same reason as
	// TestGates_VerdictIsIndependentOfWorkingDirectory: it reads a tree
	// that TestGates_PlantedViolationFires mutates.
	root := repoRoot(t)
	script := filepath.Join(root, "scripts", "ci", "check-css-tokens.mjs")

	run := func(dir string) (int, string) {
		cmd := exec.Command("node", script)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil {
			return 0, string(out)
		}
		var exitErr *exec.ExitError
		if ok := asExitError(err, &exitErr); ok {
			return exitErr.ExitCode(), string(out)
		}
		t.Fatalf("running check-css-tokens.mjs: %v (%s)", err, out)
		return -1, ""
	}

	fromRoot, outRoot := run(root)
	fromFrontend, outFrontend := run(filepath.Join(root, "frontend"))
	fromAway, outAway := run(t.TempDir())

	if fromRoot != fromFrontend || fromRoot != fromAway {
		t.Fatalf("check-css-tokens.mjs verdict depends on cwd: root=%d frontend=%d elsewhere=%d\n"+
			"root:\n%s\nfrontend:\n%s\nelsewhere:\n%s",
			fromRoot, fromFrontend, fromAway, outRoot, outFrontend, outAway)
	}

	// An ENOENT stack trace is not a verdict. If the gate dies this way again,
	// say so in the failure message rather than letting the exit code alone
	// stand in for a real result.
	if strings.Contains(outRoot, "ENOENT") {
		t.Fatalf("check-css-tokens.mjs crashed with ENOENT instead of reporting a verdict:\n%s", outRoot)
	}
}

// TestCSSTokensGate_PlantedDSLiteralsFire is the planted-violation proof for
// the DS v0.13.0 extension of check-css-tokens.mjs (space / type / radius
// token groups, retired serif). One probe file carries one violation per
// rule, each on its own line (the gate reports the first rule a line hits),
// plus an @font-face block and an allow-next-line pair that must NOT be
// reported. Asserts every rule name appears and the exemptions hold.
func TestCSSTokensGate_PlantedDSLiteralsFire(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "frontend", "src", "zz_gate_probe_ds_tokens.vue")
	content := strings.Join([]string{
		`<template>`,
		`  <div class="text-[11px]"></div>`,
		`  <div class="text-base"></div>`,
		`  <div class="rounded-[3px]"></div>`,
		`  <div class="p-[7px]"></div>`,
		`  <div class="gap-10"></div>`,
		`  <div class="tracking-[0.18em]"></div>`,
		`  <div class="font-serif"></div>`,
		`  <!-- css-tokens-allow-next-line: probe exemption -->`,
		`  <div class="pl-[88px] zz-allowed-next-line"></div>`,
		`</template>`,
		`<style>`,
		`@font-face { font-family: 'ZzProbeFace'; }`,
		`.a { font-size: 13px; }`,
		`.b { border-radius: 3px; }`,
		`.c { padding: 0.5rem 7px; }`,
		`</style>`,
		``,
	}, "\n")
	cleanup := plant(t, probe, content, "")
	defer cleanup()

	cmd := exec.Command("node", filepath.Join(root, "scripts", "ci", "check-css-tokens.mjs"))
	cmd.Dir = root
	outB, err := cmd.CombinedOutput()
	out := string(outB)
	if err == nil {
		t.Fatalf("check-css-tokens.mjs exited 0 with DS-literal violations planted:\n%s", out)
	}
	for _, rule := range []string{
		"arbitrary font size",
		"off-scale Tailwind font size",
		"arbitrary radius",
		"arbitrary spacing",
		"off-scale spacing step",
		"arbitrary letter-spacing",
		"retired serif register",
		"font-size literal",
		"border-radius literal",
		"spacing literal",
	} {
		if !strings.Contains(out, "zz_gate_probe_ds_tokens.vue") || !strings.Contains(out, rule) {
			t.Errorf("planted %q violation not reported by the gate:\n%s", rule, out)
		}
	}
	if strings.Contains(out, "zz-allowed-next-line") {
		t.Errorf("css-tokens-allow-next-line did not exempt the following line:\n%s", out)
	}
	if strings.Contains(out, "ZzProbeFace") {
		t.Errorf("font-family inside @font-face was reported as a font stack:\n%s", out)
	}
}

// TestCheckDeclaredOutputPorts_IgnoresPortsGenWrites is I16's true
// negative (approval-node-01PMZC12 UNIT-9, AC-11): a port written ONLY
// through ports_gen.go's generated ToPortValues() — which writes every
// declared port of a kind unconditionally, whether or not the real
// executor ever populates the field — must NOT be treated as evidence
// of a real writer. Without this the gate would land as a repo-wide
// false-positive generator, since ports_gen.go trivially "writes"
// every port that exists.
//
// Plants a fake write in ports_gen.go (excluded from the scan by
// filename) alongside a manifest declaring the SAME port with no real
// executor writer, and asserts the gate still reports it — proving the
// exclusion is load-bearing, not decorative. Not in the table above:
// it needs two coordinated plants (manifest + ports_gen.go), which the
// single-file plant() helper does not support.
func TestCheckDeclaredOutputPorts_IgnoresPortsGenWrites(t *testing.T) {
	root := repoRoot(t)

	manifestPath := filepath.Join(root, "core/agentgraph/nodes/manifests/zz_gate_probe_gen.yaml")
	manifestContent := "schema_version: \"1\"\nmanifest_version: \"1.0.0\"\nid: zz_gate_probe_gen\nextends: write\ndisplay_name: ZZ Gate Probe Gen\ndescription: \"I16 true-negative probe: a port written only via ports_gen.go must not count.\"\nexecutor: agentgraph.ExecZzGateProbeGen\ndispatch: graph\nports:\n  inputs:\n    - { name: in, type: any }\n  outputs:\n    - { name: zz_gate_probe_gen_port, type: any }\nbudget: none\n"
	cleanupManifest := plant(t, manifestPath, manifestContent, "")
	defer cleanupManifest()

	genPath := filepath.Join(root, "core/agentgraph/ports_gen.go")
	// Shaped exactly like a real ToPortValues assignment
	// (`pv["k"] = o.K`) so a naive grep for the write pattern would
	// count it — the whole point of excluding this file by name.
	genAppend := "\n// zzGateProbeGenGeneratedOnlyWrite exists ONLY to prove\n" +
		"// check-declared-output-ports.sh (I16) ignores ports_gen.go —\n" +
		"// see TestCheckDeclaredOutputPorts_IgnoresPortsGenWrites.\n" +
		"func zzGateProbeGenGeneratedOnlyWrite(pv PortValues) {\n" +
		"\tpv[\"zz_gate_probe_gen_port\"] = nil\n" +
		"}\n"
	cleanupGen := plant(t, genPath, "", genAppend)
	defer cleanupGen()

	code, out := runGate(t, "check-declared-output-ports.sh", root)
	if code == 0 {
		t.Fatalf("check-declared-output-ports.sh exited 0 — a port written only in ports_gen.go was accepted as having a real writer.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "zz_gate_probe_gen_port") {
		t.Fatalf("check-declared-output-ports.sh failed, but not for the planted port — output does not mention zz_gate_probe_gen_port.\noutput:\n%s", out)
	}
}

// TestNoUnwiredGates_StaleCheckIsPackageAware pins the fix for a
// false-positive class found on 2026-08-21 during v0.70.0 integration.
//
// The stale-entry check matched a BARE symbol name anywhere in the tree.
// The allowlist carries `core/credstore.WithCedarGate` — genuinely
// unwired, with a written justification. approval-node-01PMZC12 added an
// identically named `graphview.WithCedarGate` in a different package and
// wired it, and the gate declared the credstore entry stale, demanding
// deletion of a justification that was still true.
//
// That is the worst failure mode a gate of this kind has: it does not
// merely miss something, it actively instructs you to delete the record
// of a real gap. Deleting the line would have made credstore's unwired
// gate invisible to the very check that exists to track it.
//
// Both directions PLANT their own conditions. The first version of this
// test did not: Direction 1 leaned on `graphview.WithCedarGate` existing
// in the tree, and one commit later the N3 fix collapsed that duplicate
// option away. The same-named-symbol condition vanished, the test kept
// passing, and it passed against a deliberately package-BLIND gate too —
// verified. A proof that depends on unrelated production code is a proof
// with an expiry date nobody is watching (finding D1, review of PR #306).
func TestNoUnwiredGates_StaleCheckIsPackageAware(t *testing.T) {
	root := repoRoot(t)
	const gate = "check-no-unwired-gates.sh"

	// Direction 1 (the false positive): a DIFFERENT package declares a
	// symbol with the same name as an allowlisted entry, and calls it for
	// real. That must not mark the credstore entry stale.
	decoy := filepath.Join(root, "core/rpc/zz_decoy_withcedargate.go")
	decoyContent := "package rpc\n\n" +
		"// zzDecoyStore mimics an unrelated package that happens to declare a\n" +
		"// symbol named WithCedarGate — exactly the shape that produced the\n" +
		"// false positive. It is called below, so a package-blind stale check\n" +
		"// sees \"WithCedarGate( has a real call site\" and wrongly fires.\n" +
		"type zzDecoyStore struct{ gate any }\n\n" +
		"type zzDecoyOption func(*zzDecoyStore)\n\n" +
		"func WithCedarGate(g any) zzDecoyOption { return func(s *zzDecoyStore) { s.gate = g } }\n\n" +
		"func zzDecoyUse() zzDecoyOption { return WithCedarGate(nil) }\n"
	cleanupDecoy := plant(t, decoy, decoyContent, "")

	code, out := runGate(t, gate, root)
	cleanupDecoy()
	if code != 0 {
		t.Fatalf("gate marked core/credstore.WithCedarGate stale because ANOTHER package "+
			"declares and calls a symbol of the same name — that is the false positive this "+
			"fix exists to prevent (exit %d).\n%s", code, out)
	}

	// Direction 2 (the true positive the fix must not trade away): a real
	// caller inside the entry's OWN package. The entry IS stale and the
	// gate must say so.
	probe := filepath.Join(root, "core/credstore/zz_stale_probe.go")
	content := "package credstore\n\n" +
		"import \"github.com/kameas-ai/kenaz-harness/core/policy/cedar\"\n\n" +
		"func zzStaleProbeUsesGate(g cedar.Gate) StoreOption { return WithCedarGate(g, nil) }\n"
	cleanup := plant(t, probe, content, "")
	defer cleanup()

	code, out = runGate(t, gate, root)
	if code == 0 {
		t.Fatalf("gate passed with a real in-package caller of an allowlisted symbol — the stale check cannot fail.\n%s", out)
	}
	if !strings.Contains(out, "STALE") || !strings.Contains(out, "credstore.WithCedarGate") {
		t.Fatalf("gate failed, but not with the STALE diagnosis for credstore.WithCedarGate:\n%s", out)
	}
}

// TestNoCredentialInUI_BenignFieldsDoNotTrip is the false-positive-repair
// proof for check-no-credential-in-ui.sh (2026-08-25 review). The field
// regex used to anchor only at the start of the compound identifier, so
// any field name ENDING in one of the trigger words fired — including
// three shapes that carry no secret bytes at all:
//
//   - `hasSecret: boolean` — a presence flag; the boolean says whether a
//     secret exists, it does not hold one.
//   - `modelValue: string` — the standard Vue v-model prop name.
//   - `defaultValue: string` — a generic default, not a credential.
//
// Each is planted on its own otherwise-unremarkable Auth-suffixed type
// (which the gate's type-name half unambiguously selects) so a failure
// here can only be attributed to the field regex, not to the type not
// being scanned in the first place.
func TestNoCredentialInUI_BenignFieldsDoNotTrip(t *testing.T) {
	root := repoRoot(t)
	const gate = "check-no-credential-in-ui.sh"

	cases := []struct {
		name    string
		file    string
		content string
	}{
		{
			name:    "has-prefix-boolean",
			file:    "frontend/src/zz_gate_probe_has.ts",
			content: "export interface ZzGateProbeHasAuth {\n  hasSecret: boolean;\n}\n",
		},
		{
			name:    "vue-model-value",
			file:    "frontend/src/zz_gate_probe_modelvalue.ts",
			content: "export interface ZzGateProbeModelValueAuth {\n  modelValue: string;\n}\n",
		},
		{
			name:    "default-value",
			file:    "frontend/src/zz_gate_probe_defaultvalue.ts",
			content: "export interface ZzGateProbeDefaultValueAuth {\n  defaultValue: string;\n}\n",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			full := filepath.Join(root, tc.file)
			cleanup := plant(t, full, tc.content, "")
			defer cleanup()

			code, out := runGate(t, gate, root)
			if code != 0 {
				t.Fatalf("%s rejected a benign field (%s) that carries no secret bytes — "+
					"the gate is still over-broad.\noutput:\n%s", gate, tc.file, out)
			}
		})
	}
}

// TestNilOptionalDepsGate_PlantedUnwiredFieldFires is the
// planted-violation proof for check-nil-optional-deps.sh
// (scripts/ci/cmd/checknilopts) — the nil-optional-dependency gate
// three missions specced (model-scheduled-jobs-01PMSJ01 §7 G-1,
// model-settings-reach-the-model-01PMZ101 §7 G-2,
// fleet-enforcement-truth-01PMZ505 §7 G-1) and none built, per
// docs/unwired-ledger.md's 2026-08-20 entry.
//
// OVERLAY, NOT read-mutate-restore — same reasoning as
// TestStructuredOutputRowParityGate_PlantedEncoderDropFires above (PR
// #323's review, reproduced against core/llm/gemini/wire.go under
// `-timeout 1s`): a bare os.WriteFile + defer restore is not
// kill-safe, and checknilopts's own Overlay mechanism
// (golang.org/x/tools/go/packages's native Overlay field, fed through
// checknilopts's NIL_OPTIONAL_DEPS_OVERLAY env var — see that
// package's loadOverlay) makes the real file un-writable-to in the
// first place: the mutated content lives only in a t.TempDir() scratch
// file, and packages.Load substitutes it in-memory at type-check time.
// A kill at any point in this test leaves core/rpc/views/scheduledchat/
// impl.go exactly as git has it.
//
// The plant adds a new Config field (ZzGateProbe) with the same
// doc-comment trigger idiom Dispatcher already carries two lines above
// it ("nil causes …"), backed by a freshly declared interface type, and
// never assigns it anywhere — exactly SJ01 §7 G-1's own planted-
// violation design ("add a Config field ZzGateProbe ZzProbeDispatcher
// … with no assignment anywhere; assert the gate exits non-zero").
//
// A second subtest plants the inverse (Z505 §7 G-1's explicit ask: "a
// gate that fires on everything is as useless as one that fires on
// nothing") — the same field, but with an in-file composite-literal
// assignment — and asserts the gate stays clean.
//
// Two more subtests were added in the PR #332 second review round to
// close the hole the reviewer found in clause 3 (markAssignments'
// plain-assignment scan, checknilopts/main.go): a setter's own body —
// `func (e *Engine) SetDispatcher(d ChatRunDispatcher) { e.dispatch = d
// }` — used to mark the field assigned the instant the method was
// DECLARED, regardless of whether anything ever CALLED it, because
// clause 3 walked every AssignStmt with no notion of which function it
// sat inside and `d` (a parameter) is not a bare `nil`. The reviewer
// proved this with a planted field whose setter has zero call sites and
// is still reported "wired". "setter-defined-but-never-called-still-
// fires" is that exact proof, committed: it plants a SetZzGateProbe
// method that assigns the field from its own parameter and calls it
// nowhere, and asserts the gate still fires. Its companion,
// "setter-called-with-real-value-still-wires", plants the same setter
// PLUS a real call site with a genuinely non-nil argument, and asserts
// the gate stays clean — proving the fix didn't just make clause 3
// unconditionally reject setter bodies (that would fail this subtest
// too, since nothing else in the plant would supply the wiring
// evidence).
//
// A fifth subtest, "nested-closure-setter-still-fires", was added in the
// PR #332 FOURTH review round to close the round-2 fix's own escape
// hatch: assignVisitor.Visit's *ast.FuncLit case reset self to nil for
// ANY closure, so wrapping the exact same never-called-setter
// assignment in a nested closure (`helper := func() { c.Field = d };
// helper()`, still zero call sites for the enclosing setter) defeated
// the clause-3 exception one syntactic layer down — reproduced as
// "scanned 61: 54 wired ... clean" against the round-2/3 binary. See
// the *ast.FuncLit case's doc comment in checknilopts/main.go for the
// fix (thread self through closure boundaries instead of resetting it)
// and why it leaves the WithSessionHookRunner functional-option idiom
// (core/session/manager.go:185-192, a plain non-method function) exactly
// as before.
// TestNilOptionalDepsGate_KeyStableUnderLineShift is checknilopts's own
// Finding #92 (CI-gate-hardening, 2026-09-14) regression proof, the i18
// sibling of TestConfigNilCoverageGate_KeyStableUnderLineShift below —
// same rationale, different target file. i18-nil-optional-deps.txt's
// own header cites core/agentgraph/executor.go's Env.AttachmentRegistry
// entry as a LIVE historical instance of the exact failure this proof
// guards against: its line moved 235->250 during the release/v0.78.0
// integration sweep with nothing about the finding changing, back when
// this allowlist was still file:line-keyed.
func TestNilOptionalDepsGate_KeyStableUnderLineShift(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "agentgraph", "executor.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}
	if !strings.Contains(string(orig), "AttachmentRegistry") {
		t.Fatalf("core/agentgraph/executor.go no longer mentions AttachmentRegistry — this test's " +
			"premise (a real, currently-allowlisted i18 violation living in this file) no longer " +
			"holds; update the test or the allowlist together")
	}

	var shiftLines strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&shiftLines, "// ZZ_LINE_SHIFT_PROBE %d — Finding #92 regression proof, never written to disk\n", i)
	}
	mutated := shiftLines.String() + string(orig)

	scratch := t.TempDir()
	scratchImpl := filepath.Join(scratch, "executor_zz_line_shift_probe.go")
	if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing scratch shifted executor.go: %v", err)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	code, out := runGateEnv(t, "check-nil-optional-deps.sh", root, map[string]string{
		"NIL_OPTIONAL_DEPS_OVERLAY": overlayPath,
	})
	if code != 0 {
		t.Fatalf("check-nil-optional-deps.sh exited %d after a 40-line shift ABOVE a real, "+
			"already-allowlisted entry (Env.AttachmentRegistry) — this is exactly the Finding #92 "+
			"self-invalidation failure mode.\noutput:\n%s", code, out)
	}
	if !strings.Contains(out, "clean") {
		t.Fatalf("check-nil-optional-deps.sh exited 0 but did not print \"clean\":\n%s", out)
	}
	if strings.Contains(out, "FAIL") {
		t.Fatalf("check-nil-optional-deps.sh printed FAIL despite exiting 0:\n%s", out)
	}
}

func TestNilOptionalDepsGate_PlantedUnwiredFieldFires(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "rpc", "views", "scheduledchat", "impl.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}

	const anchor = "\tStore scheduler.ScheduledChatStore\n"
	if !strings.Contains(string(orig), anchor) {
		t.Fatalf("expected Config.Store field line not found in impl.go — the struct shape may "+
			"have moved; update this test and the gate together:\n%q", anchor)
	}

	const probeField = "\t// ZzGateProbe is a planted probe field for\n" +
		"\t// TestNilOptionalDepsGate_PlantedUnwiredFieldFires. nil causes this\n" +
		"\t// test to exist — deliberately never assigned anywhere, to prove\n" +
		"\t// check-nil-optional-deps.sh can fail. Overlay-only; never written\n" +
		"\t// to the real file.\n" +
		"\tZzGateProbe ZzGateProbeDispatcher\n"
	const probeType = "\n// ZzGateProbeDispatcher is a planted probe type — see Config.ZzGateProbe.\n" +
		"type ZzGateProbeDispatcher interface {\n\tZzGateProbe()\n}\n"

	buildOverlay := func(t *testing.T, extraSuffix string) string {
		t.Helper()
		mutated := strings.Replace(string(orig), anchor, anchor+probeField, 1) + probeType + extraSuffix

		scratch := t.TempDir()
		scratchImpl := filepath.Join(scratch, "impl_zz_gate_probe.go")
		if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
			t.Fatalf("writing scratch mutated impl.go: %v", err)
		}
		overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
		overlayJSON, err := json.Marshal(overlay)
		if err != nil {
			t.Fatalf("marshalling overlay: %v", err)
		}
		overlayPath := filepath.Join(scratch, "overlay.json")
		if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
			t.Fatalf("writing overlay.json: %v", err)
		}
		return overlayPath
	}

	t.Run("unassigned-field-fires", func(t *testing.T) {
		// No defer/restore anywhere in this test: implPath is never
		// written. A kill at any point leaves nothing but an
		// OS-cleaned scratch dir.
		overlayPath := buildOverlay(t, "")
		code, out := runGateEnv(t, "check-nil-optional-deps.sh", root, map[string]string{
			"NIL_OPTIONAL_DEPS_OVERLAY": overlayPath,
		})
		if code == 0 {
			t.Fatalf("check-nil-optional-deps.sh exited 0 with a planted, documented-optional "+
				"interface field (ZzGateProbe) that is never assigned anywhere — the gate cannot "+
				"fail.\noutput:\n%s", out)
		}
		if !strings.Contains(out, "ZzGateProbe") {
			t.Fatalf("gate failed, but its output does not mention ZzGateProbe "+
				"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
		}
	})

	t.Run("assigned-field-does-not-fire", func(t *testing.T) {
		const wiring = "\ntype zzGateProbeImpl struct{}\n\n" +
			"func (zzGateProbeImpl) ZzGateProbe() {}\n\n" +
			"var zzGateProbeWired = Config{ZzGateProbe: zzGateProbeImpl{}}\n"
		overlayPath := buildOverlay(t, wiring)
		code, out := runGateEnv(t, "check-nil-optional-deps.sh", root, map[string]string{
			"NIL_OPTIONAL_DEPS_OVERLAY": overlayPath,
		})
		if code != 0 {
			t.Fatalf("check-nil-optional-deps.sh flagged ZzGateProbe even though this variant "+
				"assigns it a non-nil value in a production composite literal — the gate fires on "+
				"everything, not just the real defect class.\noutput:\n%s", out)
		}
	})

	// setter-defined-but-never-called-still-fires is the PR #332 second
	// review round's planted-violation proof for the clause-3 hole: a
	// Set*-named method whose body assigns the field from its own
	// parameter — `func (c *Config) SetZzGateProbe(d ZzGateProbeDispatcher)
	// { c.ZzGateProbe = d }` — with NO call site anywhere in the plant.
	// Before the fix, clause 3 (markAssignments' plain-assignment scan)
	// walked every *ast.AssignStmt with no notion of which function it
	// sat inside, saw `c.ZzGateProbe = d`, and marked the field assigned
	// because `d` is a parameter, not a literal `nil` — regardless of
	// whether SetZzGateProbe is ever invoked. Reproduces
	// core/scheduler/chat_cron_engine.go:150's SetDispatcher shape
	// exactly. Must still fail after the fix.
	t.Run("setter-defined-but-never-called-still-fires", func(t *testing.T) {
		const setterNeverCalled = "\nfunc (c *Config) SetZzGateProbe(d ZzGateProbeDispatcher) {\n" +
			"\tc.ZzGateProbe = d\n" +
			"}\n"
		overlayPath := buildOverlay(t, setterNeverCalled)
		code, out := runGateEnv(t, "check-nil-optional-deps.sh", root, map[string]string{
			"NIL_OPTIONAL_DEPS_OVERLAY": overlayPath,
		})
		if code == 0 {
			t.Fatalf("check-nil-optional-deps.sh exited 0 with ZzGateProbe wired ONLY by a "+
				"SetZzGateProbe method whose own body assigns the field from its parameter — the "+
				"method is never CALLED anywhere in the plant, so this is not production wiring. "+
				"A setter that merely exists must not count as a setter that was invoked.\noutput:\n%s", out)
		}
		if !strings.Contains(out, "ZzGateProbe") {
			t.Fatalf("gate failed, but its output does not mention ZzGateProbe "+
				"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
		}
	})

	// setter-called-with-real-value-still-wires is the companion true-
	// negative: the identical SetZzGateProbe method, but this time
	// called once at package scope with a genuinely non-nil argument.
	// Confirms the clause-3 fix didn't just make setter bodies
	// unconditionally inert — a setter that IS actually invoked with a
	// real value must still be detected, via clause 2 (the Set*/With*
	// call-site scan), which is untouched by this fix and independently
	// verifies the call argument.
	t.Run("setter-called-with-real-value-still-wires", func(t *testing.T) {
		const setterCalledWithReal = "\nfunc (c *Config) SetZzGateProbe(d ZzGateProbeDispatcher) {\n" +
			"\tc.ZzGateProbe = d\n" +
			"}\n\n" +
			"type zzGateProbeSetterImpl struct{}\n\n" +
			"func (zzGateProbeSetterImpl) ZzGateProbe() {}\n\n" +
			"var zzGateProbeSetterWired = func() *Config {\n" +
			"\tc := &Config{}\n" +
			"\tc.SetZzGateProbe(zzGateProbeSetterImpl{})\n" +
			"\treturn c\n" +
			"}()\n"
		overlayPath := buildOverlay(t, setterCalledWithReal)
		code, out := runGateEnv(t, "check-nil-optional-deps.sh", root, map[string]string{
			"NIL_OPTIONAL_DEPS_OVERLAY": overlayPath,
		})
		if code != 0 {
			t.Fatalf("check-nil-optional-deps.sh flagged ZzGateProbe even though "+
				"SetZzGateProbe is called at package scope with a genuinely non-nil "+
				"zzGateProbeSetterImpl{} — the clause-3 fix over-corrected and now rejects real "+
				"setter-based wiring, not just the uncalled-setter defect class.\noutput:\n%s", out)
		}
	})

	// nested-closure-setter-still-fires is round 4's planted-violation
	// proof, added after a reviewer showed the round-2 fix above (the
	// clause-3 exception) was escapable by one syntactic layer:
	// assignVisitor.Visit's *ast.FuncLit case used to reset self to nil
	// unconditionally for ANY closure, so moving the exact same
	// never-called-setter assignment one layer down into a nested
	// closure defeated the exception's own guard
	// (`v.self != nil && v.self.owner == named.Obj()`) — self was
	// already nil by the time the walk reached the assignment, so the
	// guard never had a chance to engage:
	//
	//	func (c *Config) SetZzGateProbeNested(d ZzGateProbeNestedDispatcher) {
	//		helper := func() {
	//			c.ZzGateProbeNested = d
	//		}
	//		helper()
	//	}
	//
	// With ZERO call sites for SetZzGateProbeNested anywhere in the
	// plant, this reproduced as "scanned 61: 54 wired ... clean" against
	// the pre-fix binary (verified by hand against the round-2 binary
	// before this subtest was written). Fixed by threading self through
	// *ast.FuncLit boundaries unchanged instead of resetting it — see
	// the *ast.FuncLit case's doc comment in main.go for why this does
	// not reopen the WithSessionHookRunner functional-option idiom
	// (core/session/manager.go:185-192) — that idiom's continued
	// wiring is covered by the tree-wide gate run itself (no overlay,
	// no plant needed): session.Manager.hooks is one of the 53 fields
	// this gate already reports wired against the real tree, before and
	// after this fix.
	t.Run("nested-closure-setter-still-fires", func(t *testing.T) {
		const nestedField = "\t// ZzGateProbeNested is a planted probe field for the round-4\n" +
			"\t// nested-closure escape reproduction. nil causes this test to\n" +
			"\t// exist — deliberately never assigned anywhere, to prove\n" +
			"\t// check-nil-optional-deps.sh can see through a nested closure.\n" +
			"\t// Overlay-only; never written to the real file.\n" +
			"\tZzGateProbeNested ZzGateProbeNestedDispatcher\n"
		const nestedType = "\n// ZzGateProbeNestedDispatcher is a planted probe type — see " +
			"Config.ZzGateProbeNested.\ntype ZzGateProbeNestedDispatcher interface {\n" +
			"\tZzGateProbeNested()\n}\n"
		const nestedSetterNeverCalled = "\nfunc (c *Config) SetZzGateProbeNested(d ZzGateProbeNestedDispatcher) {\n" +
			"\thelper := func() {\n" +
			"\t\tc.ZzGateProbeNested = d\n" +
			"\t}\n" +
			"\thelper()\n" +
			"}\n"

		mutated := strings.Replace(string(orig), anchor, anchor+nestedField, 1) + nestedType + nestedSetterNeverCalled

		scratch := t.TempDir()
		scratchImpl := filepath.Join(scratch, "impl_zz_gate_probe_nested.go")
		if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
			t.Fatalf("writing scratch mutated impl.go: %v", err)
		}
		overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
		overlayJSON, err := json.Marshal(overlay)
		if err != nil {
			t.Fatalf("marshalling overlay: %v", err)
		}
		overlayPath := filepath.Join(scratch, "overlay.json")
		if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
			t.Fatalf("writing overlay.json: %v", err)
		}

		code, out := runGateEnv(t, "check-nil-optional-deps.sh", root, map[string]string{
			"NIL_OPTIONAL_DEPS_OVERLAY": overlayPath,
		})
		if code == 0 {
			t.Fatalf("check-nil-optional-deps.sh exited 0 with ZzGateProbeNested wired ONLY by a "+
				"nested closure inside SetZzGateProbeNested's own body — the closure is one "+
				"syntactic layer removed from the setter, but SetZzGateProbeNested itself is never "+
				"CALLED anywhere in the plant, so this is not production wiring by the same logic "+
				"as the outer-scope setter-defined-but-never-called-still-fires case above.\n"+
				"output:\n%s", out)
		}
		if !strings.Contains(out, "ZzGateProbeNested") {
			t.Fatalf("gate failed, but its output does not mention ZzGateProbeNested "+
				"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
		}
	})
}

// TestHookEventFireSitesGate_PlantedDeadEnclosingFunctionFires is the
// planted-violation proof for check-hook-event-fire-sites.sh's one-hop
// reachability widening (ledger #46 close-out, CLAUDE.md's gate-extension
// rule: "if a find represents a class the existing gates cannot see,
// extend a gate in the same commit, with a planted-violation proof").
//
// Named class: an emit site that is textually present but sits inside a
// function with ZERO non-test callers — precisely the shape that let this
// gate certify pre_send as firing while its only call site
// (a.hooks.RunPreSend, core/rpc/views/llm/impl.go:638) lived inside
// (a *API).buildMessages, a method dead since commit f0b17126
// (2026-04-27). The plant reproduces that shape from scratch rather than
// touching the real pre_send/buildMessages code (which this PR already
// corrected): a brand-new event is registered end to end — a Go
// hooks.AllEvents entry, a matching FIRING_HOOK_EVENTS/ALL_HOOK_EVENTS
// pair in the frontend — with its ONLY fire site inside a function that
// has no caller anywhere in core/. The shared plant() helper only
// supports one append per file (or two, via the table's file/file2
// slots), and this violation is inherently three-file (a new Go source
// file under core/hooks/ carrying both the event constant and the dead
// fire site, plus an append to hooks.ts), so this is a standalone test
// rather than a cases-table entry, mirroring
// TestBundleChannelKindsSyncGate_PlantedDriftFires above.
//
// The new Go file's fire site and AllEvents registration deliberately do
// NOT live in core/hooks/hooks.go — the gate excludes exactly that one
// file from its fire-site scan (by design: hooks.go is where Run*/Fire*
// are DECLARED, not called), and a same-package sibling file proves the
// one-hop check is scanning by caller-count, not by file identity.
func TestHookEventFireSitesGate_PlantedDeadEnclosingFunctionFires(t *testing.T) {
	root := repoRoot(t)
	const gate = "check-hook-event-fire-sites.sh"

	goPath := filepath.Join(root, "core", "hooks", "zz_gate_probe_deadfire.go")
	goContent := `package hooks

// zz_gate_probe_deadfire.go — planted by
// TestHookEventFireSitesGate_PlantedDeadEnclosingFunctionFires. Registers
// a fake event and gives it exactly one fire site, inside a function
// with zero non-test callers anywhere in core/ — the pre_send/
// buildMessages defect class, reproduced from scratch.

const EventZzGateProbe = "zz_gate_probe"

func zzGateProbeRegisterEvent() {
	AllEvents = append(AllEvents, EventZzGateProbe)
}

// zzGateProbeDeadFireSite has a real Fire call naming the event's own
// constant (satisfies the OLD, textual-only leg-a regex) but is never
// called from anywhere outside this file and _test.go files.
func zzGateProbeDeadFireSite(r *Runner) {
	_, _ = r.Fire(nil, EventZzGateProbe, nil)
}
`

	tsPath := filepath.Join(root, "frontend", "src", "lib", "hooks.ts")
	// A second, later declaration of FIRING_HOOK_EVENTS / ALL_HOOK_EVENTS.
	// The gate's extract_ts_array scans the WHOLE file for every
	// occurrence of "export const <NAME> = [ ... ] as const;" independent
	// of how many times it appears, so this second block's one entry is
	// unioned in alongside the real lists without disturbing them — no
	// need to touch (or duplicate) the real declarations to add one fake
	// event. This is not valid TypeScript (duplicate top-level const), but
	// the gate never runs tsc — it greps — and the plant is removed before
	// any test that does compile the frontend runs.
	tsAppend := "\n" +
		"export const FIRING_HOOK_EVENTS = [\n" +
		"  'zz_gate_probe',\n" +
		"] as const;\n" +
		"\n" +
		"export const ALL_HOOK_EVENTS = [\n" +
		"  'zz_gate_probe',\n" +
		"] as const;\n"

	cleanupGo := plant(t, goPath, goContent, "")
	defer cleanupGo()
	cleanupTs := plant(t, tsPath, "", tsAppend)
	defer cleanupTs()

	code, out := runGate(t, gate, root)
	if code == 0 {
		t.Fatalf("%s exited 0 with an emit site planted inside a function with zero "+
			"non-test callers — the gate cannot see this violation class.\noutput:\n%s", gate, out)
	}
	if !strings.Contains(out, "zz_gate_probe") || !strings.Contains(out, "one-hop") {
		t.Fatalf("%s failed, but its output does not name the planted event and the "+
			"one-hop diagnosis — it may be failing for an unrelated reason.\noutput:\n%s", gate, out)
	}
}

// plantSleepManifestFingerprintDrift mutates the REAL, committed
// core/agentgraph/nodes/manifests/sleep.yaml — adding a new, harmless
// attr to its `attrs:` block without touching its `manifest_version:`
// field — and returns a restore func. sleep.yaml was picked because it
// is a small, self-contained, extends:-tool leaf manifest with no ports
// and no other gate's fixtures pinned to its exact shape (unlike
// read_file.yaml, ask.yaml, etc., which several other gates' cases in
// this file reference by name).
//
// check-codegen.sh's ManifestFingerprint is computed over {kind, budget,
// ports, attrs} (core/agentgraph/nodes/cmd/gen/main.go's
// computeGenFingerprint) — NOT display_name/description — so a
// description-only edit would not move the fingerprint at all. Adding a
// real attr is the minimal edit that both (a) changes the fingerprint
// and (b) cannot itself alter Sleep's runtime behavior (nothing reads
// `zz_gate_probe` — the tool only consumes `seconds`), the same
// non-invasive-plant discipline the table above uses for existing
// production files.
//
// This is the crash-safety-hazardous class already documented at this
// file's TestStructuredOutputRowParityGate_PlantedEncoderDropFires
// block comment ("TWO more mutate real agentgraph paths through the
// JOURNALED plant() helper... but still NOT overlay-safe"): the shared
// journal covers sleep.yaml itself (this function uses journalPlant/
// journalClear directly, mirroring plant()'s own append branch, since
// the edit is a mid-file insertion the shared plant() helper's
// append-or-create contract cannot express), but NOT the three
// *_gen.go files check-codegen.sh's own internal `go generate` call
// mutates as a side effect of running the gate. Both callers below
// close that gap the same way: `defer` a second `go generate
// ./core/agentgraph/...` AFTER (LIFO: registered before, so it runs
// after) the manifest restore, so the generated files are regenerated
// from the ORIGINAL manifest before the test returns. A kill between
// the gate's internal generate and that final regenerate would leave
// the *_gen.go files drifted with no journal entry — a real residual
// hazard, accepted here on the same terms as the five pre-existing
// unconverted cases the block comment already lists, not a new class.
func plantSleepManifestFingerprintDrift(t *testing.T, root string) func() {
	t.Helper()
	manifestPath := filepath.Join(root, "core/agentgraph/nodes/manifests/sleep.yaml")
	orig, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("reading %s: %v", manifestPath, err)
	}
	const marker = "attrs:\n  seconds:"
	const inserted = "attrs:\n" +
		"  zz_gate_probe:\n" +
		"    type: string\n" +
		"    description: \"gate-probe: planted by gates_can_fail_test.go to change Sleep's fingerprint without bumping manifest_version — never a real attr.\"\n" +
		"  seconds:"
	if !strings.Contains(string(orig), marker) {
		t.Fatalf("sleep.yaml no longer contains %q — this plant needs updating to match its current shape", marker)
	}
	mutated := strings.Replace(string(orig), marker, inserted, 1)
	journalPlant(plantRecord{Path: manifestPath, Orig: string(orig), Existed: true, Planted: mutated})
	if err := os.WriteFile(manifestPath, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing %s: %v", manifestPath, err)
	}
	return func() {
		if err := os.WriteFile(manifestPath, orig, 0o644); err != nil {
			t.Errorf("restoring %s: %v — WORKING TREE IS DIRTY", manifestPath, err)
		}
		journalClear(manifestPath)
	}
}

// regenerateAgentgraphCodegen runs `go generate ./core/agentgraph/...`
// against whatever core/agentgraph/nodes/manifests/ currently holds. The
// two tests below defer this AFTER (meaning: registered before, so it
// executes after per Go's LIFO defer order) their manifest restore, so
// the three committed *_gen.go files check-codegen.sh's own internal
// `go generate` mutated as a side effect of running the gate get
// regenerated back to what the UNPLANTED manifest produces — restoring
// `git status --porcelain` to clean.
func regenerateAgentgraphCodegen(t *testing.T, root string) {
	t.Helper()
	cmd := exec.Command("go", "generate", "./core/agentgraph/...")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("post-test 'go generate ./core/agentgraph/...' to restore the working tree failed: %v\noutput:\n%s", err, out)
	}
}

// TestCodegenGate_PlantedManifestDriftFires is check-codegen.sh's
// planted-violation proof (finding #48). The violation class: a
// manifest under core/agentgraph/nodes/manifests/ changed without the
// regenerated *_gen.go files being committed alongside it. check-
// codegen.sh's own `git diff --exit-code` is against the INDEX (not
// HEAD~1), so the plant just needs to change what `go generate` outputs
// relative to what is currently committed — it does not need to touch
// git history.
func TestCodegenGate_PlantedManifestDriftFires(t *testing.T) {
	root := repoRoot(t)
	cleanup := plantSleepManifestFingerprintDrift(t, root)
	defer regenerateAgentgraphCodegen(t, root)
	defer cleanup()

	code, out := runGate(t, "check-codegen.sh", root)
	if code == 0 {
		t.Fatalf("check-codegen.sh exited 0 with a manifest attr planted but the regenerated "+
			"*_gen.go files never committed — the gate cannot see codegen drift.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "DRIFT DETECTED") || !strings.Contains(out, "zz_gate_probe") {
		t.Fatalf("check-codegen.sh failed, but its output does not both diagnose DRIFT and name "+
			"the planted zz_gate_probe attr — it may be failing for an unrelated reason.\noutput:\n%s", out)
	}
}

// TestManifestVersionBumpGate_PlantedFingerprintDriftFires is
// check-manifest-version-bump.sh's planted-violation proof (finding
// #48). Same plant as the codegen case above (they are the same
// underlying defect class viewed from two different gates), but this
// gate's comparison is against HEAD~1 via `git show`, not the index —
// confirmed before writing this test that Sleep's fingerprint AND
// version are byte-identical at HEAD and HEAD~1 (`git show
// HEAD~1:core/agentgraph/manifest_versions_gen.go` vs the committed
// file), so the plant's fingerprint change is real drift relative to
// BOTH comparison points, not an artifact of whichever commit the
// worktree happened to branch from.
func TestManifestVersionBumpGate_PlantedFingerprintDriftFires(t *testing.T) {
	root := repoRoot(t)
	cleanup := plantSleepManifestFingerprintDrift(t, root)
	defer regenerateAgentgraphCodegen(t, root)
	defer cleanup()

	code, out := runGate(t, "check-manifest-version-bump.sh", root)
	if code == 0 {
		t.Fatalf("check-manifest-version-bump.sh exited 0 with Sleep's fingerprint changed and "+
			"manifest_version left at 2.0.0 — the gate cannot see an unbumped version.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "Sleep: fingerprint changed") {
		t.Fatalf("check-manifest-version-bump.sh failed, but its output does not name Sleep's "+
			"unbumped fingerprint change — it may be failing for an unrelated reason.\noutput:\n%s", out)
	}
}

// TestReleaseIntegrityGate_PlantedMissingReleaseFires is
// check-release-integrity.sh's planted-violation proof (finding #48).
// The gate shells out to `gh api` for two data sources (every vX.Y.Z
// tag, and every GitHub Release with its draft/asset-count) and
// reconciles them; a real end-to-end run needs REPO set to a real repo
// and network access to api.github.com, neither of which this test
// suite may assume (P-8: no real network calls from a planted-violation
// proof). Instead this fakes `gh` itself: a throwaway script placed
// first on PATH that recognises exactly the two `gh api` calls this
// gate's happy path needs (git/refs/tags and /releases) and returns
// canned data with one tag (v77.7.7) that has NO release at all — the
// simplest of the three violation shapes the gate's own header
// documents (no Release / a draft Release / a Release with zero
// assets).
//
// Every OTHER `gh api` call this gate makes (the tag's ref/sha/date
// lookups, the release-workflow-runs lookup) is left unimplemented by
// the fake — deliberately. The gate's own script already treats each of
// those as best-effort (stderr discarded, falling back to an empty
// string on failure), and an empty/failed
// response for the date lookups makes `age_min` fall through to its
// 999999-minute default, which is what pushes v77.7.7 past
// GRACE_MINUTES without this test needing to fake a plausible tag
// timestamp at all.
func TestReleaseIntegrityGate_PlantedMissingReleaseFires(t *testing.T) {
	root := repoRoot(t)

	binDir := t.TempDir()
	fakeGh := filepath.Join(binDir, "gh")
	fakeGhScript := "#!/usr/bin/env bash\n" +
		"# Fake gh for TestReleaseIntegrityGate_PlantedMissingReleaseFires.\n" +
		"# $1=api $2=<path>; every other gh subcommand/path this gate calls\n" +
		"# is intentionally left to fail (exit 1, empty stdout) — the real\n" +
		"# script treats those failures as best-effort and tolerates them.\n" +
		"if [[ \"$1\" == \"api\" ]]; then\n" +
		"  case \"$2\" in\n" +
		"    repos/*/git/refs/tags)\n" +
		"      printf 'refs/tags/v77.7.6\\nrefs/tags/v77.7.7\\n'\n" +
		"      exit 0\n" +
		"      ;;\n" +
		"    repos/*/releases*)\n" +
		"      # v77.7.6: published, 1 asset (healthy — must NOT be reported).\n" +
		"      # v77.7.7: intentionally absent — no release row at all.\n" +
		"      printf 'v77.7.6\\tfalse\\t1\\n'\n" +
		"      exit 0\n" +
		"      ;;\n" +
		"  esac\n" +
		"fi\n" +
		"exit 1\n"
	if err := os.WriteFile(fakeGh, []byte(fakeGhScript), 0o755); err != nil {
		t.Fatalf("writing fake gh: %v", err)
	}

	code, out := runGateEnv(t, "check-release-integrity.sh", root, map[string]string{
		"PATH": binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"REPO": "zzgateprobe/fake-repo",
	})
	if code == 0 {
		t.Fatalf("check-release-integrity.sh exited 0 with a tag (v77.7.7) that has no GitHub "+
			"Release at all — the gate cannot see an unreleased tag.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "v77.7.7") || !strings.Contains(out, "no GitHub Release exists for this tag") {
		t.Fatalf("check-release-integrity.sh failed, but its output does not name the planted "+
			"tag v77.7.7 and diagnose a missing release — it may be failing for an unrelated "+
			"reason (e.g. a real-network REPO/gh failure this fake was supposed to prevent).\noutput:\n%s", out)
	}
	// v77.7.6 (the healthy control tag) must NOT be reported as a gap —
	// otherwise this "proof" would pass even if the gate flags EVERY tag
	// unconditionally, which is exactly the false-positive-shaped
	// non-proof CLAUDE.md's finding #59 warns about.
	if strings.Contains(out, "v77.7.6") && strings.Contains(out, "v77.7.6` — ") {
		t.Fatalf("check-release-integrity.sh flagged the healthy control tag v77.7.6 as a gap too — "+
			"this proof cannot distinguish a real violation from a gate that fails unconditionally.\noutput:\n%s", out)
	}
}

// TestReleaseIntegrityGate_DraftGraceAndFailFast pins the draft-until-complete
// semantics of check-release-integrity.sh (tag-on-merge creates each Release
// as a draft; release.yml publishes it only after every asset is attached).
// Both tags below are 10 minutes old — well inside the 90m grace — and both
// are still unreleased (a draft):
//
//   - v77.7.8: its dispatched Release run is still in_progress, but a NEWER
//     run for the same tag (the no-op a human "Publish release" click fires,
//     which release.yml's guard skips) has completed/success. Grace must hold:
//     ANY in-flight run keeps the tag pending, not just the newest one.
//   - v77.7.9: a visible draft whose only Release run completed/failure.
//     Grace must NOT protect it — a known-failed build is not in flight.
//
// Like the planted-missing-release proof above, this fakes `gh` (no network);
// the fake ignores --jq and prints what the script's jq would have produced.
func TestReleaseIntegrityGate_DraftGraceAndFailFast(t *testing.T) {
	root := repoRoot(t)
	now := time.Now().UTC()
	tagDate := now.Add(-10 * time.Minute).Format("2006-01-02T15:04:05Z")
	runOld := now.Add(-9 * time.Minute).Format("2006-01-02T15:04:05Z")
	runNew := now.Add(-2 * time.Minute).Format("2006-01-02T15:04:05Z")

	binDir := t.TempDir()
	fakeGh := filepath.Join(binDir, "gh")
	fakeGhScript := "#!/usr/bin/env bash\n" +
		"[[ \"$1\" == api ]] || exit 1\n" +
		"case \"$2\" in\n" +
		"  repos/*/git/refs/tags)\n" +
		"    printf 'refs/tags/v77.7.6\\nrefs/tags/v77.7.8\\nrefs/tags/v77.7.9\\n' ;;\n" +
		"  repos/*/releases*)\n" +
		"    # v77.7.8's draft is invisible to this token (omitted); v77.7.9's is visible.\n" +
		"    printf 'v77.7.6\\tfalse\\t1\\nv77.7.9\\ttrue\\t0\\n' ;;\n" +
		"  repos/*/git/ref/tags/*)\n" +
		"    case \"$*\" in *.object.type*) echo commit ;; *) echo deadbeef ;; esac ;;\n" +
		"  repos/*/commits/deadbeef)\n" +
		"    echo '" + tagDate + "' ;;\n" +
		"  repos/*/actions/workflows/*/runs*)\n" +
		"    printf 'v77.7.8\\t" + runNew + "\\tcompleted\\tsuccess\\n'\n" +
		"    printf 'v77.7.8\\t" + runOld + "\\tin_progress\\tnull\\n'\n" +
		"    printf 'v77.7.9\\t" + runOld + "\\tcompleted\\tfailure\\n' ;;\n" +
		"  *) exit 1 ;;\n" +
		"esac\n"
	if err := os.WriteFile(fakeGh, []byte(fakeGhScript), 0o755); err != nil {
		t.Fatalf("writing fake gh: %v", err)
	}

	code, out := runGateEnv(t, "check-release-integrity.sh", root, map[string]string{
		"PATH":                binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"REPO":                "zzgateprobe/fake-repo",
		"GRACE_MINUTES":       "90",
		"GITHUB_STEP_SUMMARY": filepath.Join(t.TempDir(), "summary.md"),
	})
	if code != 1 {
		t.Fatalf("check-release-integrity.sh exited %d, want 1 (v77.7.9's Release run failed).\noutput:\n%s", code, out)
	}
	if !strings.Contains(out, "::error title=Tag without a release::v77.7.9") || !strings.Contains(out, "DRAFT") {
		t.Fatalf("v77.7.9 (draft, Release run completed/failure, inside grace) was not failed as a draft — "+
			"grace must not protect a known-failed build.\noutput:\n%s", out)
	}
	if strings.Contains(out, "::error title=Tag without a release::v77.7.8") {
		t.Fatalf("v77.7.8 was failed although an older Release run for it is still in_progress — "+
			"a newer completed no-op run (guarded release:published) must not end its grace.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "v77.7.8 — release still in flight") {
		t.Fatalf("v77.7.8 was not reported as in flight.\noutput:\n%s", out)
	}
	if strings.Contains(out, "::error title=Tag without a release::v77.7.6") {
		t.Fatalf("healthy control tag v77.7.6 was reported as a gap.\noutput:\n%s", out)
	}
}

// TestHookEventFireSitesGate_PlantedDeadClosureRegistrationFires is the
// planted-violation proof for the 2026-09-12 extension of
// check-hook-event-fire-sites.sh (finding #85,
// subagent-control-and-background-tasks-01PMZB11): closure_indirect_reachable(),
// which recognizes a Fire call sitting inside an anonymous closure passed to a
// `Set<Name>(func(...))` / `With<Name>(func(...))` registration — the exact
// shape `background_task_complete`'s real fire site takes
// (core/rpc/api.go's `taskReg.SetHookFirer(func(ctx, payload) {
// hookRunnerForTasks.Fire(ctx, hooks.EventBackgroundTaskComplete, ...) })`,
// invoked from core/tasks/registry.go's `End()`).
//
// Recognizing that SHAPE is not the same as proving the closure is ever
// CALLED. This test plants a closure of the identical shape — passed to a
// Set<Name>(func(...)) call — whose stored field genuinely has zero callers
// anywhere in the tree, and asserts the gate still fails it. Without this
// case, closure_indirect_reachable() could regress into treating "looks like
// a late-bound setter" as proof by itself, which would silently readmit the
// exact defect class this extension exists to close (a picker/allowlist
// state that says an event fires when nothing ever invokes it).
func TestHookEventFireSitesGate_PlantedDeadClosureRegistrationFires(t *testing.T) {
	root := repoRoot(t)
	const gate = "check-hook-event-fire-sites.sh"

	goPath := filepath.Join(root, "core", "hooks", "zz_gate_probe_deadclosure.go")
	goContent := `package hooks

// zz_gate_probe_deadclosure.go — planted by
// TestHookEventFireSitesGate_PlantedDeadClosureRegistrationFires. Registers
// a fake event whose only fire site sits inside an anonymous closure passed
// to a Set<Name>(func(...)) call — the same registration shape
// background_task_complete's real fire site uses — but the field the setter
// assigns (deadFirer) is never called anywhere in this file or the rest of
// the tree. closure_indirect_reachable() must not treat "shaped like a
// late-bound setter" as reachability by itself.

const EventZzGateProbeDeadClosure = "zz_gate_probe_deadclosure"

type zzGateProbeDeadClosureRegistry struct {
	deadFirer func(ctx interface{}, payload interface{})
}

// SetDeadFirer stores the callback. Nothing anywhere else in the tree ever
// invokes r.deadFirer(...) — the field is write-only, which is the defect
// closure_indirect_reachable's extra "field is actually called" requirement
// exists to catch.
func (r *zzGateProbeDeadClosureRegistry) SetDeadFirer(fn func(ctx interface{}, payload interface{})) {
	r.deadFirer = fn
}

func zzGateProbeWireDeadClosure(reg *zzGateProbeDeadClosureRegistry, run *Runner) {
	reg.SetDeadFirer(func(ctx interface{}, payload interface{}) {
		_, _ = run.Fire(nil, EventZzGateProbeDeadClosure, nil)
	})
}
`

	tsPath := filepath.Join(root, "frontend", "src", "lib", "hooks.ts")
	tsAppend := "\n" +
		"export const FIRING_HOOK_EVENTS = [\n" +
		"  'zz_gate_probe_deadclosure',\n" +
		"] as const;\n" +
		"\n" +
		"export const ALL_HOOK_EVENTS = [\n" +
		"  'zz_gate_probe_deadclosure',\n" +
		"] as const;\n"

	cleanupGo := plant(t, goPath, goContent, "")
	defer cleanupGo()
	cleanupTs := plant(t, tsPath, "", tsAppend)
	defer cleanupTs()

	code, out := runGate(t, gate, root)
	if code == 0 {
		t.Fatalf("%s exited 0 with a Fire call planted inside a closure registered via "+
			"Set<Name>(func(...)) whose stored field has zero callers anywhere — "+
			"closure_indirect_reachable() is treating the registration SHAPE alone as proof "+
			"of reachability instead of requiring a real call site for the field.\noutput:\n%s",
			gate, out)
	}
	if !strings.Contains(out, "zz_gate_probe_deadclosure") {
		t.Fatalf("%s failed, but its output does not name the planted event — it may be "+
			"failing for an unrelated reason.\noutput:\n%s", gate, out)
	}
}

// TestKnobCoverageGate_UnregisteredSettingsFieldFires is AC-060
// (controls-and-readouts-that-tell-the-truth-01PMZ808 WP22, spec §5 G-2
// case (a)). The pre-existing "knob-coverage/unregistered-field" case in
// the shared table above (structured-output-is-reachable-01PMZE14 WP03)
// proves the MECHANISM can fail using a synthetic probe struct — it
// deliberately avoids touching the real ModelAttrs/settings.Settings
// registrations, for the "tests-are-hermetic" reason its own comment
// gives. WP22's own AC asks for something that case does not cover:
// planting a field directly onto the REAL settings.Settings struct with
// no Register call, and confirming check-knob-coverage.sh's real
// settings guard (TestKnobCoverage_Settings, core/rpc/
// settings_knob_coverage_test.go) is what catches it — not just that
// SOME guard somewhere can fail.
//
// Not folded into the shared `cases` table above because the plant
// needs a target INSIDE the struct body (before its closing brace),
// which plant()'s append-at-EOF mode cannot express — plantReplace is
// used instead, following TestCodegenGate_PlantedManifestDriftFires's
// precedent for the same reason.
func TestKnobCoverageGate_UnregisteredSettingsFieldFires(t *testing.T) {
	root := repoRoot(t)
	apiPath := filepath.Join(root, "core", "rpc", "views", "settings", "api.go")

	// Anchored on the stable end-of-struct marker in settings.Settings
	// ("gates:settings-struct-end", views/settings/api.go). It replaces the
	// old last-field anchor, which broke every time a WP appended a field
	// (findings #67/#92; #419/#422, 2026-10-16). New fields go above the
	// marker, so this target never moves.
	const marker = "\t// gates:settings-struct-end"
	const target = marker
	const mutated = "\t// ZZGateProbeUnregisteredField is planted by gates_can_fail_test.go\n" +
		"\t// to prove check-knob-coverage.sh's real settings.Settings guard\n" +
		"\t// (TestKnobCoverage_Settings) fails when a field has no\n" +
		"\t// knobcoverage.Register/RegisterDeferred entry. Never a real field.\n" +
		"\tZZGateProbeUnregisteredField string `json:\"zzGateProbeUnregisteredField,omitempty\"`\n\n" + marker

	cleanup := plantReplace(t, apiPath, target, mutated)
	defer cleanup()

	code, out := runGate(t, "check-knob-coverage.sh", root)
	if code == 0 {
		t.Fatalf("check-knob-coverage.sh exited 0 with an unregistered field planted directly "+
			"on settings.Settings — the real settings guard (TestKnobCoverage_Settings) is not "+
			"catching an unregistered field on the struct it is supposed to track.\noutput:\n%s", out)
	}
	if code != 2 {
		t.Fatalf("check-knob-coverage.sh exited %d, want 2 (a TestKnobCoverage* test failed) — "+
			"an unrelated failure mode may be masking the real one.\noutput:\n%s", code, out)
	}
	if !strings.Contains(out, "ZZGateProbeUnregisteredField") {
		t.Fatalf("check-knob-coverage.sh failed, but its output does not name the planted "+
			"ZZGateProbeUnregisteredField field — it may be failing for an unrelated reason.\noutput:\n%s", out)
	}
}

// TestKnobCoverageGate_NoRealGuardStillFires is AC-061
// (controls-and-readouts-that-tell-the-truth-01PMZ808 WP22, spec §5 G-2
// case (b)).
//
// A literal "rename the real guard test" undercounts what actually
// exists: as of this WP there are FIVE real guards outside
// core/wiring/knobcoverage/ — core/rpc/settings_knob_coverage_test.go
// (this WP's TestKnobCoverage_Settings), core/rpc/views/agentgraph/
// chat/knob_coverage_guard_test.go (autonomy.ResolvedKnobs,
// autonomy-knobs-live-01PMAG02), core/agentgraph/
// knob_coverage_guard_test.go (ModelAttrs, structured-output-is-
// reachable-01PMZE14), core/fleet/bundle_knob_coverage_test.go, and
// core/llm/openaiwire/knob_coverage_guard_test.go. The script's exit-3
// branch triggers only when its static
// `grep -rlE '^func TestKnobCoverage' | grep -v core/wiring/
// knobcoverage/` scan finds ZERO files — renaming only one guard while
// four others survive does not reproduce it, because the check is
// package-agnostic by design: it does not know settings.Settings
// exists, only that SOME real guard does.
//
// This discovers every real guard the same way the script does (rather
// than hardcoding a list that would silently go stale the next time a
// mission adds one), renames every `TestKnobCoverage*` function in each
// to fall outside the grep pattern, runs the gate expecting exit 3, and
// restores all of them (LIFO) via defer. This is the shape a future
// regression that deletes or renames every real guard at once (a bad
// rebase, an over-eager cleanup) would actually produce, and the shape
// pr.yml's already-standing claim ("the check-knob-coverage vacuous-pass
// fix") was written against — see AC-062 below.
func TestKnobCoverageGate_NoRealGuardStillFires(t *testing.T) {
	root := repoRoot(t)

	// Mirror the script's own discovery exactly (scripts/ci/
	// check-knob-coverage.sh's `real_guards` variable) so this test
	// keeps covering every guard a future mission adds, not a hardcoded
	// snapshot of today's five.
	cmd := exec.Command("bash", "-c",
		`grep -rlE '^func TestKnobCoverage' --include='*_test.go' core 2>/dev/null | grep -v '^core/wiring/knobcoverage/'`)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("discovering real TestKnobCoverage* guard files: %v", err)
	}
	files := strings.Fields(string(out))
	if len(files) == 0 {
		t.Fatal("discovered zero real TestKnobCoverage* guard files — either the discovery " +
			"command drifted from check-knob-coverage.sh's own, or every real guard has already " +
			"been deleted, which would make this test's premise (there is something to hide) false")
	}

	funcNameRE := regexp.MustCompile(`(?m)^func TestKnobCoverage`)

	for _, rel := range files {
		rel := rel
		full := filepath.Join(root, rel)
		orig, err := os.ReadFile(full)
		if err != nil {
			t.Fatalf("reading %s: %v", full, err)
		}
		if !funcNameRE.Match(orig) {
			t.Fatalf("%s was returned by the discovery grep but does not match "+
				"^func TestKnobCoverage on a second read — the file changed underneath this test", full)
		}
		mutated := funcNameRE.ReplaceAll(orig, []byte("func zzGateProbeRenamed_TestKnobCoverage"))
		journalPlant(plantRecord{Path: full, Orig: string(orig), Existed: true, Planted: string(mutated)})
		if err := os.WriteFile(full, mutated, 0o644); err != nil {
			t.Fatalf("writing %s: %v", full, err)
		}
		defer func() {
			if err := os.WriteFile(full, orig, 0o644); err != nil {
				t.Errorf("restoring %s: %v — WORKING TREE IS DIRTY", full, err)
			}
			journalClear(full)
		}()
	}

	code, out2 := runGate(t, "check-knob-coverage.sh", root)
	if code != 3 {
		t.Fatalf("check-knob-coverage.sh exited %d with all %d real TestKnobCoverage* guards "+
			"(%v) renamed out of static-grep reach, want 3 (no real guard found) — the gate "+
			"should have detected it would be checking only its own mechanism's self-test."+
			"\noutput:\n%s", code, len(files), files, out2)
	}
	if !strings.Contains(out2, "no TestKnobCoverage* test exists outside") {
		t.Fatalf("check-knob-coverage.sh exited 3 as expected, but its output does not give the "+
			"expected diagnosis — it may be failing for an unrelated reason.\noutput:\n%s", out2)
	}
}

// TestConfigNilCoverageGate_PlantedUnwiredFieldFires is the mandated
// Tier-1 planted-violation proof for check-config-nil-coverage.sh
// ("config-nil-coverage/unset-interface-field", trust-surfaces-that-fire-
// 01PMZ202 spec.md §G-1 / WP26). Uses the same overlay technique as
// TestNilOptionalDepsGate_PlantedUnwiredFieldFires above
// (CONFIG_NIL_COVERAGE_OVERLAY, mirroring checknilopts's
// NIL_OPTIONAL_DEPS_OVERLAY): the plant inserts a field into the MIDDLE
// of an existing struct declaration (core/rpc/views/permissions/impl.go's
// Config), which the shared plant() helper's append-at-EOF shape cannot
// do. Never writes to the real file — a hard kill under -timeout leaves
// nothing on disk but an OS-cleaned scratch dir.
func TestConfigNilCoverageGate_PlantedUnwiredFieldFires(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "rpc", "views", "permissions", "impl.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}

	const anchor = "\tConfigTrimmer RecipeConfigTrimmer\n}\n"
	if !strings.Contains(string(orig), anchor) {
		t.Fatalf("expected Config struct closing shape not found in impl.go — the struct shape "+
			"may have moved; update this test and the gate together:\n%q", anchor)
	}
	const mutatedAnchor = "\tConfigTrimmer RecipeConfigTrimmer\n" +
		"\tZzGateProbe ZzGateProbeCollaborator\n}\n"
	const probeType = "\n// ZzGateProbeCollaborator is a planted probe type for\n" +
		"// TestConfigNilCoverageGate_PlantedUnwiredFieldFires. Overlay-only; never\n" +
		"// written to the real file.\n" +
		"type ZzGateProbeCollaborator interface {\n\tZz()\n}\n"

	buildOverlay := func(t *testing.T, extraSuffix string) string {
		t.Helper()
		mutated := strings.Replace(string(orig), anchor, mutatedAnchor, 1) + probeType + extraSuffix
		scratch := t.TempDir()
		scratchImpl := filepath.Join(scratch, "impl_zz_gate_probe_config.go")
		if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
			t.Fatalf("writing scratch mutated impl.go: %v", err)
		}
		overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
		overlayJSON, err := json.Marshal(overlay)
		if err != nil {
			t.Fatalf("marshalling overlay: %v", err)
		}
		overlayPath := filepath.Join(scratch, "overlay.json")
		if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
			t.Fatalf("writing overlay.json: %v", err)
		}
		return overlayPath
	}

	t.Run("config-nil-coverage/unset-interface-field", func(t *testing.T) {
		overlayPath := buildOverlay(t, "")
		code, out := runGateEnv(t, "check-config-nil-coverage.sh", root, map[string]string{
			"CONFIG_NIL_COVERAGE_OVERLAY": overlayPath,
		})
		if code == 0 {
			t.Fatalf("check-config-nil-coverage.sh exited 0 with a planted interface field "+
				"(ZzGateProbe) on permissions.Config that is never set in any composite literal "+
				"or plain assignment — the gate cannot fail.\noutput:\n%s", out)
		}
		if !strings.Contains(out, "ZzGateProbe") {
			t.Fatalf("gate failed, but its output does not mention ZzGateProbe "+
				"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
		}
	})

	// Negative control: the identical planted field, this time genuinely
	// set in a production (overlay-only, non-test) composite literal.
	// Proves the gate does not fire unconditionally — it specifically
	// requires the UNSET case, not merely the field's existence.
	t.Run("set-interface-field-does-not-fire", func(t *testing.T) {
		const wiring = "\ntype zzGateProbeConfigImpl struct{}\n\n" +
			"func (zzGateProbeConfigImpl) Zz() {}\n\n" +
			"var zzGateProbeConfigWired = Config{ZzGateProbe: zzGateProbeConfigImpl{}}\n"
		overlayPath := buildOverlay(t, wiring)
		code, out := runGateEnv(t, "check-config-nil-coverage.sh", root, map[string]string{
			"CONFIG_NIL_COVERAGE_OVERLAY": overlayPath,
		})
		if code != 0 {
			t.Fatalf("check-config-nil-coverage.sh flagged ZzGateProbe even though this variant "+
				"assigns it a non-nil value in a production composite literal — the gate fires on "+
				"everything, not just the real defect class.\noutput:\n%s", out)
		}
	})
}

// TestConfigNilCoverageGate_PlantedOrphanWithOptionFires is the mandated
// Tier-2 planted-violation proof ("config-nil-coverage/orphan-with-
// option", trust-surfaces-that-fire-01PMZ202 spec.md §G-1 / WP26).
//
// DEVIATION FROM THE SPEC'S LITERAL EXAMPLE, documented here: spec.md's
// own illustration is `func WithZzGateProbe(x int) Option { return
// func(*API) {} }` — a concrete `int` parameter. check-config-nil-
// coverage.sh's Tier 2 deliberately restricts candidates to With*
// functions/methods whose FIRST parameter is a non-empty INTERFACE (see
// scripts/ci/cmd/checkconfig/main.go's findWithFuncs — the restriction
// site carries the full justification: an unrestricted "every With*
// func" scan found ~213 candidates and ~200 unlisted violations
// dominated by legitimate test-only mock-injection options
// (*http.Client, endpoint strings, clock funcs), not this defect class,
// while every one of the spec's own five named Tier-2 examples
// (audit.WithBackend, audit.WithSweepableBackend,
// cedar.WithPermissionHookRunner, session.WithSessionHookRunner,
// slashcmd.(*Dispatch).WithAuditEmitter) takes an interface-typed first
// parameter). Planting the spec's literal `int`-typed illustration would
// land OUTSIDE this gate's documented, deliberately-narrowed scope and
// would not exercise the implemented property at all — it would silently
// pass this proof while proving nothing about the gate's real Tier-2
// logic. This proof therefore uses an interface-typed collaborator
// parameter instead, matching what the gate actually checks; the case
// name is unchanged from the spec ("config-nil-coverage/orphan-with-
// option") since it identifies the SAME defect class (an orphan
// injector), not the specific parameter type.
func TestConfigNilCoverageGate_PlantedOrphanWithOptionFires(t *testing.T) {
	root := repoRoot(t)

	t.Run("config-nil-coverage/orphan-with-option", func(t *testing.T) {
		probePath := filepath.Join(root, "core", "rpc", "views", "audit", "zz_gate_probe.go")
		goContent := `package audit

// ZzGateProbeCollaborator is a planted probe type for
// TestConfigNilCoverageGate_PlantedOrphanWithOptionFires.
type ZzGateProbeCollaborator interface {
	Zz()
}

// WithZzGateProbe is a planted orphan injector: exported, "With"-prefixed,
// takes a non-empty-interface first parameter (the shape this gate's
// Tier 2 targets), and is never called anywhere in this file or the rest
// of the tree.
func WithZzGateProbe(c ZzGateProbeCollaborator) Option {
	return func(a *API) {}
}
`
		cleanup := plant(t, probePath, goContent, "")
		defer cleanup()

		code, out := runGate(t, "check-config-nil-coverage.sh", root)
		if code == 0 {
			t.Fatalf("check-config-nil-coverage.sh exited 0 with a planted orphan With* function "+
				"(WithZzGateProbe) that has zero callers anywhere under core/ — the gate cannot "+
				"fail.\noutput:\n%s", out)
		}
		if !strings.Contains(out, "WithZzGateProbe") {
			t.Fatalf("gate failed, but its output does not mention WithZzGateProbe "+
				"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
		}
	})

	// Negative control: the identical orphan-shaped With* function, but
	// called once from a real (non-test) call site in the same plant.
	// Proves the gate does not fire on every With* declaration
	// unconditionally — only on ones with zero callers.
	t.Run("called-with-option-does-not-fire", func(t *testing.T) {
		probePath := filepath.Join(root, "core", "rpc", "views", "audit", "zz_gate_probe_called.go")
		goContent := `package audit

type zzGateProbeCalledCollaborator interface {
	Zz()
}

type zzGateProbeCalledImpl struct{}

func (zzGateProbeCalledImpl) Zz() {}

// WithZzGateProbeCalled is a planted With* function that IS called below —
// the true-negative companion to WithZzGateProbe above.
func WithZzGateProbeCalled(c zzGateProbeCalledCollaborator) Option {
	return func(a *API) {}
}

var zzGateProbeCalledWired = WithZzGateProbeCalled(zzGateProbeCalledImpl{})
`
		cleanup := plant(t, probePath, goContent, "")
		defer cleanup()

		code, out := runGate(t, "check-config-nil-coverage.sh", root)
		if code != 0 {
			t.Fatalf("check-config-nil-coverage.sh flagged WithZzGateProbeCalled even though it "+
				"is called at package scope in the same plant — the gate fires on every With* "+
				"declaration, not just uncalled ones.\noutput:\n%s", out)
		}
	})
}

// TestShippedPolicyMatchableGate_PlantedContextMismatchFires is the
// mandated planted-violation proof for check-shipped-policy-matchable.sh
// (G-4, trust-surfaces-that-fire-01PMZ202 spec.md §G-4 / WP18): "add a
// rule keyed on a context attribute the action never populates."
//
// TestConfigNilCoverageGate_KeyStableUnderLineShift is the Finding #92
// (CI-gate-hardening, 2026-09-14) regression proof: reproduces the EXACT
// incident the finding names — an unrelated edit adding lines ABOVE an
// allowlisted entry in core/rpc/api.go, which used to shift
// WithConnectorTokens 1506->1542 and WithSettingsStore 1523->1559 and
// make the (then file:line-keyed) allowlist report both entries STALE
// at their old line AND UNLISTED at their new one simultaneously, with
// nothing about either finding having changed.
//
// This overlay prepends 40 blank-ish comment lines to the REAL
// core/rpc/api.go (never written to disk — packages.Config.Overlay
// substitutes content at load time only) and asserts the gate STILL
// reports clean: WithConnectorTokens and WithSettingsStore are real,
// currently-allowlisted Tier-2 violations in
// scripts/ci/allowlists/i16-config-nil-coverage.txt, so if the key were
// still line-derived this test would fail with exactly the double
// failure mode described above. Asserts the gate's OWN "clean" text and
// the absence of "FAIL", not just a non-zero/zero exit code split — a
// gate broken in a way that prints neither would still pass a bare
// exit-code check.
func TestConfigNilCoverageGate_KeyStableUnderLineShift(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "rpc", "api.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}
	if !strings.Contains(string(orig), "WithConnectorTokens") ||
		!strings.Contains(string(orig), "WithSettingsStore") {
		t.Fatalf("core/rpc/api.go no longer mentions WithConnectorTokens/WithSettingsStore — " +
			"this test's premise (two real, currently-allowlisted i16 violations living in this " +
			"file) no longer holds; update the test or the allowlist together")
	}

	var shiftLines strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&shiftLines, "// ZZ_LINE_SHIFT_PROBE %d — Finding #92 regression proof, never written to disk\n", i)
	}
	mutated := shiftLines.String() + string(orig)

	scratch := t.TempDir()
	scratchImpl := filepath.Join(scratch, "api_zz_line_shift_probe.go")
	if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing scratch shifted api.go: %v", err)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	code, out := runGateEnv(t, "check-config-nil-coverage.sh", root, map[string]string{
		"CONFIG_NIL_COVERAGE_OVERLAY": overlayPath,
	})
	if code != 0 {
		t.Fatalf("check-config-nil-coverage.sh exited %d after a 40-line shift ABOVE two real, "+
			"already-allowlisted Tier-2 entries (WithConnectorTokens, WithSettingsStore) — this is "+
			"exactly the Finding #92 self-invalidation failure mode: a symbol-keyed allowlist must "+
			"be indifferent to where the symbol's declaration lands in the file.\noutput:\n%s", code, out)
	}
	if !strings.Contains(out, "clean") {
		t.Fatalf("check-config-nil-coverage.sh exited 0 but did not print \"clean\" — a gate that "+
			"exits 0 without its own clean-verdict text could be exiting 0 for the wrong reason:\n%s", out)
	}
	if strings.Contains(out, "FAIL") {
		t.Fatalf("check-config-nil-coverage.sh printed FAIL despite exiting 0 — an inconsistent "+
			"verdict:\n%s", out)
	}
}

// Plants a new .cedar file naming a REAL, already-wired action
// (memory_write / ActionMemoryWrite) and its correct resource type
// (Memory, matching cedar.MemoryUID) — so legs (a) and (b) both pass —
// but with a `when` clause reading a context key CheckMemoryWrite
// (core/policy/cedar/hooks.go) never sets: CheckMemoryWrite calls
// `g.Evaluate(ctx, UserUID(), ActionMemoryWrite, MemoryUID(scope), nil)`
// — a literal nil context map, zero keys, ever. This isolates leg (c)
// specifically, the exact shape the spec's own planted-violation
// description names.
// TestBSDGNUEscapeDivergenceGate_ANSICQuotedTabDoesNotFire is the
// negative-control companion to the
// "bsd-gnu-escape-divergence/tab-escape-in-grep-pattern" case in
// TestGates_PlantedViolationFires's table above: the identical `\t`
// grep -oE pattern, this time correctly ANSI-C quoted ($'...', a real
// tab byte) — the canonical fixed form check-transport-parity.sh:92
// itself uses. Proves the meta-gate distinguishes the two spellings
// rather than flagging every grep -oE mentioning "case", the same
// "not just non-zero exit" discipline every other planted-violation
// proof in this file applies (Finding #59: a check that passes on
// something ADJACENT to the property it claims to verify). Not part of
// the shared TestGates_PlantedViolationFires table because that table's
// runner only asserts non-zero exit — there is no slot for "must stay
// zero", the same reason TestConfigNilCoverageGate_PlantedUnwiredFieldFires
// and its sibling proofs carry their own negative-control subtests
// instead of living in the shared table.
func TestBSDGNUEscapeDivergenceGate_ANSICQuotedTabDoesNotFire(t *testing.T) {
	root := repoRoot(t)

	probePath := filepath.Join(root, "scripts", "ci", "check-zz-gate-probe-escape-fixed.sh")
	content := "#!/usr/bin/env bash\n" +
		"# planted negative-control probe for TestBSDGNUEscapeDivergenceGate_ANSICQuotedTabDoesNotFire.\n" +
		"grep -oE $'^\\tcase \"[a-z]+\":' somefile.go\n"

	cleanup := plant(t, probePath, content, "")
	defer cleanup()

	code, out := runGate(t, "check-bsd-gnu-escape-divergence.sh", root)
	if code != 0 {
		t.Fatalf("check-bsd-gnu-escape-divergence.sh flagged an ANSI-C quoted ($'...') grep pattern "+
			"carrying a REAL tab byte — the meta-gate fires on the presence of \\t-shaped text, not "+
			"specifically on the unquoted two-character spelling it exists to catch.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "clean") {
		t.Fatalf("check-bsd-gnu-escape-divergence.sh exited 0 but did not print \"clean\":\n%s", out)
	}
}

func TestShippedPolicyMatchableGate_PlantedContextMismatchFires(t *testing.T) {
	root := repoRoot(t)

	t.Run("shipped-policy-matchable/context-attribute-never-populated", func(t *testing.T) {
		probePath := filepath.Join(root, "core", "policy", "cedar", "policies", "zz_gate_probe.cedar")
		content := `// zz_gate_probe.cedar — planted by
// TestShippedPolicyMatchableGate_PlantedContextMismatchFires. Action and
// resource type are both REAL and correctly matched (memory_write /
// Memory, mirroring default_policy.cedar's own memory_write rule) so
// legs (a) and (b) pass — only the when-clause's context key is bogus,
// isolating leg (c).
forbid (
    principal == User::"local",
    action == Action::"memory_write",
    resource is Memory
) when {
    context.zz_gate_probe_key == "x"
};
`
		cleanup := plant(t, probePath, content, "")
		defer cleanup()

		code, out := runGate(t, "check-shipped-policy-matchable.sh", root)
		if code == 0 {
			t.Fatalf("check-shipped-policy-matchable.sh exited 0 with a planted rule reading "+
				"context.zz_gate_probe_key for memory_write, which CheckMemoryWrite never "+
				"populates (it passes a literal nil context map) — the gate cannot fail.\n"+
				"output:\n%s", out)
		}
		if !strings.Contains(out, "zz_gate_probe_key") {
			t.Fatalf("gate failed, but its output does not mention zz_gate_probe_key "+
				"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
		}
	})

	// Negative control: the identical rule shape (same action, same
	// resource type), but with a context key CheckMemoryWrite's sibling
	// evaluators are known to populate for a DIFFERENT, correctly-matched
	// action/resource/context triple — read_filesystem's canonical_path.
	// This does NOT prove read_filesystem's OWN rules are fine (they
	// already are, per the real tree); it proves THIS gate does not fire
	// on every planted .cedar file unconditionally by using the exact
	// action/resource/context triple this gate independently verifies is
	// wired.
	t.Run("well-formed-rule-does-not-fire", func(t *testing.T) {
		probePath := filepath.Join(root, "core", "policy", "cedar", "policies", "zz_gate_probe_healthy.cedar")
		content := `// zz_gate_probe_healthy.cedar — negative control for
// TestShippedPolicyMatchableGate_PlantedContextMismatchFires. Same shape
// as the real, already-matchable filesystem-full-recommended.cedar
// rules: read_filesystem / FilesystemOp / context.canonical_path.
forbid (
    principal == User::"local",
    action == Action::"read_filesystem",
    resource is FilesystemOp
) when {
    context.canonical_path like "*/zz-gate-probe/*"
};
`
		cleanup := plant(t, probePath, content, "")
		defer cleanup()

		code, out := runGate(t, "check-shipped-policy-matchable.sh", root)
		if code != 0 {
			t.Fatalf("check-shipped-policy-matchable.sh flagged a well-formed rule using the "+
				"exact action/resource-type/context-key triple its own evaluator (core/tools/fs/"+
				"gate.go) is known to produce — the gate fires unconditionally on any planted "+
				".cedar file, not just unmatchable ones.\noutput:\n%s", out)
		}
	})

	// Second negative control: risk-rated-autonomy-01PMRA01 WP09 found
	// (and this same change fixed) a real false-positive in
	// checkpolicymatch itself — core/policy/cedar/engine.go declares TWO
	// CtxKey* constants with the identical Cedar string value "tool_name"
	// (CtxKeyToolName and CtxKeySecretToolName, lines 581 and 608).
	// parseFamilyContext/scanGoSources used to build their goName->value
	// lookup by INVERTING parseConstBlock's value-keyed map, which
	// silently drops one of the two names on any such collision — here,
	// it dropped CtxKeyToolName, so the gate reported
	// `Action::"use_tool"` / `context.tool_name` as never populated even
	// though populateFamilyContext's `case ActionUseTool:` block ensures
	// it on every dispatch. Uses the exact action/resource/context triple
	// (use_tool / Tool / tool_name) risk-rated-autonomy-01PMRA01's
	// tool-dispatch-never-allow-recommended.cedar relies on.
	t.Run("well-formed-rule-with-colliding-ctxkey-value-does-not-fire", func(t *testing.T) {
		probePath := filepath.Join(root, "core", "policy", "cedar", "policies", "zz_gate_probe_toolname.cedar")
		content := `// zz_gate_probe_toolname.cedar — negative control pinning the
// CtxKeyToolName/CtxKeySecretToolName same-value collision fix
// (risk-rated-autonomy-01PMRA01 WP09). use_tool / Tool / tool_name is
// the exact triple populateFamilyContext's ActionUseTool case ensures.
forbid (
    principal == User::"local",
    action == Action::"use_tool",
    resource is Tool
) when {
    context.tool_name like "*zz_gate_probe*"
};
`
		cleanup := plant(t, probePath, content, "")
		defer cleanup()

		code, out := runGate(t, "check-shipped-policy-matchable.sh", root)
		if code != 0 {
			t.Fatalf("check-shipped-policy-matchable.sh flagged a well-formed rule using "+
				"Action::\"use_tool\" / resource is Tool / context.tool_name — populateFamilyContext's "+
				"ActionUseTool case does populate tool_name (core/policy/cedar/engine.go:709), but a "+
				"same-Cedar-string-value collision with CtxKeySecretToolName (both equal \"tool_name\") "+
				"used to make the gate's own goName->value lookup silently drop that binding.\noutput:\n%s", out)
		}
	})
}

// TestDeadNilBranchGate_PlantedDeclNilCheckFires is
// subagent-control-and-background-tasks-01PMZB11 UNIT-12's
// planted-violation proof for check-dead-nil-branch.sh
// (scripts/ci/cmd/checkdeadnilbranch), the gate for the class
// core/rpc/builtins_wiring.go:312-313 shipped:
//
//	var subagentSeam agentgraph.BranchSeam // nil — no child-run spawner yet
//	if subagentSeam != nil { registerSubagentDispatchTool(...) }
//
// UNIT-6 already fixed that one instance; this gate exists so the
// CLASS — a zero-value `var` checked `!= nil` in the same block with no
// intervening write — cannot recur invisibly. Uses the SAME
// overlay-only technique as TestNilOptionalDepsGate_* above (never
// writes to the real tracked file — see checkdeadnilbranch/main.go's
// overlayEnvVar doc for why a bare os.WriteFile + defer restore is
// unsafe under a hard `-timeout` kill).
//
// One overlay plants THREE functions and one gate run distinguishes
// all three, which is a stronger proof than three separate runs would
// be — it shows the gate actually discriminates the defect shape from
// its two nearest look-alikes in the SAME file, not just that some
// input makes it fail and some other input does not:
//
//  1. zzGateProbeDeadBranch: the real defect shape verbatim (renamed
//     locals only). Must fire, and the violation line must name
//     deadProbeSeam.
//  2. zzGateProbeLiveBranch: identical shape, but liveProbeSeam is
//     assigned a real value before the check. Must NOT appear in the
//     gate's violation output.
//  3. zzGateProbeOptionalDep: the exact two shapes UNIT-12's own task
//     description calls out as required true negatives —
//     `opts.Tasks != nil` (a struct-field selector, never a local
//     `var`) and `if posture != nil` (a function parameter, never a
//     local `var`) — neither is a candidate by construction, so
//     neither should appear in the output either.
func TestDeadNilBranchGate_PlantedDeclNilCheckFires(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "rpc", "builtins_wiring.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}

	const probeSuffix = `
// ZzGateProbeSeam is a planted probe type for
// TestDeadNilBranchGate_PlantedDeclNilCheckFires. Self-contained (no
// new import needed) — a non-empty interface is enough to be nilable.
type ZzGateProbeSeam interface {
	ZzGateProbe()
}

// zzGateProbeDeadBranch reproduces core/rpc/builtins_wiring.go's own
// pre-UNIT-6 shape verbatim (renamed locals only): a zero-value var
// checked != nil with NO assignment anywhere in the function. The gate
// must report deadProbeSeam.
func zzGateProbeDeadBranch() {
	var deadProbeSeam ZzGateProbeSeam // nil — planted, deliberately never assigned
	if deadProbeSeam != nil {
		deadProbeSeam.ZzGateProbe()
	}
}

type zzGateProbeSeamImpl struct{}

func (zzGateProbeSeamImpl) ZzGateProbe() {}

// zzGateProbeLiveBranch is the negative control for the SAME shape:
// liveProbeSeam IS assigned before the check. Must not appear in the
// gate's output.
func zzGateProbeLiveBranch() {
	var liveProbeSeam ZzGateProbeSeam
	liveProbeSeam = zzGateProbeSeamImpl{}
	if liveProbeSeam != nil {
		liveProbeSeam.ZzGateProbe()
	}
}

// zzGateProbeOptionalDepArgs + zzGateProbeOptionalDep are UNIT-12's
// own required true negatives verbatim: a struct-field selector
// (opts.Tasks) and a function parameter (posture), neither of which is
// a local var declaration — neither is a candidate for this gate by
// construction, not by a special-cased exclusion.
type zzGateProbeOptionalDepArgs struct {
	Tasks ZzGateProbeSeam
}

func zzGateProbeOptionalDep(opts zzGateProbeOptionalDepArgs, posture ZzGateProbeSeam) {
	if opts.Tasks != nil {
		opts.Tasks.ZzGateProbe()
	}
	if posture != nil {
		posture.ZzGateProbe()
	}
}
`

	scratch := t.TempDir()
	scratchImpl := filepath.Join(scratch, "builtins_wiring_zz_gate_probe.go")
	if err := os.WriteFile(scratchImpl, append(append([]byte{}, orig...), []byte(probeSuffix)...), 0o644); err != nil {
		t.Fatalf("writing scratch mutated builtins_wiring.go: %v", err)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	// No defer/restore anywhere in this test: implPath is never
	// written. A kill at any point leaves nothing but an OS-cleaned
	// scratch dir.
	code, out := runGateEnv(t, "check-dead-nil-branch.sh", root, map[string]string{
		"DEAD_NIL_BRANCH_OVERLAY": overlayPath,
	})
	if code == 0 {
		t.Fatalf("check-dead-nil-branch.sh exited 0 with a planted, verbatim reproduction of "+
			"core/rpc/builtins_wiring.go's pre-UNIT-6 dead-branch shape (deadProbeSeam, never "+
			"assigned) — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "deadProbeSeam") {
		t.Fatalf("gate failed, but its output does not name deadProbeSeam "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
	if strings.Contains(out, "liveProbeSeam") {
		t.Fatalf("gate flagged liveProbeSeam, which IS assigned a real value before its nil check — "+
			"the gate cannot tell a dead branch from a live one:\n%s", out)
	}
	if strings.Contains(out, "opts.Tasks") || strings.Contains(out, "\tTasks ") ||
		strings.Contains(out, "posture") {
		t.Fatalf("gate flagged the optional-dependency negative control (opts.Tasks / posture) — "+
			"these are a struct field and a function parameter, never a local `var`, and must never "+
			"be candidates:\n%s", out)
	}
}

// TestAdapterCatalogParityGate_PlantedLiteralRegistrationFires is the
// planted-violation proof for check-adapter-catalog-parity.sh (G-1,
// model-settings-reach-the-model-01PMZ101 WP12). It reproduces the
// EXACT shape spec §7 G-1 names as the canonical plant: a new registered
// adapter kind with no capability-catalog entry whatsoever
// (`r.adapters["zz-gate-probe"] = openai.New()`) — the same defect
// class as this mission's own motivating P0 (azure-openai / custom-
// openai registered with no catalog entry), just via the literal-string
// registration shape rather than the `<pkg>.Kind` shape every real
// registration in registry.go uses today. Uses the tool's own
// ADAPTER_CATALOG_OVERLAY mechanism (same pattern as checknilopts's
// NIL_OPTIONAL_DEPS_OVERLAY) so registry.go is never actually written —
// kill-safe, no defer/restore needed.
func TestAdapterCatalogParityGate_PlantedLiteralRegistrationFires(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "llm", "registry", "registry.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}

	const anchor = "\tif oa := ollama.New(); oa != nil {\n\t\tr.adapters[ollama.Kind] = oa\n\t}\n"
	if !strings.Contains(string(orig), anchor) {
		t.Fatalf("expected ollama registration block not found in registry.go — the registration " +
			"shape may have moved; update this test and the gate together")
	}
	const probe = "\tr.adapters[\"zz-gate-probe\"] = openai.New()\n"
	mutated := strings.Replace(string(orig), anchor, anchor+probe, 1)

	scratch := t.TempDir()
	scratchImpl := filepath.Join(scratch, "registry_zz_gate_probe.go")
	if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing scratch mutated registry.go: %v", err)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	// No defer/restore anywhere in this test: implPath is never written.
	// A kill at any point leaves nothing but an OS-cleaned scratch dir.
	code, out := runGateEnv(t, "check-adapter-catalog-parity.sh", root, map[string]string{
		"ADAPTER_CATALOG_OVERLAY": overlayPath,
	})
	if code == 0 {
		t.Fatalf("check-adapter-catalog-parity.sh exited 0 with a planted adapter kind "+
			"(\"zz-gate-probe\") registered with NO capability-catalog entry and no alias — "+
			"the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "zz-gate-probe") {
		t.Fatalf("gate failed, but its output does not mention zz-gate-probe "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
	if strings.Contains(out, "azure-openai") || strings.Contains(out, "custom-openai") {
		t.Fatalf("gate flagged azure-openai or custom-openai, both of which DO resolve via "+
			"the alias table / their own catalog file — the gate cannot tell a real registration "+
			"from a planted one:\n%s", out)
	}
}

// TestEnvSwitchCoverageGate_PlantedMissingCaseFires is the planted-
// violation proof for check-env-switch-coverage.sh (G-6, model-
// settings-reach-the-model-01PMZ101 WP12/WP14). It reproduces the
// EXACT historical shape: EnvCapabilityCache's doc comment documents
// "sqlite" as a value while the switch that reads it has no `case
// "sqlite":` arm, so the documented value silently falls through to
// `default:`. Uses the tool's own ENV_SWITCH_OVERLAY mechanism so
// cache.go is never actually written — kill-safe, no defer/restore
// needed.
func TestEnvSwitchCoverageGate_PlantedMissingCaseFires(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "llm", "capabilities", "cache.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}

	const anchor = "\tcase \"sqlite\":\n" +
		"\t\tif db != nil {\n" +
		"\t\t\treturn NewSQLiteCache(db)\n" +
		"\t\t}\n" +
		"\t\tlogging.L().Warn(\"llm.capability_cache.sqlite_unavailable\",\n" +
		"\t\t\t\"reason\", \"HARNESS_LLM_CAPABILITY_CACHE=sqlite but no storage.DB handle was supplied; falling back to MemoryCache\")\n" +
		"\t\treturn NewMemoryCache()\n"
	if !strings.Contains(string(orig), anchor) {
		t.Fatalf("expected `case \"sqlite\":` block not found in cache.go — the switch shape may " +
			"have moved; update this test and the gate together")
	}
	mutated := strings.Replace(string(orig), anchor, "", 1)

	scratch := t.TempDir()
	scratchImpl := filepath.Join(scratch, "cache_zz_gate_probe.go")
	if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing scratch mutated cache.go: %v", err)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	// No defer/restore anywhere in this test: implPath is never written.
	code, out := runGateEnv(t, "check-env-switch-coverage.sh", root, map[string]string{
		"ENV_SWITCH_OVERLAY": overlayPath,
	})
	if code == 0 {
		t.Fatalf("check-env-switch-coverage.sh exited 0 with the \"sqlite\" case removed from "+
			"EnvCapabilityCache's switch while the doc comment still documents it — the gate "+
			"cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "sqlite") || !strings.Contains(out, "EnvCapabilityCache") {
		t.Fatalf("gate failed, but its output does not name both \"sqlite\" and EnvCapabilityCache "+
			"(a broken/unrelated failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestEnvSwitchCoverageGate_CleanOnUnmutatedTree pins the negative
// control: the real, unmutated tree must pass with a positive discovery
// count printed (not a vacuous "found nothing" pass).
func TestEnvSwitchCoverageGate_CleanOnUnmutatedTree(t *testing.T) {
	root := repoRoot(t)
	code, out := runGate(t, "check-env-switch-coverage.sh", root)
	if code != 0 {
		t.Fatalf("check-env-switch-coverage.sh exited %d on the unmutated tree:\n%s", code, out)
	}
	if !strings.Contains(out, "clean") {
		t.Fatalf("check-env-switch-coverage.sh exited 0 but did not print \"clean\":\n%s", out)
	}
	if strings.Contains(out, "0 documented env constant") {
		t.Fatalf("gate reports zero documented env constants found — this is the discovery-floor "+
			"failure mode (a broken scan reporting a false clean), not a real pass:\n%s", out)
	}
}

// TestAdapterCatalogParityGate_CleanOnUnmutatedTree pins the negative
// control: the real, unmutated tree must pass with a positive discovery
// count printed (not a vacuous "found nothing" pass — see the tool's own
// discovery-floor design).
func TestAdapterCatalogParityGate_CleanOnUnmutatedTree(t *testing.T) {
	root := repoRoot(t)
	code, out := runGate(t, "check-adapter-catalog-parity.sh", root)
	if code != 0 {
		t.Fatalf("check-adapter-catalog-parity.sh exited %d on the unmutated tree:\n%s", code, out)
	}
	if !strings.Contains(out, "clean") {
		t.Fatalf("check-adapter-catalog-parity.sh exited 0 but did not print \"clean\":\n%s", out)
	}
	if strings.Contains(out, "0 registered kinds") || strings.Contains(out, "0 catalog files") {
		t.Fatalf("gate reports zero adapters or zero catalog files — this is the discovery-floor "+
			"failure mode (a broken scan reporting a false clean), not a real pass:\n%s", out)
	}
}

// TestRiskGateDecidesGate_PlantedMissingConfirmCaseFires is the planted-
// violation proof for check-risk-gate-decides.sh (WP08, risk-rated-
// autonomy-01PMRA01), anchored to CONTENT rather than file order or line
// number (finding #67): it removes the `case cedar.Confirm:` arm from
// core/tools/bash/bash.go's real switch on dec.Outcome via the tool's own
// RISK_GATE_DECIDES_OVERLAY mechanism, so the real file is never touched.
// A switch that still branches on Allow and Deny but no longer names
// Confirm explicitly is exactly the fail-open shape one layer up this
// gate exists to catch.
func TestRiskGateDecidesGate_PlantedMissingConfirmCaseFires(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "tools", "bash", "bash.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}

	const anchor = "\tcase cedar.Confirm:\n"
	if !strings.Contains(string(orig), anchor) {
		t.Fatalf("expected `case cedar.Confirm:` line not found in bash.go — the switch shape may have " +
			"moved; update this test and the gate together")
	}
	// Replace the case label with an equivalent-looking but non-matching
	// comment line so brace-matching still succeeds (the block's total
	// line count and structure are otherwise unchanged) while the
	// `\bConfirm\b` case-value scan the gate runs no longer finds it.
	mutated := strings.Replace(string(orig), anchor, "\t// case cedar.Confirm: removed by planted-violation test\n", 1)

	scratch := t.TempDir()
	scratchImpl := filepath.Join(scratch, "bash_zz_gate_probe.go")
	if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing scratch mutated bash.go: %v", err)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	// No defer/restore anywhere in this test: implPath is never written.
	code, out := runGateEnv(t, "check-risk-gate-decides.sh", root, map[string]string{
		"RISK_GATE_DECIDES_OVERLAY": overlayPath,
	})
	if code == 0 {
		t.Fatalf("check-risk-gate-decides.sh exited 0 with bash.go's `case cedar.Confirm:` removed from "+
			"its Outcome switch (which still branches on Allow and Deny) — the gate cannot fail.\n"+
			"output:\n%s", out)
	}
	if !strings.Contains(out, "bash.go") || !strings.Contains(out, "Confirm") {
		t.Fatalf("gate failed, but its output does not name both bash.go and Confirm (a broken/unrelated "+
			"failure would still satisfy a bare non-zero exit code):\n%s", out)
	}
}

// TestRiskGateDecidesGate_PlantedFamilyFloorBelowThresholdFires is the
// second planted-violation proof: the family floor dropped to (or below)
// the autonomous tier's threshold, via the same overlay mechanism against
// core/policy/risk/floor.go.
func TestRiskGateDecidesGate_PlantedFamilyFloorBelowThresholdFires(t *testing.T) {
	root := repoRoot(t)
	implPath := filepath.Join(root, "core", "policy", "risk", "floor.go")

	orig, err := os.ReadFile(implPath)
	if err != nil {
		t.Fatalf("reading %s: %v", implPath, err)
	}

	const anchor = "const familyFloorScore = 81"
	if !strings.Contains(string(orig), anchor) {
		t.Fatalf("expected `const familyFloorScore = 81` not found in floor.go — the constant's value or " +
			"shape may have moved; update this test and the gate together")
	}
	mutated := strings.Replace(string(orig), anchor, "const familyFloorScore = 50", 1)

	scratch := t.TempDir()
	scratchImpl := filepath.Join(scratch, "floor_zz_gate_probe.go")
	if err := os.WriteFile(scratchImpl, []byte(mutated), 0o644); err != nil {
		t.Fatalf("writing scratch mutated floor.go: %v", err)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{implPath: scratchImpl}}
	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		t.Fatalf("marshalling overlay: %v", err)
	}
	overlayPath := filepath.Join(scratch, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatalf("writing overlay.json: %v", err)
	}

	code, out := runGateEnv(t, "check-risk-gate-decides.sh", root, map[string]string{
		"RISK_GATE_DECIDES_OVERLAY": overlayPath,
	})
	if code == 0 {
		t.Fatalf("check-risk-gate-decides.sh exited 0 with familyFloorScore dropped to 50 (below the "+
			"autonomous tier's threshold of 80) — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "50") || !strings.Contains(out, "80") {
		t.Fatalf("gate failed, but its output does not name both the planted floor value (50) and the "+
			"autonomous threshold (80):\n%s", out)
	}
}

// TestRiskGateDecidesGate_CleanOnUnmutatedTree pins the negative control:
// the real, unmutated tree must pass with a positive discovery count
// printed (not a vacuous "found nothing" pass).
func TestRiskGateDecidesGate_CleanOnUnmutatedTree(t *testing.T) {
	root := repoRoot(t)
	code, out := runGate(t, "check-risk-gate-decides.sh", root)
	if code != 0 {
		t.Fatalf("check-risk-gate-decides.sh exited %d on the unmutated tree:\n%s", code, out)
	}
	if !strings.Contains(out, "clean") {
		t.Fatalf("check-risk-gate-decides.sh exited 0 but did not print \"clean\":\n%s", out)
	}
	if strings.Contains(out, "0 qualifying Outcome switch") {
		t.Fatalf("gate reports zero qualifying Outcome switches — this is the discovery-floor failure "+
			"mode (a broken scan reporting a false clean), not a real pass:\n%s", out)
	}
}

// ── check-advice-kinds.sh (WP03, laya-advisors-01LAYA001) ──────────────
//
// The three planted-violation proofs below are content-anchored (findings
// #67/#92): they name field TEXT the tool's regexes match, never a line
// number or slice position, so appending unrelated content to
// core/advice/kind.go cannot silently break these tests the way an
// order-anchored proof would.
//
// The two "AdviceKind{...}" fixtures are planted as plain TEXT under
// core/rpc/ — a real scanRoot the gate walks — using the qualified
// `advice.` call form. They deliberately do NOT import "core/advice" and
// are not expected to actually compile; check-advice-kinds.sh is a static
// text scan, not a build, and no verification step in this repo's release
// flow runs `go build`/`go vet` against core/rpc while these transient
// files are on disk (plant()'s defer removes them before this test
// function returns).

// TestAdviceKindsGate_PlantedMissingFieldFires proves check #2 (registry
// completeness): an AdviceKind{...} literal missing `Extract:` (the
// extractor) must fail, named by file:line and the missing field.
func TestAdviceKindsGate_PlantedMissingFieldFires(t *testing.T) {
	root := repoRoot(t)
	probePath := filepath.Join(root, "core", "rpc", "zz_gate_probe_advice_missing_field.go")
	content := "package rpc\n\n" +
		"// zzGateProbeAdviceMissingField is planted by gates_can_fail_test.go's\n" +
		"// check-advice-kinds.sh completeness proof and removed after the test\n" +
		"// runs. Text-only fixture for the gate's regex scan — does not import\n" +
		"// \"core/advice\" and is not expected to compile.\n" +
		"func zzGateProbeAdviceMissingField() {\n" +
		"\tadvice.MustRegister(advice.AdviceKind{\n" +
		"\t\tID:            \"zz_gate_probe_missing_field\",\n" +
		"\t\tPromptVersion: \"v1\",\n" +
		"\t\tSafetyClass:   advice.SafetyReversible,\n" +
		"\t\t// Extract deliberately omitted — the completeness violation.\n" +
		"\t})\n" +
		"}\n"
	cleanup := plant(t, probePath, content, "")
	defer cleanup()

	// NOTE: `go run`'s own process exit code collapses any non-zero child
	// exit to 1 regardless of the underlying program's os.Exit(1) vs
	// os.Exit(2) (verified against this toolchain) — the same reason
	// checkriskgatedecides's own planted-violation tests never assert an
	// exact non-zero code either. The distinction still exists for
	// anyone running the built binary directly; only "fails, and names
	// the right thing" is checked here.
	code, out := runGate(t, "check-advice-kinds.sh", root)
	if code == 0 {
		t.Fatalf("check-advice-kinds.sh exited 0 with an AdviceKind literal missing Extract — "+
			"the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "zz_gate_probe_missing_field") || !strings.Contains(out, "extractor") {
		t.Fatalf("gate failed, but its output does not name the planted kind id and the missing "+
			"\"extractor\" field:\n%s", out)
	}
}

// TestAdviceKindsGate_PlantedSuggestOnlyAutoActFires proves check #3
// (spec §3's enforcement point): a call to advice.RequireCanAutoAct
// naming a kind registered SafetySuggestOnly must fail.
func TestAdviceKindsGate_PlantedSuggestOnlyAutoActFires(t *testing.T) {
	root := repoRoot(t)
	probePath := filepath.Join(root, "core", "rpc", "zz_gate_probe_advice_suggest_only_autoact.go")
	content := "package rpc\n\n" +
		"// zzGateProbeAdviceSuggestOnlyAutoAct is planted by\n" +
		"// gates_can_fail_test.go's check-advice-kinds.sh suggest-only-cannot-\n" +
		"// auto-act proof and removed after the test runs. Text-only fixture —\n" +
		"// does not import \"core/advice\" and is not expected to compile.\n" +
		"func zzGateProbeAdviceRegisterSuggestOnly() {\n" +
		"\tadvice.MustRegister(advice.AdviceKind{\n" +
		"\t\tID:            \"zz_gate_probe_suggest_only_autoact\",\n" +
		"\t\tPromptVersion: \"v1\",\n" +
		"\t\tSafetyClass:   advice.SafetySuggestOnly,\n" +
		"\t\tExtract:       nil,\n" +
		"\t})\n" +
		"}\n\n" +
		"func zzGateProbeAdviceAutoAct() error {\n" +
		"\treturn advice.RequireCanAutoAct(\"zz_gate_probe_suggest_only_autoact\")\n" +
		"}\n"
	cleanup := plant(t, probePath, content, "")
	defer cleanup()

	code, out := runGate(t, "check-advice-kinds.sh", root)
	if code == 0 {
		t.Fatalf("check-advice-kinds.sh exited 0 with a suggest-only kind reaching "+
			"advice.RequireCanAutoAct — the gate cannot fail.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "zz_gate_probe_suggest_only_autoact") || !strings.Contains(out, "SUGGEST-ONLY") {
		t.Fatalf("gate failed, but its output does not name the planted kind id and the "+
			"suggest-only violation:\n%s", out)
	}
}

// TestAdviceKindsGate_PlantedStructuralFloorBreakFires proves check #1
// (the non-vacuous discovery floor): if core/advice/kind.go's
// SafetySuggestOnly constant is renamed away from its "suggest_only"
// string value, the gate must FAIL LOUDLY (exit 1, a scan defect) rather
// than silently report clean — the exact "broken scan reports a false
// clean" failure mode check-served-mode-topic-forwarding.sh's own
// discovery-floor guards were hardened against (see
// TestServedModeTopicForwardingGate_PlantedPassthroughDiscoveryFloorFires
// above).
func TestAdviceKindsGate_PlantedStructuralFloorBreakFires(t *testing.T) {
	root := repoRoot(t)
	kindPath := filepath.Join(root, "core", "advice", "kind.go")

	const target = `SafetySuggestOnly SafetyClass = "suggest_only"`
	const mutated = `SafetySuggestOnly SafetyClass = "suggest_only_renamed"`
	cleanup := plantReplace(t, kindPath, target, mutated)
	defer cleanup()

	code, out := runGate(t, "check-advice-kinds.sh", root)
	if code == 0 {
		t.Fatalf("check-advice-kinds.sh exited 0 after SafetySuggestOnly's string value was renamed — "+
			"the discovery floor silently passed instead of detecting its own broken scan.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "suggest_only") {
		t.Fatalf("gate failed, but its output does not mention the discovery floor's missing "+
			"safety-class match:\n%s", out)
	}
}

// TestAdviceKindsGate_CleanOnUnmutatedTree pins the negative control: the
// real, unmutated tree must exit 0 and print "clean" — not merely "no
// violations found" indistinguishable from "did not look" (the WARN line
// for zero registered kinds is expected during the WP01-03 bootstrap and
// must NOT be confused with the structural floor, which is what actually
// guards against a broken scan).
func TestAdviceKindsGate_CleanOnUnmutatedTree(t *testing.T) {
	root := repoRoot(t)
	code, out := runGate(t, "check-advice-kinds.sh", root)
	if code != 0 {
		t.Fatalf("check-advice-kinds.sh exited %d on the unmutated tree:\n%s", code, out)
	}
	if !strings.Contains(out, "clean") {
		t.Fatalf("check-advice-kinds.sh exited 0 but did not print \"clean\":\n%s", out)
	}
}

// toolExposureStructuralOnly runs check-tool-exposure-gate.sh's
// structural half only: the planted cases below exercise (a), and the
// runtime half (two go test runs) would only slow them down.
var toolExposureStructuralOnly = map[string]string{"TOOL_EXPOSURE_GATE_STRUCTURAL_ONLY": "1"}

// TestToolExposureGate_PlantedDirectToolsWriteFires is the planted-
// violation proof for check-tool-exposure-gate.sh (tool-context-budget-
// 01TCBUD01 WP08, spec FR-E1 / acceptance criterion 6): a request builder
// in the chat package that writes the discovered catalog straight into
// GenerationRequest.Tools — the pre-mission shape, which sent ~220k
// tokens of summary-tier schemas on every call — must fail the gate. Both
// writer shapes are planted in turn: an assignment and a literal key.
func TestToolExposureGate_PlantedDirectToolsWriteFires(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "rpc", "views", "agentgraph", "chat", "zz_gate_probe_tool_exposure.go")
	for _, tc := range []struct {
		name, body, wantKey string
	}{
		{
			name: "assign",
			body: "func zzGateProbeDirectTools(catalog []corellm.ToolSpec) corellm.GenerationRequest {\n" +
				"\tgen := corellm.GenerationRequest{Model: \"m\"}\n" +
				"\tgen.Tools = catalog\n" +
				"\treturn gen\n}\n",
			wantKey: "core/rpc/views/agentgraph/chat/zz_gate_probe_tool_exposure.go|zzGateProbeDirectTools|assign",
		},
		{
			name: "literal",
			body: "func zzGateProbeLiteralTools(catalog []corellm.ToolSpec) *corellm.GenerationRequest {\n" +
				"\treturn &corellm.GenerationRequest{Model: \"m\", Tools: catalog}\n}\n",
			wantKey: "core/rpc/views/agentgraph/chat/zz_gate_probe_tool_exposure.go|zzGateProbeLiteralTools|literal",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := "package chat\n\nimport corellm \"github.com/kameas-ai/kenaz-harness/core/llm\"\n\n" + tc.body
			cleanup := plant(t, probe, content, "")
			defer cleanup()
			code, out := runGateEnv(t, "check-tool-exposure-gate.sh", root, toolExposureStructuralOnly)
			if code == 0 {
				t.Fatalf("check-tool-exposure-gate.sh exited 0 with a direct GenerationRequest.Tools write "+
					"planted in the chat package — the gate cannot fail.\noutput:\n%s", out)
			}
			if !strings.Contains(out, "unlisted writer") || !strings.Contains(out, tc.wantKey) {
				t.Fatalf("gate failed, but its output does not name the planted writer %q as unlisted:\n%s", tc.wantKey, out)
			}
		})
	}
}

// TestToolExposureGate_PlantedSecondSiteInAllowlistedFuncFires: the
// allowlist pins each writer's site count, so a second GenerationRequest
// literal with Tools inside an already-listed function (here the
// workflow adapter's Stream) fails the gate even though its key is listed.
func TestToolExposureGate_PlantedSecondSiteInAllowlistedFuncFires(t *testing.T) {
	root := repoRoot(t)
	target := filepath.Join(root, "core", "rpc", "wf_adapters.go")
	const anchor = "\tinner, err := a.reg.Stream(ctx, corellm.GenerationRequest{\n"
	cleanup := plantReplace(t, target, anchor,
		"\t_ = corellm.GenerationRequest{Tools: llmTools}\n"+anchor)
	defer cleanup()
	code, out := runGateEnv(t, "check-tool-exposure-gate.sh", root, toolExposureStructuralOnly)
	if code == 0 {
		t.Fatalf("check-tool-exposure-gate.sh exited 0 with a second Tools literal in an allowlisted function:\n%s", out)
	}
	if !strings.Contains(out, "unlisted writer") || !strings.Contains(out, "core/rpc/wf_adapters.go|(*wfLLMStreamerAdapter).Stream|literal x2 (allowlist pins x1)") {
		t.Fatalf("gate failed, but does not name the second site against the x1 pin:\n%s", out)
	}
}

// TestToolExposureGate_PlantedStaleAllowlistEntryFires: an allowlist line
// that names no writer fails the gate (allowlists shrink monotonically).
func TestToolExposureGate_PlantedStaleAllowlistEntryFires(t *testing.T) {
	root := repoRoot(t)
	allow := filepath.Join(root, "scripts", "ci", "allowlists", "tool-exposure-writers.txt")
	const stale = "core/rpc/zz_gone.go|zzGone|literal x1"
	cleanup := plant(t, allow, "", "\n"+stale+"\n")
	defer cleanup()
	code, out := runGateEnv(t, "check-tool-exposure-gate.sh", root, toolExposureStructuralOnly)
	if code == 0 || !strings.Contains(out, "STALE") || !strings.Contains(out, "core/rpc/zz_gone.go|zzGone|literal") {
		t.Fatalf("check-tool-exposure-gate.sh did not fail on a stale allowlist entry (exit %d):\n%s", code, out)
	}
}

// TestToolExposureGate_StructuralVerdictIsCWDIndependent: the clean tree
// passes the structural half from the repo root and from a foreign cwd,
// and the scan is non-vacuous (it lists the chat request builder).
func TestToolExposureGate_StructuralVerdictIsCWDIndependent(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range []string{root, t.TempDir()} {
		code, out := runGateEnv(t, "check-tool-exposure-gate.sh", dir, toolExposureStructuralOnly)
		if code != 0 {
			t.Fatalf("check-tool-exposure-gate.sh from %s exited %d on the clean tree:\n%s", dir, code, out)
		}
		if !strings.Contains(out, "(*LLMProviderAdapter).generate|settools x1") || !strings.Contains(out, "core, cmd") {
			t.Fatalf("check-tool-exposure-gate.sh from %s passed without listing the chat request builder — "+
				"the scan looked at nothing:\n%s", dir, out)
		}
	}
}

// ── check-ml-producer-minimisation.sh (ml-producer-01MLPRD01 WP04) ──────
//
// Spec §7 / §12 A-10: the harness ML producer ships only six kinds, each
// with exactly its payload keys, hashed paths, two-token commands and no
// secrets. Each proof below mutates the REAL producer (the compiled
// package the gate's dynamic half runs) by a content anchor, so the plant
// compiles and the gate must catch it by the right rule — not by a build
// failure. Every anchor is a whole statement; if one moves, plantReplace
// fails loudly ("target text not found") rather than passing vacuously.
// file is relative to core/mlproducer: the kind table, bounds and shared
// minimisation rules live in its mlcore subpackage (moved 2027-01-01 for
// non-harness producers), which the recorder delegates to.

func mlMinimisationPlant(t *testing.T, file, target, mutated string, want ...string) {
	t.Helper()
	root := repoRoot(t)
	defer plantReplace(t, filepath.Join(root, "core", "mlproducer", file), target, mutated)()
	code, out := runGate(t, "check-ml-producer-minimisation.sh", root)
	if code == 0 {
		t.Fatalf("check-ml-producer-minimisation.sh exited 0 with the violation planted in %s — "+
			"the gate cannot fail.\noutput:\n%s", file, out)
	}
	if strings.Contains(out, "build failed") || strings.Contains(out, "# github.com/") {
		t.Fatalf("the plant broke the build instead of being caught by a gate rule:\n%s", out)
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Fatalf("gate failed, but its output does not contain %q:\n%s", w, out)
		}
	}
}

// A daemon-only kind (`hyprland`) emitted for a bash call: the static
// half sees the literal in the draft{} kind position, the dynamic half
// sees the record.
func TestMLMinimisationGate_PlantedDaemonKindFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		"drafts = append(drafts, draft{KindTerminal, payload})",
		`drafts = append(drafts, draft{"hyprland", payload})`,
		`event kind "hyprland"`, `kind "hyprland" is outside the A-10 table`)
}

// An extra payload key on terminal events.
func TestMLMinimisationGate_PlantedExtraPayloadKeyFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		`payload := map[string]any{"task": id, "cmd": r.min.cmdPrefix(cmd)}`,
		`payload := map[string]any{"task": id, "cmd": r.min.cmdPrefix(cmd), "argv0": "zz-gate-probe"}`,
		`terminal payload key "argv0" is not allowed`)
}

// A raw absolute path in a file event instead of h(abs)+ext.
func TestMLMinimisationGate_PlantedRawPathFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		`payload["path"] = tok`,
		`payload["path"] = abs`,
		`file.path`, `is not h(abs)+ext`, `canary`)
}

// cmd truncated to three tokens instead of two.
func TestMLMinimisationGate_PlantedThreeTokenCmdFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/minimise.go",
		"if len(toks) > 2 {\n\t\ttoks = toks[:2]",
		"if len(toks) > 3 {\n\t\ttoks = toks[:3]",
		`has 3 tokens`)
}

// The producer's credential redaction switched off: the gate's own,
// independent detector must still see the token.
func TestMLMinimisationGate_PlantedCredentialTokenFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/minimise.go",
		"case looksCredential(t):",
		"case false && looksCredential(t):",
		`looks like a credential`)
}

// The table drifts: a contract kind dropped from KindTable.
func TestMLMinimisationGate_PlantedMissingKindFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/record.go",
		"\t{KindCommit, []string{\"task\"}},\n",
		"",
		`KindTable is missing A-10 kind "commit"`)
}

// WP07: the real branch name in tasks.branch instead of its "x"×len
// placeholder. The gate's ^x*$ rule (and its canary scan) must fire.
func TestMLMinimisationGate_PlantedRealBranchNameFires(t *testing.T) {
	mlMinimisationPlant(t, "branch.go",
		"length: branchPlaceholder(name)",
		"length: name",
		`does not match ^x*$`, `canary`)
}

// The agent.turn clamp loses its upper bound: the corpus's out-of-range
// turn (50 000 model calls, 72 h) reaches the outbox unclamped and the
// dynamic half's bounds rule fires.
func TestMLMinimisationGate_PlantedOutOfRangeTurnValueFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/record.go",
		"v = min(max(v, b.Min), b.Max)",
		"v = max(v, b.Min)",
		`agent.turn.model_calls = 50000 is outside the bounds sent to Fleet`,
		`agent.turn.dur_ms = 259200000 is outside the bounds sent to Fleet`)
}

// A bound widened in PayloadBounds: the static half sees the drift from
// the contract, and the dynamic half the out-of-range value it lets out.
func TestMLMinimisationGate_PlantedWidenedTurnBoundFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/record.go",
		`"model_calls": {0, 10_000},`,
		`"model_calls": {0, 100_000},`,
		`PayloadBounds agent.turn.model_calls is 0..100000, the contract says 0..10000`,
		`agent.turn.model_calls = 50000 is outside the bounds sent to Fleet`)
}

// Counsel D43/C3: agent.tool.tool carrying the MCP name in clear instead
// of mcp:h(name). The closed-tool rule fires, and so does the canary scan
// (the corpus's user-named and shipped-recipe MCP names).
func TestMLMinimisationGate_PlantedClearMCPToolNameFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/minimise.go",
		"return MCPToolPrefix + m.h(name)",
		"return name",
		`agent.tool.tool = "github__create_issue" is neither a BuiltinToolNames entry nor mcp:<16 hex>`,
		`canary "zzprivateserver"`)
}

// An MCP tool name smuggled into the clear list: the static half refuses
// a non-first-party entry.
func TestMLMinimisationGate_PlantedMCPNameInBuiltinListFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/record.go",
		"\t\"fleet-sites__sites_delete\",\n",
		"\t\"fleet-sites__sites_delete\",\n\t\"github__create_issue\",\n",
		`BuiltinToolNames has "github__create_issue", which is not a first-party tool`)
}

// agent.tool's dur_ms bound dropped: the corpus's 30-hour MCP call reaches
// the outbox unclamped (and the static half sees the table drift).
func TestMLMinimisationGate_PlantedAgentToolDurationUnboundedFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/record.go",
		"\tKindTool: {\n\t\t\"dur_ms\": {0, 86_400_000}, // one day\n\t},\n",
		"",
		`PayloadBounds has no bound for agent.tool.dur_ms`,
		`agent.tool.dur_ms = 108000000 is outside the bounds sent to Fleet`)
}

// agent.tool dropped from Rev2Kinds: it would record and ship without the
// org's AI-usage instruction.
func TestMLMinimisationGate_PlantedRev2KindDroppedFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/record.go",
		"var Rev2Kinds = []string{KindTool, KindTurn}",
		"var Rev2Kinds = []string{KindTurn}",
		`Rev2Kinds is missing "agent.tool"`)
}

// A literal kind handed to mlcore.EncodeEvent through its qualified name
// (the harness's encodeEvent wrapper): the static half must see the
// selector call, not only a bare encodeEvent identifier.
func TestMLMinimisationGate_PlantedSelectorEncodeEventKindFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore_aliases.go",
		"return mlcore.EncodeEvent(seq, kind, EventSource, ts, payload)",
		`return mlcore.EncodeEvent(seq, "zzselectorkind", EventSource, ts, payload)`,
		`mlcore.EncodeEvent uses event kind "zzselectorkind"`)
}

// The same through a bare EncodeEvent call inside mlcore (the plant wraps
// the exported encoder's own body in a call to itself with a literal kind;
// it is never executed by the dynamic half, so only the static rule sees it).
func TestMLMinimisationGate_PlantedBareEncodeEventKindFires(t *testing.T) {
	mlMinimisationPlant(t, "mlcore/minimise.go",
		"func LooksCredential(tok string) bool { return looksCredential(tok) }",
		"func LooksCredential(tok string) bool { return looksCredential(tok) }\n\n"+
			"func zzGateProbe() { _, _ = EncodeEvent(0, \"zzbarekind\", \"\", 0, nil) }",
		`EncodeEvent uses event kind "zzbarekind"`)
}

// WP07: a read's `file` event carrying the raw absolute path instead of
// h(abs)+ext.
func TestMLMinimisationGate_PlantedRawReadPathFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		"tok := r.min.pathToken(c.abs)",
		"tok := c.abs",
		`file.path`, `is not h(abs)+ext`)
}

// WP07: the background follow-up terminal carrying the full command line
// remembered at spawn instead of its two-token prefix.
func TestMLMinimisationGate_PlantedFullBackgroundCmdFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		"bgSpawn = &bgPending{at: at, taskID: id, cmd: r.min.cmdPrefix(cmd),",
		"bgSpawn = &bgPending{at: at, taskID: id, cmd: cmd,",
		`terminal.cmd`, `has 4 tokens`, `canary`)
}

// WP11 (spec §12 A-16): the local activity store gets the same rules as
// the wire. A kind outside the A-10 table written only to the local store
// is caught on the local row.
func TestMLMinimisationGate_PlantedLocalStoreKindFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		"activity.Event{Kind: e.kind, TS: e.at, Payload: e.payload}",
		"activity.Event{Kind: e.kind + \"zz\", TS: e.at, Payload: e.payload}",
		`local events id`, `is outside the A-10 table`)
}

// WP11: the real branch name in the LOCAL tasks row (the wire stays
// clean). The ^x*$ rule fires on the local row.
func TestMLMinimisationGate_PlantedLocalBranchNameFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		"Branch: branch, // already the",
		"Branch: branch + \"zzbranch\", // already the",
		`local tasks agent-`, `does not match ^x*$`)
}

// WP11: local recording switched off. The local floor fires (a store that
// is never written would make every local check vacuous).
func TestMLMinimisationGate_PlantedLocalStoreSkippedFires(t *testing.T) {
	mlMinimisationPlant(t, "recorder.go",
		"if r.localOn() && r.ensureLocal() != nil {\n\t\tout = append(out, r.local)",
		"if false && r.localOn() && r.ensureLocal() != nil {\n\t\tout = append(out, r.local)",
		`the local activity store holds no`)
}

// Negative control: the unmutated tree is clean, and says what it looked at.
func TestMLMinimisationGate_CleanOnUnmutatedTree(t *testing.T) {
	root := repoRoot(t)
	code, out := runGate(t, "check-ml-producer-minimisation.sh", root)
	if code != 0 {
		t.Fatalf("check-ml-producer-minimisation.sh exited %d on the unmutated tree:\n%s", code, out)
	}
	if !strings.Contains(out, "clean") || !strings.Contains(out, "through the real recorder") || !strings.Contains(out, "local event(s)") {
		t.Fatalf("gate exited 0 without its clean summary:\n%s", out)
	}
}

// ── check-genai-span-no-content.sh (llm-call-telemetry-01LLMTEL01 WP01) ──

// genaiSpanStructuralOnly runs only the structural half of
// check-genai-span-no-content.sh; the planted cases below exercise it, and
// the runtime half (eleven go test runs) would only slow them down.
var genaiSpanStructuralOnly = map[string]string{"GENAI_SPAN_GATE_STRUCTURAL_ONLY": "1"}

const genaiAllowlistAnchor = "var SpanAttributes = []AttrSpec{\n"

func genaiGateMustFail(t *testing.T, root, wantSubstr, what string) {
	t.Helper()
	code, out := runGateEnv(t, "check-genai-span-no-content.sh", root, genaiSpanStructuralOnly)
	if code == 0 {
		t.Fatalf("check-genai-span-no-content.sh exited 0 with %s planted — the gate cannot fail.\n%s", what, out)
	}
	if !strings.Contains(out, wantSubstr) {
		t.Fatalf("gate failed, but its output does not name the planted %s (%q):\n%s", what, wantSubstr, out)
	}
}

// TestGenAISpanGate_PlantedContentKeyFires: an OpenLLMetry content key
// (gen_ai.prompt.0.content) added to the allowlist fails the build, as do
// the semconv message shape and a tool call's arguments / result.
func TestGenAISpanGate_PlantedContentKeyFires(t *testing.T) {
	root := repoRoot(t)
	attrs := filepath.Join(root, "core", "llm", "genaitrace", "attrs.go")
	for _, key := range []string{"gen_ai.prompt.0.content", "gen_ai.completion", "gen_ai.input.messages", "kenaz.llm.tool.arguments", "kenaz.llm.tool.result"} {
		t.Run(key, func(t *testing.T) {
			cleanup := plantReplace(t, attrs, genaiAllowlistAnchor, genaiAllowlistAnchor+
				"\t{Key: \""+key+"\", Type: TypeString, Class: ClassID, Spans: chatOnly, Doc: \"probe\"},\n")
			defer cleanup()
			genaiGateMustFail(t, root, "key "+key+" is a content key", "content key "+key)
		})
	}
}

// TestGenAISpanGate_PlantedFreeTextAttributeFires: a string attribute with
// no bounded class — the shape an "error message" attribute would take —
// fails the build even though its key is innocent.
func TestGenAISpanGate_PlantedFreeTextAttributeFires(t *testing.T) {
	root := repoRoot(t)
	attrs := filepath.Join(root, "core", "llm", "genaitrace", "attrs.go")
	cleanup := plantReplace(t, attrs, genaiAllowlistAnchor, genaiAllowlistAnchor+
		"\t{Key: \"kenaz.llm.error_detail\", Type: TypeString, Class: ValueClass(\"text\"), Spans: chatOnly, Doc: \"probe\"},\n")
	defer cleanup()
	genaiGateMustFail(t, root, "string key kenaz.llm.error_detail has Class", "free-text attribute")
}

// TestGenAISpanGate_PlantedSecondEmitterFires: a gen_ai.* attribute set
// anywhere but the allowlist-enforcing instrumentation package fails.
func TestGenAISpanGate_PlantedSecondEmitterFires(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "rpc", "views", "agentgraph", "chat", "zz_gate_probe_genai.go")
	cleanup := plant(t, probe, "package chat\n\nimport \"go.opentelemetry.io/otel/attribute\"\n\n"+
		"var zzGateProbeGenAI = attribute.String(\"gen_ai.completion\", \"text\")\n", "")
	defer cleanup()
	genaiGateMustFail(t, root, "model-call span key literal \"gen_ai.completion\" outside", "second emitter")
}

// TestGenAISpanGate_PlantedUndeclaredKeyInPackageFires: a key literal in
// the instrumentation package that is not on the allowlist fails
// statically (attrSet would also drop it at runtime).
func TestGenAISpanGate_PlantedUndeclaredKeyInPackageFires(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "llm", "genaitrace", "zz_gate_probe.go")
	cleanup := plant(t, probe, "package genaitrace\n\nvar zzGateProbeKey = \"kenaz.llm.system_prompt\"\n", "")
	defer cleanup()
	genaiGateMustFail(t, root, "literal \"kenaz.llm.system_prompt\" is not a declared attribute key", "undeclared key")
}

// TestGenAISpanGate_PlantedSemconvContentKeyFires: referencing a semconv
// content key (gen_ai.input.messages) anywhere fails.
func TestGenAISpanGate_PlantedSemconvContentKeyFires(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "llm", "zz_gate_probe_semconv.go")
	cleanup := plant(t, probe, "package llm\n\nimport semconv \"go.opentelemetry.io/otel/semconv/v1.40.0\"\n\n"+
		"var zzGateProbeSemconv = semconv.GenAIInputMessagesKey\n", "")
	defer cleanup()
	genaiGateMustFail(t, root, "semconv content key GenAIInputMessagesKey", "semconv content key")
}

// TestGenAISpanGate_PlantedSpanEventFires: data in a span event (which
// Fleet drops, and which bypasses the allowlist) fails.
func TestGenAISpanGate_PlantedSpanEventFires(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "llm", "genaitrace", "zz_gate_probe_event.go")
	cleanup := plant(t, probe, "package genaitrace\n\nimport \"go.opentelemetry.io/otel/trace\"\n\n"+
		"func zzGateProbeEvent(s trace.Span) { s.AddEvent(\"prompt\") }\n", "")
	defer cleanup()
	genaiGateMustFail(t, root, "AddEvent", "span event")
}

// TestGenAISpanGate_PlantedContentStoreColumnFires (WP02): a column added
// to the local model_calls store by a migration anywhere under core/ —
// here a prompt_text column in a new file — fails the build: it is
// neither structural nor bound to an allowlisted key, and it names
// content.
func TestGenAISpanGate_PlantedContentStoreColumnFires(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "modelcalls", "zz_gate_probe_column.go")
	cleanup := plant(t, probe, "package modelcalls\n\nconst zzGateProbeColumn = `ALTER TABLE model_calls ADD COLUMN prompt_text TEXT`\n", "")
	defer cleanup()
	genaiGateMustFail(t, root, "model_calls column prompt_text is neither structural nor bound", "content store column")
	genaiGateMustFail(t, root, "model_calls column prompt_text is a content column", "content store column")
}

// TestGenAISpanGate_PlantedUnmappedStoreColumnFires (WP02): an innocently
// named column in the CREATE TABLE itself, with no allowlisted key behind
// it, fails — a free-text column cannot hide behind a harmless name.
func TestGenAISpanGate_PlantedUnmappedStoreColumnFires(t *testing.T) {
	root := repoRoot(t)
	mig := filepath.Join(root, "core", "modelcalls", "migrations.go")
	const anchor = "\t  span_id                     TEXT NOT NULL,\n"
	cleanup := plantReplace(t, mig, anchor, anchor+"\t  provider_note               TEXT NOT NULL DEFAULT '',\n")
	defer cleanup()
	genaiGateMustFail(t, root, "model_calls column provider_note is neither structural nor bound", "unmapped store column")
}

// TestGenAISpanGate_PlantedStoreMappingToUndeclaredKeyFires (WP02): a
// store column bound to a key the span allowlist does not declare fails.
func TestGenAISpanGate_PlantedStoreMappingToUndeclaredKeyFires(t *testing.T) {
	root := repoRoot(t)
	rec := filepath.Join(root, "core", "llm", "genaitrace", "record.go")
	const anchor = "var RecordColumns = []RecordColumn{\n"
	cleanup := plantReplace(t, rec, anchor, anchor+"\t{Column: \"system_text\", Key: \"gen_ai.system_instructions\"},\n")
	defer cleanup()
	genaiGateMustFail(t, root, "column system_text maps to gen_ai.system_instructions, which is not an allowlisted attribute key", "store mapping to an undeclared key")
}

// ── check 7: span scope (Fleet/counsel D32, 2026-10-10) ──
//
// gen_ai.response.id (the provider generation id, which the provider's
// own traces also carry) must never be an attribute of any span, and no
// key whose Spans list excludes a span may be set on that span.

// TestGenAISpanGate_PlantedResponseIDOnSpanAllowlistFires: re-declaring
// gen_ai.response.id as a gen_ai.chat attribute in the allowlist fails.
func TestGenAISpanGate_PlantedResponseIDOnSpanAllowlistFires(t *testing.T) {
	root := repoRoot(t)
	attrs := filepath.Join(root, "core", "llm", "genaitrace", "attrs.go")
	const anchor = `{Key: "gen_ai.response.id", Type: TypeString, Class: ClassID, Spans: storedOnly,`
	cleanup := plantReplace(t, attrs, anchor, `{Key: "gen_ai.response.id", Type: TypeString, Class: ClassID, Spans: chatAndStored,`)
	defer cleanup()
	genaiGateMustFail(t, root, "key gen_ai.response.id is carried on span gen_ai.chat", "gen_ai.response.id declared on a span")
}

// TestGenAISpanGate_PlantedResponseIDSetOnSpanFires: setting
// gen_ai.response.id in the gen_ai.chat span's attribute set (the exact
// line this rule removed from responseAttrs) fails, though the allowlist
// is untouched and attrSet would refuse it at runtime.
func TestGenAISpanGate_PlantedResponseIDSetOnSpanFires(t *testing.T) {
	root := repoRoot(t)
	span := filepath.Join(root, "core", "llm", "genaitrace", "span.go")
	const anchor = "\t\ta.str(\"gen_ai.response.model\", m.ResponseModel)\n"
	cleanup := plantReplace(t, span, anchor, "\t\ta.str(\"gen_ai.response.id\", m.ResponseID)\n"+anchor)
	defer cleanup()
	genaiGateMustFail(t, root, "key gen_ai.response.id set on an attrSet scoped to span gen_ai.chat", "gen_ai.response.id set on the chat span")
}

// TestGenAISpanGate_PlantedStoredOnlyKeyOnSpanFires: the general class —
// any key whose scope excludes spans (here a stats-pull key) written into
// a span-scoped set fails.
func TestGenAISpanGate_PlantedStoredOnlyKeyOnSpanFires(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(root, "core", "llm", "genaitrace", "zz_gate_probe_scope.go")
	cleanup := plant(t, probe, "package genaitrace\n\nfunc zzGateProbeScope() []any {\n"+
		"\ta := attrSet{scope: SpanNameTurn}\n\ta.int(\"kenaz.provider.latency_ms\", 1)\n\treturn nil\n}\n", "")
	defer cleanup()
	genaiGateMustFail(t, root, "key kenaz.provider.latency_ms set on an attrSet scoped to span kenaz.chat.turn", "stored-only key on a span")
}

// TestGenAISpanGate_PlantedScopeBypassFires: an unscoped attrSet, a raw
// attribute.String("gen_ai.response.id", …) in the instrumentation
// package, and a semconv GenAIResponseID selector anywhere else each
// fail — the three ways around the scoped write.
func TestGenAISpanGate_PlantedScopeBypassFires(t *testing.T) {
	root := repoRoot(t)
	cases := []struct {
		name, file, src, want string
	}{
		{"unscoped attrSet", filepath.Join(root, "core", "llm", "genaitrace", "zz_gate_probe_unscoped.go"),
			"package genaitrace\n\nfunc zzGateProbeUnscoped() int { a := attrSet{}; return len(a.kv) }\n",
			"attrSet literal without a resolvable scope"},
		{"raw attribute", filepath.Join(root, "core", "llm", "genaitrace", "zz_gate_probe_raw.go"),
			"package genaitrace\n\nimport \"go.opentelemetry.io/otel/attribute\"\n\n" +
				"var zzGateProbeRaw = attribute.String(\"gen_ai.response.id\", \"gen-x\")\n",
			`attribute.String("gen_ai.response.id", …) outside attrSet`},
		{"semconv selector", filepath.Join(root, "core", "llm", "zz_gate_probe_respid.go"),
			"package llm\n\nimport semconv \"go.opentelemetry.io/otel/semconv/v1.40.0\"\n\n" +
				"var zzGateProbeRespID = semconv.GenAIResponseIDKey\n",
			"semconv GenAIResponseIDKey — gen_ai.response.id is never a span attribute"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cleanup := plant(t, c.file, c.src, "")
			defer cleanup()
			genaiGateMustFail(t, root, c.want, c.name)
		})
	}
}

// TestGenAISpanGate_StructuralVerdictIsCWDIndependent: the clean tree
// passes from the repo root and from a foreign cwd, and the scan is
// non-vacuous.
func TestGenAISpanGate_StructuralVerdictIsCWDIndependent(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range []string{root, t.TempDir()} {
		code, out := runGateEnv(t, "check-genai-span-no-content.sh", dir, genaiSpanStructuralOnly)
		if code != 0 {
			t.Fatalf("check-genai-span-no-content.sh from %s exited %d on the clean tree:\n%s", dir, code, out)
		}
		if !strings.Contains(out, "keys, all bounded, none content") || !strings.Contains(out, "under core, cmd") ||
			!strings.Contains(out, "local store model_calls: 42 columns") {
			t.Fatalf("check-genai-span-no-content.sh from %s passed without reporting its scan:\n%s", dir, out)
		}
	}
}

// zzFakeAnthropicKey assembles an Anthropic-shaped key at runtime so this
// file never carries one (#413 pattern).
func zzFakeAnthropicKey() string {
	return "sk" + "-" + "ant" + "-" + "api03" + "-" + strings.Repeat("Q", 32)
}

// zzFakeAnthropicKeyTail is the part of a fake Anthropic key after the
// "sk-ant-" prefix, assembled at runtime.
func zzFakeAnthropicKeyTail() string { return "api03" + "-" + strings.Repeat("Q", 32) }

// TestFleetCredLogsGate_TypedBenignPass is the round-2 negative control,
// in a file that type-checks: a struct with no secret fields rendered by
// %+v and as a slog value, an error built from a constant, a constant
// assigned and logged, and a comparison on a key all pass.
func TestFleetCredLogsGate_TypedBenignPass(t *testing.T) {
	root := repoRoot(t)
	full := filepath.Join(root, "core/secrets/fleet_credentials_zz_gate_probe.go")
	defer plant(t, full, "package secrets\n\n"+
		"import (\n\t\"errors\"\n\t\"fmt\"\n\t\"log/slog\"\n)\n\n"+
		"type zzProbePlain struct {\n\tName  string\n\tCount int\n\tKeyID string\n}\n\n"+
		"func zzGateProbe(p zzProbePlain, key string) {\n"+
		"\tslog.Info(fmt.Sprintf(\"cfg %+v\", p))\n"+
		"\tslog.Info(\"cfg\", \"p\", p)\n"+
		"\terr := errors.New(\"credential store unavailable\")\n"+
		"\tslog.Warn(\"failed\", \"err\", err)\n"+
		"\tslog.Warn(\"failed\", \"err\", fmt.Errorf(\"purge %d keys: %w\", p.Count, err).Error())\n"+
		"\tx := \"static\"\n"+
		"\tslog.Info(\"x\", \"v\", x)\n"+
		"\tslog.Info(\"has a key\", \"present\", key != \"\", \"len\", len(key))\n"+
		"}\n", "")()
	if code, out := runGate(t, "check-no-credential-in-fleet-logs.sh", root); code != 0 {
		t.Fatalf("typed benign namespace logging tripped the gate (exit %d):\n%s", code, out)
	}
}

// TestFleetCredLogsGate_CredMetadataPasses is the negative control for the
// round3-cred-* cases: logging a credref.Cred's metadata — its
// ReferenceID(), whether it is present, the length of its view — is not
// logging the credential and must pass.
func TestFleetCredLogsGate_CredMetadataPasses(t *testing.T) {
	root := repoRoot(t)
	full := filepath.Join(root, "core/llm/credref/zz_gate_probe.go")
	defer plant(t, full, "package credref\n\n"+
		"import (\n\t\"fmt\"\n\t\"log/slog\"\n)\n\n"+
		"func zzGateProbe(h *Cred, profileID string) {\n"+
		"\tslog.Info(\"credential resolved\", \"profile\", profileID, \"ref\", h.ReferenceID())\n"+
		"\tslog.Debug(\"credential state\", \"present\", h != nil, \"len\", len(h.Bytes()))\n"+
		"\tslog.Info(fmt.Sprintf(\"resolved %s for %s\", h.ReferenceID(), profileID))\n"+
		"}\n", "")()
	if code, out := runGate(t, "check-no-credential-in-fleet-logs.sh", root); code != 0 {
		t.Fatalf("credref.Cred metadata logging tripped the gate (exit %d):\n%s", code, out)
	}
}

// TestFleetCredLogsGate_BenignLogsPass is the negative control for the
// fleet-cred-logs cases: ordinary logging in the namespace — an id, a
// count, an enum conversion, an error string, a length, formatting into a
// builder, prose that mentions "value" and "key" — must not trip the gate.
func TestFleetCredLogsGate_BenignLogsPass(t *testing.T) {
	root := repoRoot(t)
	full := filepath.Join(root, "core/secrets/fleet_credentials_zz_gate_probe.go")
	defer plant(t, full, "package secrets\n\n"+
		"func zzGateProbe(id string, n int, kind Kind, err error, pt []byte, secret string) {\n"+
		"\tlogging.L().Info(\"fleet.credential.stored\", \"credential_id\", id)\n"+
		"\tlogger.Debug(\"purge done\", \"count\", n, \"kind\", string(kind))\n"+
		"\tslog.Warn(\"purge failed\", \"credential_id\", id, \"err\", err.Error(), \"len\", len(pt))\n"+
		"\tlogging.L().Info(\"the value for this key was stored\", \"credential_id\", id)\n"+
		"\t_ = err.Error()\n"+
		"\t_ = fmt.Sprintf(\"%d keys\", n)\n"+
		"\tvar b strings.Builder\n"+
		"\tfmt.Fprintf(&b, \"%s\", secret)\n"+
		"}\n", "")()
	if code, out := runGate(t, "check-no-credential-in-fleet-logs.sh", root); code != 0 {
		t.Fatalf("benign namespace logging tripped the gate (exit %d):\n%s", code, out)
	}
}

// TestGoTestShardsGate_PlantedDuplicateFires — check-go-test-shards.sh
// (2026-10-22). pr.yml's Go -race suite is split across the test-go-shard
// matrix by scripts/ci/go-test-shards.sh. This plant makes the `rpc` shard
// also claim core/llm/..., which the `heavy` shard already runs, and proves
// the guard reports the DUPLICATE rather than passing.
func TestGoTestShardsGate_PlantedDuplicateFires(t *testing.T) {
	root := repoRoot(t)
	lister := filepath.Join(root, "scripts", "ci", "go-test-shards.sh")
	defer plantReplace(t, lister,
		`rpc)   echo "core/rpc" ;;`,
		`rpc)   echo "core/rpc core/llm/..." ;;`)()

	code, out := runGate(t, "check-go-test-shards.sh", root)
	if code == 0 {
		t.Fatalf("check-go-test-shards.sh exited 0 with core/llm/... in two shards — "+
			"the gate cannot see a duplicate.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "DUPLICATE") || !strings.Contains(out, "core/llm") {
		t.Fatalf("gate failed, but not on the planted duplicate (core/llm):\n%s", out)
	}
}

// TestGoTestShardsGate_PlantedGapFires — the other direction: drop the
// catch-all `rest` shard from pr.yml's matrix. Every package only `rest`
// covers (including the module root, which carries the CSP middleware
// test) would silently stop running; the guard must report the GAP.
func TestGoTestShardsGate_PlantedGapFires(t *testing.T) {
	root := repoRoot(t)
	wf := filepath.Join(root, ".github", "workflows", "pr.yml")
	defer plantReplace(t, wf,
		"          - shard: rest\n            runner: medium\n",
		"")()

	code, out := runGate(t, "check-go-test-shards.sh", root)
	if code == 0 {
		t.Fatalf("check-go-test-shards.sh exited 0 with the rest shard removed from the "+
			"matrix — the gate cannot see a gap.\noutput:\n%s", out)
	}
	if !strings.Contains(out, "GAP") || !strings.Contains(out, "./core/secrets") {
		t.Fatalf("gate failed, but not on the planted gap (expected ./core/secrets listed):\n%s", out)
	}
}
