// Package bash provides a sandboxed wrapper around os/exec for the
// built-in kenaz__bash tool. Commands are executed via `bash -lc` so
// pipes, redirects, variable expansion, globbing, and command
// substitution all work. Parse is retained for Cedar pattern derivation
// from the first segment of a command chain.
package bash

import (
	"errors"
	"strings"
)

// ErrUnterminatedQuote is returned by Parse when the input ends while
// still inside a single- or double-quoted segment.
var ErrUnterminatedQuote = errors.New("bash: unterminated quote")

// Parse splits a shell-like command string into argv tokens.
//
// Quoting rules deliberately mirror POSIX sh:
//   - Single quotes preserve every byte literally; no escapes apply.
//     A backslash inside single quotes is a literal backslash.
//   - Double quotes preserve every byte literally except that a
//     backslash escapes ", \, $, and ` (the four characters that would
//     otherwise have special meaning inside double quotes).
//   - Outside quotes a backslash escapes the next byte literally.
//   - Whitespace (space + tab) separates tokens.
//
// Parse never expands shell variables, globs, command substitutions,
// pipes, or redirects. Metacharacters such as |, >, <, &, ; pass
// through as ordinary token bytes; the allowlist downstream rejects
// any argv whose program isn't a known-safe binary.
func Parse(cmd string) ([]string, error) {
	var (
		argv    []string
		current []byte
		inToken bool
	)
	const (
		stateNormal = iota
		stateSingle
		stateDouble
	)
	state := stateNormal
	i := 0
	for i < len(cmd) {
		c := cmd[i]
		switch state {
		case stateNormal:
			switch {
			case c == ' ' || c == '\t':
				if inToken {
					argv = append(argv, string(current))
					current = current[:0]
					inToken = false
				}
				i++
			case c == '\'':
				inToken = true
				state = stateSingle
				i++
			case c == '"':
				inToken = true
				state = stateDouble
				i++
			case c == '\\':
				// Backslash escapes the next byte literally. A
				// trailing backslash with no successor passes
				// through as a literal backslash.
				if i+1 < len(cmd) {
					current = append(current, cmd[i+1])
					i += 2
				} else {
					current = append(current, '\\')
					i++
				}
				inToken = true
			default:
				current = append(current, c)
				inToken = true
				i++
			}
		case stateSingle:
			if c == '\'' {
				state = stateNormal
				i++
				continue
			}
			current = append(current, c)
			i++
		case stateDouble:
			switch {
			case c == '"':
				state = stateNormal
				i++
			case c == '\\' && i+1 < len(cmd) && isDoubleQuoteEscape(cmd[i+1]):
				current = append(current, cmd[i+1])
				i += 2
			default:
				current = append(current, c)
				i++
			}
		}
	}
	if state != stateNormal {
		return nil, ErrUnterminatedQuote
	}
	if inToken {
		argv = append(argv, string(current))
	}
	return argv, nil
}

// isDoubleQuoteEscape reports whether b is one of the four characters
// that backslash escapes inside double quotes per POSIX rules: ", \,
// $, and `. Any other byte after a backslash inside double quotes is
// preserved as-is including the backslash.
func isDoubleQuoteEscape(b byte) bool {
	return b == '"' || b == '\\' || b == '$' || b == '`'
}

// FirstSegmentArgv extracts argv for the FIRST command segment in a
// shell command string. Segments are delimited by the top-level shell
// operators ;, &&, ||, and |. "Top-level" means not inside single or
// double quotes.
//
// The segment text is passed to Parse for tokenisation. If Parse
// returns an error (e.g. unterminated quote), or the result is empty,
// FirstSegmentArgv falls back to a simple whitespace split of the
// entire command so Cedar pattern derivation always has something to
// work with. The returned slice is used solely for DerivePattern; it
// is never dispatched to exec.
func FirstSegmentArgv(cmd string) []string {
	seg := firstSegment(cmd)
	argv, err := Parse(seg)
	if err != nil || len(argv) == 0 {
		// Fallback: split the whole command on whitespace.
		argv, _ = Parse(cmd)
	}
	return argv
}

// firstSegment returns the substring of cmd up to (but not including)
// the first top-level shell operator: ;, |, &&, or ||. Characters
// inside single or double quotes are never treated as operators.
func firstSegment(cmd string) string {
	const (
		sNormal = iota
		sSingle
		sDouble
	)
	state := sNormal
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch state {
		case sSingle:
			if c == '\'' {
				state = sNormal
			}
		case sDouble:
			if c == '"' {
				state = sNormal
			} else if c == '\\' {
				i++ // skip the escaped character
			}
		case sNormal:
			switch c {
			case '\'':
				state = sSingle
			case '"':
				state = sDouble
			case '\\':
				i++ // skip the escaped character
			case ';':
				return cmd[:i]
			case '|':
				// Both | and || end the first segment.
				return cmd[:i]
			case '&':
				// && ends the first segment.
				if i+1 < len(cmd) && cmd[i+1] == '&' {
					return cmd[:i]
				}
			}
		}
	}
	return cmd
}

// Segments splits a shell command string into its top-level command
// segments. Segments are delimited by the operators ;, |, |&, ||, &&, a lone &
// (background) and a newline, when they appear outside single and double
// quotes. Empty segments (for example the one after a trailing ;) are
// dropped and each segment is trimmed.
//
// Like firstSegment this is a best-effort reading for the permission gate,
// not a shell parser: the shell is the authority at run time. It does not
// look inside command substitution, subshells or here-documents; see
// HasSubstitution for the first of those.
func Segments(cmd string) []string {
	const (
		sNormal = iota
		sSingle
		sDouble
	)
	var out []string
	state := sNormal
	start := 0
	flush := func(end int) {
		if seg := strings.TrimSpace(cmd[start:end]); seg != "" {
			out = append(out, seg)
		}
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch state {
		case sSingle:
			if c == '\'' {
				state = sNormal
			}
		case sDouble:
			if c == '"' {
				state = sNormal
			} else if c == '\\' {
				i++ // skip the escaped character
			}
		case sNormal:
			switch c {
			case '\'':
				state = sSingle
			case '"':
				state = sDouble
			case '\\':
				i++ // skip the escaped character
			case ';', '\n':
				flush(i)
				start = i + 1
			case '&':
				// Part of a redirection (2>&1, <&3, &>file), not an operator.
				if (i > 0 && (cmd[i-1] == '>' || cmd[i-1] == '<')) ||
					(i+1 < len(cmd) && cmd[i+1] == '>') {
					continue
				}
				flush(i)
				if i+1 < len(cmd) && cmd[i+1] == '&' { // &&
					i++
				}
				start = i + 1
			case '|':
				flush(i)
				// || and |& are one operator.
				if i+1 < len(cmd) && (cmd[i+1] == '|' || cmd[i+1] == '&') {
					i++
				}
				start = i + 1
			}
		}
	}
	if start < len(cmd) {
		flush(len(cmd))
	}
	return out
}

// HasSubstitution reports whether cmd contains command substitution
// ($(...) or backticks) or process substitution (<(...) / >(...)) outside
// single quotes. Those run further commands that Segments does not see.
func HasSubstitution(cmd string) bool {
	inSingle, inDouble := false, false
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			}
		case c == '\\':
			i++ // skip the escaped character
		case c == '\'' && !inDouble:
			inSingle = true
		case c == '"':
			inDouble = !inDouble
		case c == '`':
			return true
		case c == '$' && i+1 < len(cmd) && cmd[i+1] == '(':
			return true
		case (c == '<' || c == '>') && !inDouble && i+1 < len(cmd) && cmd[i+1] == '(':
			return true
		}
	}
	return false
}

// IsChained reports whether running cmd runs more than the one command
// the permission gate evaluates: it has more than one top-level segment,
// or it uses command or process substitution.
func IsChained(cmd string) bool {
	return len(Segments(cmd)) > 1 || HasSubstitution(cmd)
}
