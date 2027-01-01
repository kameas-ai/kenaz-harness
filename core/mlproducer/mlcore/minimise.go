package mlcore

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Minimiser applies the spec §3.2 / §7 minimisation rules that every
// producer shares: the keyed hash, agent.tool's wire tool name, path
// tokens and two-token command prefixes. It holds no harness vocabulary:
// the harness's clear-tool list comes only from HarnessMinimiser.
type Minimiser struct {
	// Hasher is the per-install keyed hash. A nil Hasher (or a key error)
	// yields "" from every hashing method; callers must then record
	// nothing.
	Hasher *Hasher
	// ClearToolNames is the closed list of first-party tool names that
	// agent.tool's `tool` may carry in clear; every other name ships as
	// MCPToolPrefix + h(name). nil or empty = no clear names: every tool
	// name is hashed (the safe default; a non-harness producer never
	// inherits the harness's list by accident). A non-harness producer
	// sets its own list; the harness uses HarnessMinimiser.
	ClearToolNames []string
}

// HarnessMinimiser is the harness's Minimiser: ClearToolNames is
// BuiltinToolNames, the harness's closed first-party list.
func HarnessMinimiser(h *Hasher) Minimiser {
	return Minimiser{Hasher: h, ClearToolNames: BuiltinToolNames}
}

// H returns h(x), or "" on a key error.
func (m Minimiser) H(x string) string { return m.h(x) }

// h is the hash or "" on a key error (callers check before recording).
func (m Minimiser) h(x string) string {
	v, err := m.Hasher.H(x)
	if err != nil {
		return ""
	}
	return v
}

// IsClearToolName reports whether name may ship in clear under this
// Minimiser's ClearToolNames.
func (m Minimiser) IsClearToolName(name string) bool {
	return containsName(m.ClearToolNames, name)
}

// ToolName returns agent.tool's wire `tool` (counsel D43/C3).
func (m Minimiser) ToolName(name string) string { return m.toolName(name) }

// toolName returns agent.tool's wire `tool` (counsel D43/C3): a
// clear-list entry by its exact name; everything else — every MCP
// tool, shipped recipe or not, and any model-invented string that reached
// dispatch — as "mcp:" + h(name). No server or tool name outside the
// closed first-party list leaves the device in clear.
func (m Minimiser) toolName(name string) string {
	if m.IsClearToolName(name) {
		return name
	}
	return MCPToolPrefix + m.h(name)
}

var safeExt = regexp.MustCompile(`^[A-Za-z0-9]{1,12}$`)

// PathToken returns h(abs)+"."+ext for an absolute path (spec §3.2).
func (m Minimiser) PathToken(abs string) string { return m.pathToken(abs) }

// pathToken returns h(abs)+"."+ext for an absolute path (spec §3.2); ext
// is lower-cased and dropped when it is not a short alphanumeric suffix.
// A path with no extension is h(abs) alone.
func (m Minimiser) pathToken(abs string) string {
	hv := m.h(abs)
	ext := strings.TrimPrefix(filepath.Ext(abs), ".")
	if ext == "" || !safeExt.MatchString(ext) {
		return hv
	}
	return hv + "." + strings.ToLower(ext)
}

// AbsPath resolves a tool's path argument against the workspace ("" when
// it is relative and there is no workspace).
func AbsPath(p, workspace string) string {
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		if workspace == "" {
			return ""
		}
		p = filepath.Join(workspace, p)
	}
	return filepath.Clean(p)
}

// credentialish matches tokens that look like a secret: well-known key
// prefixes, a JWT, or a long mixed letter+digit run.
var credentialPrefixes = []string{
	"sk-", "sk_", "pk_", "rk_", "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_",
	"xoxa-", "xoxb-", "xoxp-", "xoxr-", "xoxs-", "glpat-", "akia", "asia", "aiza", "eyj",
	"ya29.", "npm_", "pypi-", "hf_", "dop_v1_", "shpat_", "sq0atp-",
}

// LooksCredential reports whether a command token looks like a secret.
func LooksCredential(tok string) bool { return looksCredential(tok) }

func looksCredential(tok string) bool {
	t := strings.Trim(tok, `"'`)
	lower := strings.ToLower(t)
	for _, p := range credentialPrefixes {
		if strings.HasPrefix(lower, p) && len(t) > len(p)+3 {
			return true
		}
	}
	if strings.Contains(t, "=") || strings.Contains(t, "@") || strings.Contains(t, ":") {
		// assignments, --token=…, user@host, scheme:… / user:pass
		return true
	}
	if len(t) >= 20 {
		var letters, digits int
		for _, r := range t {
			switch {
			case r >= '0' && r <= '9':
				digits++
			case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
				letters++
			}
		}
		if letters > 0 && digits > 0 {
			return true
		}
	}
	return false
}

// fileNameToken matches a bare file name with an extension (app.py,
// plan.md): a relative path, so it is hashed like one.
var fileNameToken = regexp.MustCompile(`^[^-][^=]*\.[A-Za-z0-9]{1,12}$`)

// envAssign matches a leading shell env assignment (FOO=bar cmd ...).
var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// CommandTokens splits a command line on whitespace and drops leading
// env assignments (they configure the command, they are not it — and are
// where inline credentials live).
func CommandTokens(cmd string) []string {
	toks := strings.Fields(cmd)
	for len(toks) > 0 && envAssign.MatchString(toks[0]) {
		toks = toks[1:]
	}
	return toks
}

// CmdPrefix is the `cmd` payload value for a command line (spec §3.2).
func (m Minimiser) CmdPrefix(cmd string) string { return m.cmdPrefix(cmd) }

// cmdPrefix is the `cmd` payload value: the first two whitespace tokens
// (spec §3.2), each additionally minimised — a token carrying a path
// separator becomes its hash (+ext), a credential-looking one becomes
// "[redacted]". Full command lines never leave the device (§2).
func (m Minimiser) cmdPrefix(cmd string) string {
	toks := CommandTokens(cmd)
	if len(toks) > 2 {
		toks = toks[:2]
	}
	out := make([]string, len(toks))
	for i, t := range toks {
		switch {
		case looksCredential(t):
			out[i] = "[redacted]"
		case strings.ContainsAny(t, `/\`) || fileNameToken.MatchString(t):
			// a path, or a bare file name (a relative path in the cwd)
			out[i] = m.pathToken(t)
		default:
			out[i] = t
		}
	}
	return strings.Join(out, " ")
}
