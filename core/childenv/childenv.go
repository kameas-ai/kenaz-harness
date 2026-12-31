// Package childenv builds the environment of every process the harness
// starts: agent tools (bash, background bash), MCP stdio servers, hooks,
// workflow shell steps, the ML engine sidecar, git for sub-agent worktrees,
// and the small system helpers (open, nvidia-smi, ...).
//
// # Why one builder
//
// In a Kenaz workbench the served harness is started with per-session
// secrets in its environment: the host auth-broker credentials
// (KENAZ_AUTH_BROKER_TOKEN, KENAZ_AUTH_ACCESS_TOKEN), and on older images
// the session token (SIGIL_INGEST_TOKEN / HARNESS_VM_TOKEN) and an operator
// bearer token (HARNESS_SERVE_TOKEN). The harness reads what it needs once
// at startup and keeps it in memory. None of it may reach a child: the
// children run agent-chosen commands, and a tool holding the broker token
// can ask the Mac's auth broker for the user's access tokens.
//
// Two layers, both required:
//
//  1. The served entry points take the values they need out of the
//     environment and call [ScrubProcess] before anything is spawned, so
//     os.Getenv / os.Environ no longer return them in this process.
//  2. Every spawn site sets exec.Cmd.Env from this package ([Environ] or
//     [Filter]), which removes [Denied] keys whatever the process
//     environment holds. This covers a site that runs before the scrub, a
//     key that a later code path sets again, and a caller that builds its
//     own env list and copies a secret into it.
//
// scripts/ci/check-child-env.sh fails the build when a spawn site in core/
// or cmd/ does not take its Env from here, or when os.Environ() is called
// outside this package.
//
// # What this does not do
//
// Unsetenv changes the Go runtime's copy of the environment. On Linux the
// kernel keeps the environment block the process was started with, and
// /proc/<pid>/environ keeps showing it to any reader allowed to open that
// file: root, and the same uid until the served harness makes itself
// non-dumpable (serve.HardenProcess). A same-uid process that wins the race
// at startup, or that kills the harness and reads the restarted one early,
// can still read the original block. Only running agent tools under a
// different uid closes that.
package childenv

import (
	"os"
	"runtime"
	"strings"
)

// denied lists the environment keys no child process may inherit. Each is a
// per-session secret the harness reads (or must ignore) itself.
//
// Keep the names in step with their owners; childenv_test.go pins them
// against the constants in core/serve and core/serve/authbroker.
var denied = []string{
	// core/serve EnvToken: the served-mode bearer token. Whoever holds it
	// can call Confirm_Resolve / Permissions_Resolve.
	"HARNESS_SERVE_TOKEN",
	// Kenaz session token (kenaz-meta.env). Kenaz derives the
	// kenaz-app-gate credential from it, so a holder can pass the gate.
	"SIGIL_INGEST_TOKEN",
	"HARNESS_VM_TOKEN",
	// Host auth broker (core/serve/authbroker): the bearer for
	// POST /auth/token and /connector/<id>/token on the Mac, and the seed
	// access token itself.
	"KENAZ_AUTH_BROKER_TOKEN",
	"KENAZ_AUTH_ACCESS_TOKEN",
}

// Denied returns a copy of the keys removed from every child environment.
func Denied() []string { return append([]string(nil), denied...) }

// IsDenied reports whether key may not be passed to a child. Keys compare
// exactly, except on Windows, where environment names are case-insensitive.
func IsDenied(key string) bool {
	for _, d := range denied {
		if keyEqual(key, d) {
			return true
		}
	}
	return false
}

func keyEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Environ returns the current process environment without the denied keys.
// Use it where a spawn site would otherwise leave exec.Cmd.Env nil
// (inherit everything).
func Environ() []string {
	return filter(os.Environ())
}

// Filter returns env without the denied keys. A nil env means "inherit the
// process environment" to os/exec, so Filter(nil) returns [Environ]; an
// empty, non-nil env stays empty (an explicitly empty environment). The
// input slice is not modified.
func Filter(env []string) []string {
	if env == nil {
		return Environ()
	}
	return filter(env)
}

func filter(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if IsDenied(envKey(kv)) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// envKey returns the name part of a KEY=value entry. A leading '=' belongs
// to the name (Windows keeps per-drive entries such as "=C:=C:\\").
func envKey(kv string) string {
	if kv == "" {
		return ""
	}
	if i := strings.IndexByte(kv[1:], '='); i >= 0 {
		return kv[:i+1]
	}
	return kv
}

// ScrubProcess removes the denied keys from this process's environment.
// The served entry points call it once, after reading the values they keep
// in memory and before anything can be spawned. Later os.Getenv calls for
// these keys return "".
func ScrubProcess() {
	for _, k := range denied {
		_ = os.Unsetenv(k)
	}
}
