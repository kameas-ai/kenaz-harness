package mlproducer

import (
	"encoding/json"
	"strings"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlcore"
)

// Built-in tool names this package reasons about. Copied from
// core/tools/fsbuiltins/fsbuiltins.go:46-52, core/tools/bash, webfetch and
// websearch rather than imported (those packages drag cedar and the fs
// gate in); minimise_test.go pins them against the real constants.
const (
	toolReadFile  = "kenaz__read_file"
	toolListDir   = "kenaz__list_dir"
	toolGlob      = "kenaz__glob"
	toolGrep      = "kenaz__grep"
	toolWriteFile = "kenaz__write_file"
	toolEditFile  = "kenaz__edit_file"
	toolBash      = "kenaz__bash"
	toolWebFetch  = "kenaz__web_fetch"
	toolWebSearch = "kenaz__web_search"
)

// minimiser bundles the keyed hash. The rules themselves live in
// mlcore.Minimiser (shared with non-harness producers); this wrapper keeps
// the recorder's call sites and the harness's clear-tool list
// (BuiltinToolNames, mlcore's default).
type minimiser struct {
	hasher *Hasher
}

func (m minimiser) core() mlcore.Minimiser { return mlcore.Minimiser{Hasher: m.hasher} }

// h is the hash or "" on a key error (callers check before recording).
func (m minimiser) h(x string) string { return m.core().H(x) }

// toolName returns agent.tool's wire `tool` (mlcore.Minimiser.ToolName).
func (m minimiser) toolName(name string) string { return m.core().ToolName(name) }

// pathToken returns h(abs)+"."+ext (mlcore.Minimiser.PathToken).
func (m minimiser) pathToken(abs string) string { return m.core().PathToken(abs) }

// cmdPrefix is the two-token `cmd` payload value (mlcore.Minimiser.CmdPrefix).
func (m minimiser) cmdPrefix(cmd string) string { return m.core().CmdPrefix(cmd) }

// absPath resolves a tool's path argument against the workspace.
func absPath(p, workspace string) string { return mlcore.AbsPath(p, workspace) }

func looksCredential(tok string) bool { return mlcore.LooksCredential(tok) }

func commandTokens(cmd string) []string { return mlcore.CommandTokens(cmd) }

// parseArgs decodes the dispatched argument JSON; nil on anything else.
func parseArgs(raw string) map[string]any {
	if raw == "" {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil
	}
	return m
}

func stringArg(args map[string]any, key string) string {
	if s, ok := args[key].(string); ok {
		return s
	}
	return ""
}

// bashExitCode parses kenaz__bash's result JSON ({"exit_code":N,...}).
// ok is false for a background spawn result ({"task_id","status"}), a
// truncated / non-JSON result, or one without the field.
func bashExitCode(result string) (int, bool) {
	var r struct {
		ExitCode *int `json:"exit_code"`
	}
	if err := json.Unmarshal([]byte(result), &r); err != nil || r.ExitCode == nil {
		return 0, false
	}
	return *r.ExitCode, true
}

// bashNotRun reads kenaz__bash's explicit no-process markers: refused
// (its own gate said no — Cedar, allowlist, working-dir sandbox, a
// declined prompt) and not_run (secret resolution or background spawn
// failure). exit_code -1 alone is NOT the signal: a real process can
// report it too.
func bashNotRun(result string) (refused, notRun bool) {
	var r struct {
		Refused bool `json:"refused"`
		NotRun  bool `json:"not_run"`
	}
	if err := json.Unmarshal([]byte(result), &r); err != nil {
		return false, false
	}
	return r.Refused, r.NotRun
}

// resultFlagsError reports a fsbuiltins-style {"is_error":true,...} result
// — those tools return it as a successful dispatch (err == nil).
func resultFlagsError(result string) bool {
	t := strings.TrimSpace(result)
	if !strings.HasPrefix(t, "{") {
		return false
	}
	var r struct {
		IsError bool `json:"is_error"`
	}
	if err := json.Unmarshal([]byte(t), &r); err != nil {
		return false
	}
	return r.IsError
}

// isFSBuiltin reports whether name is one of the fsbuiltins tools.
func isFSBuiltin(name string) bool {
	switch name {
	case toolReadFile, toolListDir, toolGlob, toolGrep, toolWriteFile, toolEditFile:
		return true
	}
	return false
}

// isFileWrite reports whether name writes or edits a file.
func isFileWrite(name string) bool {
	return name == toolWriteFile || name == toolEditFile
}
