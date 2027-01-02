// Package fsbuiltins implements the builtin filesystem tools for the
// builtin-filesystem-tools-01KR3N4P mission. It registers six tools:
//
//   - kenaz__read_file     — read a file's text content (WP01)
//   - kenaz__list_dir      — list a directory's entries (WP01)
//   - kenaz__glob          — glob match across a directory tree (WP01)
//   - kenaz__grep          — in-process regex search (WP02)
//   - kenaz__write_file    — atomic write to a path (WP03)
//   - kenaz__edit_file     — replace a substring in a file (WP03)
//   - kenaz__list_open_worklist — enumerate pending worklist items (WP04)
//
// All tools gate on the same Cedar fs.Gate flow. Read tools gate on
// OpRead, write tools on OpWrite. The edit_file tool additionally
// enforces that the file was read in the current session before editing
// (ErrEditWithoutRead).
//
// Per-session "read" state is held in a process-global ReadSet keyed by
// session ID. The chat runner (or dispatch adapter) is expected to call
// ReadSet.Add(sessionID, canonicalPath) after every successful
// kenaz__read_file call — the edit_file tool consults the set.
//
// DIRECTIVE_001: backend-only; no CGo, no GUI imports.
package fsbuiltins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
	corefs "github.com/kameas-ai/kenaz-harness/core/tools/fs"
	"github.com/kameas-ai/kenaz-harness/core/toolloop"
)

// Tool names — kenaz__ prefix is reserved for built-ins.
const (
	NameReadFile          = "kenaz__read_file"
	NameListDir           = "kenaz__list_dir"
	NameGlob              = "kenaz__glob"
	NameGrep              = "kenaz__grep"
	NameWriteFile         = "kenaz__write_file"
	NameEditFile          = "kenaz__edit_file"
	NameListOpenWorklist  = "kenaz__list_open_worklist"
)

// ErrEditWithoutRead is returned by edit_file when the canonical path
// was not previously returned by a read_file call in this session.
var ErrEditWithoutRead = errors.New("fsbuiltins: edit_file requires a prior read_file call for this path in the current session")

// ErrFSDenied is returned when the Gate denies access.
var ErrFSDenied = errors.New("fsbuiltins: filesystem access denied by policy")

// Options is the constructor config for all fs builtin tools.
type Options struct {
	// Gate is the Cedar permission gate. Required in production; may be
	// nil in tests (all paths are then permitted without policy check).
	Gate *corefs.Gate
	// ReadSet tracks per-session paths that have been read. Required for
	// edit_file enforcement.
	ReadSet *ReadSet
	// WorklistDir is the directory the worklist tool scans. When empty,
	// list_open_worklist returns an empty list.
	WorklistDir string
	// Enabled is the function consulted on every Call. When nil, all
	// calls are accepted. When the function returns false the tool
	// returns an "feature not enabled" error without touching the disk.
	ReadEnabled  func() bool
	WriteEnabled func() bool
}

// ReadSet is a process-global per-session set of canonical paths that
// have been read by the current session. edit_file requires a path to
// be in the set before accepting edits.
//
// ReadSet is safe for concurrent use.
type ReadSet struct {
	mu   sync.RWMutex
	data map[string]map[string]struct{} // sessionID → set[canonicalPath]
}

// NewReadSet returns an empty ReadSet.
func NewReadSet() *ReadSet {
	return &ReadSet{data: map[string]map[string]struct{}{}}
}

// noSessionSentinel is the map key used when the session ID is empty
// (e.g. in tests or non-session contexts). An empty sessionID should
// not silently skip enforcement; instead, all empty-session reads and
// edits share the same bucket.
const noSessionSentinel = "__no_session__"

func normalizeSessionID(id string) string {
	if id == "" {
		return noSessionSentinel
	}
	return id
}

// Add records that sessionID has read canonicalPath.
func (r *ReadSet) Add(sessionID, canonicalPath string) {
	if r == nil || canonicalPath == "" {
		return
	}
	sid := normalizeSessionID(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.data[sid] == nil {
		r.data[sid] = map[string]struct{}{}
	}
	r.data[sid][canonicalPath] = struct{}{}
}

// Has reports whether sessionID has previously read canonicalPath.
func (r *ReadSet) Has(sessionID, canonicalPath string) bool {
	if r == nil || canonicalPath == "" {
		return false
	}
	sid := normalizeSessionID(sessionID)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.data[sid] == nil {
		return false
	}
	_, ok := r.data[sid][canonicalPath]
	return ok
}

// Drop removes all entries for sessionID (called when a session ends).
func (r *ReadSet) Drop(sessionID string) {
	if r == nil {
		return
	}
	sid := normalizeSessionID(sessionID)
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.data, sid)
}

// sessionIDFromCtx extracts the session ID from context using the
// toolloop package's convention.
func sessionIDFromCtx(ctx context.Context) string {
	return toolloop.SessionIDFromContext(ctx)
}

// gateCheck calls the Gate for the given op and path. When Gate is nil
// the call is always permitted (test / nil-gate path). Returns the
// canonical path on success.
func gateCheck(ctx context.Context, gate *corefs.Gate, op corefs.Op, rawPath string) (string, error) {
	canonical, _, err := gateCheckPath(ctx, gate, op, rawPath)
	return canonical, err
}

// gateCheckPath is gateCheck that also returns the path to do I/O on:
// the location the gate judged (corefs.Gate.EvaluatePath — every link
// followed for a read; for a write only the parent directory resolved, so
// a leaf link is replaced, never written through). I/O on it means what
// is read or written is what was checked: a link retargeted after the
// check cannot redirect it, and the tools open it without following a link
// in any component (nofollow.go), so a directory swapped for a link after
// the check is refused too. With no gate it is the canonical path resolved
// the same way (corefs.ResolveFor).
func gateCheckPath(ctx context.Context, gate *corefs.Gate, op corefs.Op, rawPath string) (canonical, ioPath string, err error) {
	canonical, err = corefs.Canonicalize(rawPath)
	if err != nil {
		return "", "", fmt.Errorf("invalid path: %w", err)
	}
	if gate == nil {
		// No gate wired — permit unconditionally (test path).
		resolved, ok := corefs.ResolveFor(op, canonical)
		if !ok {
			return "", "", corefs.ErrUnresolvablePath
		}
		return canonical, resolved, nil
	}
	d, resolved, err := gate.EvaluatePath(ctx, op, canonical)
	if err != nil {
		return "", "", fmt.Errorf("gate: %w", err)
	}
	// cedar.Allow is the only permitting outcome; Deny and NotApplicable deny.
	if d.Outcome != cedar.Allow {
		return "", "", fmt.Errorf("%w: %s", ErrFSDenied, d.Reason)
	}
	if resolved == "" {
		return "", "", corefs.ErrUnresolvablePath
	}
	return canonical, resolved, nil
}

// ErrEditThroughLink is edit_file's refusal for a path that is a symlink.
var ErrEditThroughLink = errors.New("this file is a link; edit the file it points to directly")

// errResult returns a json.RawMessage encoding {"error": msg, "is_error": true}.
func errResult(msg string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"is_error":true,"error":%s}`, jsonString(msg)))
}

// okResult wraps a map/struct as a JSON result.
func okResult(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// jsonString returns msg as a JSON string literal.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ─── read_file ──────────────────────────────────────────────────────────────

// ReadFileTool implements kenaz__read_file.
type ReadFileTool struct {
	gate    *corefs.Gate
	readSet *ReadSet
	enabled func() bool
}

// NewReadFileTool constructs the read_file tool.
func NewReadFileTool(opts Options) *ReadFileTool {
	return &ReadFileTool{
		gate:    opts.Gate,
		readSet: opts.ReadSet,
		enabled: opts.ReadEnabled,
	}
}

func (t *ReadFileTool) Name() string { return NameReadFile }

func (t *ReadFileTool) Description() string {
	return "Read the full text content of a file. " +
		"Returns the file's contents as a UTF-8 string. " +
		"Large files are returned in full; use offset+limit args to page. " +
		"Required before edit_file can modify the file in the same session."
}

const readFileSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Absolute or relative path to the file to read."
    },
    "offset": {
      "type": "integer",
      "description": "0-based byte offset to start reading from (default 0)."
    },
    "limit": {
      "type": "integer",
      "description": "Maximum number of bytes to return (default: entire file)."
    }
  },
  "required": ["path"]
}`

func (t *ReadFileTool) InputSchema() json.RawMessage { return json.RawMessage(readFileSchema) }

type readFileArgs struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset"`
	Limit  int64  `json:"limit"`
}

type readFileResult struct {
	Content  string `json:"content"`
	ByteSize int64  `json:"byte_size"`
	Truncated bool  `json:"truncated"`
}

func (t *ReadFileTool) Call(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if t.enabled != nil && !t.enabled() {
		return errResult("read_file: FSReadEnabled is off"), nil
	}
	var args readFileArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return errResult("read_file: invalid args: " + err.Error()), nil
	}
	if args.Path == "" {
		return errResult("read_file: path is required"), nil
	}

	canonical, ioPath, err := gateCheckPath(ctx, t.gate, corefs.OpRead, args.Path)
	if err != nil {
		return errResult("read_file: " + err.Error()), nil
	}

	f, err := openCheckedForRead(ioPath)
	if err != nil {
		return errResult("read_file: " + err.Error()), nil
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return errResult("read_file: stat: " + err.Error()), nil
	}
	fileSize := stat.Size()

	if args.Offset > 0 {
		if _, err := f.Seek(args.Offset, io.SeekStart); err != nil {
			return errResult("read_file: seek: " + err.Error()), nil
		}
	}

	var reader io.Reader = f
	truncated := false
	if args.Limit > 0 {
		remaining := fileSize - args.Offset
		if args.Limit < remaining {
			reader = io.LimitReader(f, args.Limit)
			truncated = true
		}
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		return errResult("read_file: read: " + err.Error()), nil
	}

	// Record the read so edit_file can verify prior-read.
	sessionID := sessionIDFromCtx(ctx)
	if t.readSet != nil {
		t.readSet.Add(sessionID, canonical)
	}

	return okResult(readFileResult{
		Content:   string(data),
		ByteSize:  fileSize,
		Truncated: truncated,
	}), nil
}

// ─── list_dir ───────────────────────────────────────────────────────────────

// ListDirTool implements kenaz__list_dir.
type ListDirTool struct {
	gate    *corefs.Gate
	enabled func() bool
}

// NewListDirTool constructs the list_dir tool.
func NewListDirTool(opts Options) *ListDirTool {
	return &ListDirTool{gate: opts.Gate, enabled: opts.ReadEnabled}
}

func (t *ListDirTool) Name() string { return NameListDir }

func (t *ListDirTool) Description() string {
	return "List entries in a directory. " +
		"Returns name, type (file/dir/symlink), and size for each entry. " +
		"Use recursive=true to walk subdirectories."
}

const listDirSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Absolute or relative path to the directory."
    },
    "recursive": {
      "type": "boolean",
      "description": "When true, walks subdirectories recursively (default false)."
    },
    "max_entries": {
      "type": "integer",
      "description": "Maximum number of entries to return (default 1000)."
    }
  },
  "required": ["path"]
}`

func (t *ListDirTool) InputSchema() json.RawMessage { return json.RawMessage(listDirSchema) }

type listDirArgs struct {
	Path       string `json:"path"`
	Recursive  bool   `json:"recursive"`
	MaxEntries int    `json:"max_entries"`
}

type dirEntry struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Size    int64  `json:"size"`
	Path    string `json:"path"`
}

type listDirResult struct {
	Entries   []dirEntry `json:"entries"`
	Truncated bool       `json:"truncated"`
	// Note reports harness state directories a recursive listing skipped,
	// and entries a path forbid kept out of the listing.
	Note string `json:"note,omitempty"`
}

func (t *ListDirTool) Call(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if t.enabled != nil && !t.enabled() {
		return errResult("list_dir: FSReadEnabled is off"), nil
	}
	var args listDirArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return errResult("list_dir: invalid args: " + err.Error()), nil
	}
	if args.Path == "" {
		return errResult("list_dir: path is required"), nil
	}
	if args.MaxEntries <= 0 {
		args.MaxEntries = 1000
	}

	shownRoot, ioPath, err := gateCheckPath(ctx, t.gate, corefs.OpRead, args.Path)
	if err != nil {
		return errResult("list_dir: " + err.Error()), nil
	}
	// Walk the location the gate judged, opened without following a link
	// in any component; entry paths are relative to it.
	canonical := ioPath
	root, err := openDirNoFollow(canonical, false)
	if err != nil {
		if args.Recursive && !errors.Is(err, ErrPathChanged) {
			// The filepath.WalkDir this replaced skipped an unreadable
			// root and listed nothing.
			return okResult(listDirResult{}), nil
		}
		return errResult("list_dir: " + err.Error()), nil
	}
	defer root.Close()

	var entries []dirEntry
	truncated := false
	state := stateSkipperFor(t.gate, root)
	policy := policySkipperFor(ctx, t.gate, canonical, shownRoot)

	if args.Recursive {
		err = walkNoFollow(root, canonical, state.skip, func(path string, d fs.DirEntry, parent *os.File) error {
			if len(entries) >= args.MaxEntries {
				truncated = true
				return filepath.SkipAll
			}
			if policy.forbidsEntry(path, d) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			entries = append(entries, toDirEntry(path, canonical, d, parent))
			return nil
		})
	} else {
		rawEntries, readErr := readDirSorted(root)
		if readErr != nil {
			return errResult("list_dir: " + readErr.Error()), nil
		}
		for _, d := range rawEntries {
			if len(entries) >= args.MaxEntries {
				truncated = true
				break
			}
			fullPath := filepath.Join(canonical, d.Name())
			if policy.forbidsEntry(fullPath, d) {
				continue
			}
			entries = append(entries, toDirEntry(fullPath, canonical, d, root))
		}
	}

	if err != nil {
		return errResult("list_dir: walk: " + err.Error()), nil
	}

	show := func(p string) string { return underShown(p, canonical, shownRoot) }
	return okResult(listDirResult{Entries: entries, Truncated: truncated, Note: joinNotes(state.note(show), policy.note())}), nil
}

// toDirEntry describes d, an entry of the opened directory parent. Its
// size is read relative to parent without following a link (lsizeInDir),
// not by path, so a swapped directory cannot make it report another
// file's size.
func toDirEntry(path, root string, d fs.DirEntry, parent *os.File) dirEntry {
	rel, _ := filepath.Rel(root, path)
	typ := "file"
	if d.IsDir() {
		typ = "dir"
	} else if d.Type()&fs.ModeSymlink != 0 {
		typ = "symlink"
	}
	size, _ := lsizeInDir(parent, d.Name())
	return dirEntry{
		Name: d.Name(),
		Type: typ,
		Size: size,
		Path: rel,
	}
}

// ─── glob ───────────────────────────────────────────────────────────────────

// GlobTool implements kenaz__glob.
type GlobTool struct {
	gate    *corefs.Gate
	enabled func() bool
}

// NewGlobTool constructs the glob tool.
func NewGlobTool(opts Options) *GlobTool {
	return &GlobTool{gate: opts.Gate, enabled: opts.ReadEnabled}
}

func (t *GlobTool) Name() string { return NameGlob }

func (t *GlobTool) Description() string {
	return "Find files matching a glob pattern relative to a base directory. " +
		"Pattern supports *, **, ?, and character classes. " +
		"Returns absolute paths of matching files."
}

const globSchema = `{
  "type": "object",
  "properties": {
    "pattern": {
      "type": "string",
      "description": "Glob pattern (e.g. '**/*.go', 'src/*.ts'). ** matches any number of path segments."
    },
    "base_dir": {
      "type": "string",
      "description": "Directory to root the search (default: current working directory)."
    },
    "max_results": {
      "type": "integer",
      "description": "Maximum number of results to return (default 500)."
    }
  },
  "required": ["pattern"]
}`

func (t *GlobTool) InputSchema() json.RawMessage { return json.RawMessage(globSchema) }

type globArgs struct {
	Pattern    string `json:"pattern"`
	BaseDir    string `json:"base_dir"`
	MaxResults int    `json:"max_results"`
}

type globResult struct {
	Matches   []string `json:"matches"`
	Truncated bool     `json:"truncated"`
	// Note reports harness state directories the walk skipped, and entries
	// a path forbid kept it out of.
	Note string `json:"note,omitempty"`
}

func (t *GlobTool) Call(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if t.enabled != nil && !t.enabled() {
		return errResult("glob: FSReadEnabled is off"), nil
	}
	var args globArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return errResult("glob: invalid args: " + err.Error()), nil
	}
	if args.Pattern == "" {
		return errResult("glob: pattern is required"), nil
	}
	if args.MaxResults <= 0 {
		args.MaxResults = 500
	}
	root, rel, err := splitGlobRoot(args.Pattern, args.BaseDir)
	if err != nil {
		return errResult("glob: " + err.Error()), nil
	}

	// Gate the longest literal prefix of the pattern, not the base
	// directory it happens to be evaluated from: glob(/home/*) asks to
	// read /home, not / (E2E-4).
	shown, ioPath, err := gateCheckPath(ctx, t.gate, corefs.OpRead, root)
	if err != nil {
		return errResult("glob: " + err.Error()), nil
	}
	// Walk the location the gate judged, opened without following a link
	// in any component; report matches under the path the caller named.
	canonical := ioPath
	rootDir, err := openDirNoFollow(canonical, false)
	if err != nil {
		if errors.Is(err, ErrPathChanged) {
			return errResult("glob: " + err.Error()), nil
		}
		// A root that does not exist or cannot be read matches nothing,
		// as the filepath.WalkDir this replaced reported it.
		return okResult(globResult{}), nil
	}
	defer rootDir.Close()

	var matches []string
	truncated := false
	// Without "**" a pattern of N segments can only match at depth N, so
	// the walk need not descend further (glob(/home/*) must not walk the
	// whole of /home to list its top level).
	maxDepth := -1
	if !strings.Contains(rel, "**") {
		maxDepth = len(strings.Split(filepath.ToSlash(rel), "/"))
	}

	state := stateSkipperFor(t.gate, rootDir)
	policy := policySkipperFor(ctx, t.gate, canonical, shown)
	err = walkNoFollow(rootDir, canonical, state.skip, func(path string, d fs.DirEntry, _ *os.File) error {
		relPath, relErr := filepath.Rel(canonical, path)
		if relErr != nil {
			relPath = path
		}
		if d.IsDir() {
			if maxDepth >= 0 && len(strings.Split(filepath.ToSlash(relPath), "/")) >= maxDepth {
				return filepath.SkipDir
			}
			if policy.forbids(path) {
				return filepath.SkipDir
			}
			return nil // only match files
		}
		if len(matches) >= args.MaxResults {
			truncated = true
			return filepath.SkipAll
		}
		matched, matchErr := matchGlob(rel, relPath)
		if matchErr != nil {
			return matchErr
		}
		// Judged only once matched: an unmatched file is neither read nor
		// reported.
		if matched && !policy.forbidsEntry(path, d) {
			matches = append(matches, filepath.Join(shown, relPath))
		}
		return nil
	})
	if err != nil {
		return errResult("glob: walk: " + err.Error()), nil
	}

	sort.Strings(matches)
	show := func(p string) string { return underShown(p, canonical, shown) }
	return okResult(globResult{Matches: matches, Truncated: truncated, Note: joinNotes(state.note(show), policy.note())}), nil
}

// splitGlobRoot splits a glob into the directory to walk (the base
// directory joined with the pattern's longest literal prefix) and the
// remaining pattern relative to it. An absolute (or "~"-rooted)
// pattern ignores baseDir; a relative one is rooted at baseDir, or at
// the working directory when baseDir is empty. A pattern with no
// wildcard at all names one file: root is its directory, rel its name.
func splitGlobRoot(pattern, baseDir string) (root, rel string, err error) {
	p := filepath.ToSlash(pattern)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "/") {
		baseDir = ""
		if strings.HasPrefix(p, "~") {
			baseDir, p = "~", strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/")
		} else {
			baseDir, p = "/", strings.TrimPrefix(p, "/")
		}
	}
	if baseDir == "" {
		if baseDir, err = os.Getwd(); err != nil {
			return "", "", fmt.Errorf("getwd: %w", err)
		}
	}
	segs := strings.Split(p, "/")
	i := 0
	for i < len(segs) && !hasGlobMeta(segs[i]) {
		i++
	}
	if i == len(segs) {
		// No wildcard: the last segment is the file to match.
		i = len(segs) - 1
	}
	root = filepath.Join(append([]string{baseDir}, segs[:i]...)...)
	rel = strings.Join(segs[i:], "/")
	if rel == "" {
		return "", "", errors.New("pattern is empty")
	}
	return root, rel, nil
}

// hasGlobMeta reports whether a pattern segment contains a wildcard.
func hasGlobMeta(seg string) bool {
	return strings.ContainsAny(seg, "*?[\\")
}

// matchGlob matches a path against a glob pattern, supporting ** as a
// multi-segment wildcard. Uses filepath.Match for single-segment
// matching and a manual walk for ** patterns.
func matchGlob(pattern, path string) (bool, error) {
	// Normalise separators.
	pattern = filepath.ToSlash(pattern)
	path = filepath.ToSlash(path)

	if !strings.Contains(pattern, "**") {
		// Simple case: delegate to filepath.Match.
		matched, err := filepath.Match(filepath.FromSlash(pattern), filepath.FromSlash(path))
		return matched, err
	}

	// ** matching: split both into segments and match segment-by-segment,
	// treating ** as "zero or more segments."
	return matchDoublestar(strings.Split(pattern, "/"), strings.Split(path, "/")), nil
}

func matchDoublestar(pats, segs []string) bool {
	pi, si := 0, 0
	for pi < len(pats) && si < len(segs) {
		if pats[pi] == "**" {
			// ** can consume 0 or more segments.
			pi++
			if pi == len(pats) {
				return true // trailing ** matches everything
			}
			// Try matching the rest of the pattern against every suffix.
			for k := si; k <= len(segs); k++ {
				if matchDoublestar(pats[pi:], segs[k:]) {
					return true
				}
			}
			return false
		}
		ok, err := filepath.Match(pats[pi], segs[si])
		if err != nil || !ok {
			return false
		}
		pi++
		si++
	}
	// Consume any trailing ** patterns.
	for pi < len(pats) && pats[pi] == "**" {
		pi++
	}
	return pi == len(pats) && si == len(segs)
}

// ─── grep ───────────────────────────────────────────────────────────────────

// GrepTool implements kenaz__grep using an internal walker (no ripgrep).
type GrepTool struct {
	gate    *corefs.Gate
	enabled func() bool
}

// NewGrepTool constructs the grep tool.
func NewGrepTool(opts Options) *GrepTool {
	return &GrepTool{gate: opts.Gate, enabled: opts.ReadEnabled}
}

func (t *GrepTool) Name() string { return NameGrep }

func (t *GrepTool) Description() string {
	return "Search for a regex pattern in files under a directory. " +
		"Uses an internal walker — does not shell out to ripgrep or grep. " +
		"Returns matching lines with file path and line number."
}

const grepSchema = `{
  "type": "object",
  "properties": {
    "pattern": {
      "type": "string",
      "description": "Go RE2 regular expression to search for."
    },
    "path": {
      "type": "string",
      "description": "File or directory to search. Directories are walked recursively."
    },
    "include": {
      "type": "string",
      "description": "Optional glob pattern to restrict which files are searched (e.g. '*.go')."
    },
    "case_insensitive": {
      "type": "boolean",
      "description": "When true, match is case-insensitive (default false)."
    },
    "max_results": {
      "type": "integer",
      "description": "Maximum number of matching lines to return (default 200)."
    }
  },
  "required": ["pattern", "path"]
}`

func (t *GrepTool) InputSchema() json.RawMessage { return json.RawMessage(grepSchema) }

type grepArgs struct {
	Pattern         string `json:"pattern"`
	Path            string `json:"path"`
	Include         string `json:"include"`
	CaseInsensitive bool   `json:"case_insensitive"`
	MaxResults      int    `json:"max_results"`
}

type grepMatch struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Content string `json:"content"`
}

type grepResult struct {
	Matches   []grepMatch `json:"matches"`
	Truncated bool        `json:"truncated"`
	// SkippedLinks counts in-tree links to files outside the grep root
	// that were not read because the per-call cap on judging them
	// (maxOutsideLinkChecks) was reached; Note says so in words.
	SkippedLinks int    `json:"skipped_links,omitempty"`
	Note         string `json:"note,omitempty"`
}

// maxOutsideLinkChecks caps how many in-tree links to files outside the
// grep root one grep call sends to the gate (each may prompt). Links past
// the cap are skipped and counted, so a tree full of links out (a pnpm
// store, a monorepo) cannot raise a prompt storm.
const maxOutsideLinkChecks = 3

func (t *GrepTool) Call(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if t.enabled != nil && !t.enabled() {
		return errResult("grep: FSReadEnabled is off"), nil
	}
	var args grepArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return errResult("grep: invalid args: " + err.Error()), nil
	}
	if args.Pattern == "" {
		return errResult("grep: pattern is required"), nil
	}
	if args.Path == "" {
		return errResult("grep: path is required"), nil
	}
	if args.MaxResults <= 0 {
		args.MaxResults = 200
	}

	reStr := args.Pattern
	if args.CaseInsensitive {
		reStr = "(?i)" + reStr
	}
	re, err := regexp.Compile(reStr)
	if err != nil {
		return errResult("grep: invalid pattern: " + err.Error()), nil
	}

	shown, canonical, err := gateCheckPath(ctx, t.gate, corefs.OpRead, args.Path)
	if err != nil {
		return errResult("grep: " + err.Error()), nil
	}
	// canonical is the location the gate judged (walked and read);
	// matches are reported under shown, the path the caller named.
	display := func(p string) string {
		if rel, err := filepath.Rel(canonical, p); err == nil {
			return filepath.Join(shown, rel)
		}
		return p
	}

	var matches []grepMatch
	truncated := false

	grepData := func(filePath string, data []byte) {
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if len(matches) >= args.MaxResults {
				truncated = true
				return
			}
			if re.MatchString(line) {
				matches = append(matches, grepMatch{
					File:    display(filePath),
					Line:    i + 1,
					Content: line,
				})
			}
		}
	}
	// grepHandle reads an opened file and greps it; an unreadable file is
	// skipped, as before.
	grepHandle := func(filePath string, f *os.File) {
		data, readErr := io.ReadAll(f)
		_ = f.Close()
		if readErr == nil {
			grepData(filePath, data)
		}
	}

	// The root is opened without following a link in any component: a
	// directory swapped for a link after the gate's check is refused.
	rootF, openErr := openCheckedForRead(canonical)
	if openErr != nil {
		if errors.Is(openErr, ErrPathChanged) {
			return errResult("grep: " + openErr.Error()), nil
		}
		return errResult("grep: stat: " + openErr.Error()), nil
	}
	info, statErr := rootF.Stat()
	if statErr != nil {
		_ = rootF.Close()
		return errResult("grep: stat: " + statErr.Error()), nil
	}

	if !info.IsDir() {
		grepHandle(canonical, rootF)
		return okResult(grepResult{Matches: matches, Truncated: truncated}), nil
	}
	defer rootF.Close()

	outsideChecked, outsideSkipped := 0, 0
	state := stateSkipperFor(t.gate, rootF)
	policy := policySkipperFor(ctx, t.gate, canonical, shown)
	walkErr := walkNoFollow(rootF, canonical, state.skip, func(path string, d fs.DirEntry, parent *os.File) error {
		if d.IsDir() {
			if policy.forbids(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if truncated {
			return filepath.SkipAll
		}
		if args.Include != "" {
			matched, _ := filepath.Match(args.Include, d.Name())
			if !matched {
				return nil
			}
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// grep has always read the file an in-tree link points to.
			// Resolve it first: a link to anything but a regular file is
			// skipped without asking. A target inside the root grep was
			// allowed on is read with no new check — the same judgement
			// as a regular file in the tree. Only a target that leaves
			// the tree is judged by the gate as a read of its own, at
			// most maxOutsideLinkChecks times per call.
			if grepLinkHook != nil {
				grepLinkHook("resolve", path)
			}
			target, ok := corefs.ResolveFor(corefs.OpRead, path)
			if !ok {
				return nil
			}
			if li, lerr := os.Lstat(target); lerr != nil || !li.Mode().IsRegular() {
				return nil // a directory, device, dangling or looping link
			}
			// A target in harness state is never read on the root's
			// judgement, even when the state dir sits inside the tree.
			if !insideDir(target, canonical) || (state != nil && t.gate.InsideState(target)) {
				if outsideChecked >= maxOutsideLinkChecks {
					outsideSkipped++
					return nil
				}
				outsideChecked++
				_, judged, gerr := gateCheckPath(ctx, t.gate, corefs.OpRead, display(path))
				if gerr != nil {
					return nil // denied or unresolvable: skipped
				}
				target = judged
			} else if policy.forbidsTarget(path, target) {
				// Judged on the exact target opened below: the link is
				// resolved once, so a retarget cannot slip a forbidden
				// file past a check made on an earlier resolution.
				return nil
			}
			if grepLinkHook != nil {
				grepLinkHook("open", path)
			}
			f, oerr := openCheckedForRead(target)
			if oerr != nil {
				return nil
			}
			if fi, serr := f.Stat(); serr != nil || !fi.Mode().IsRegular() {
				_ = f.Close()
				return nil
			}
			grepHandle(path, f)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // a FIFO or device would block or never end
		}
		if policy.forbids(path) {
			return nil
		}
		f, oerr := openInDir(parent, d.Name(), os.O_RDONLY, 0)
		if oerr != nil {
			return nil // unreadable, or swapped for a link: skipped, not followed
		}
		grepHandle(path, f)
		return nil
	})
	if walkErr != nil {
		return errResult("grep: walk: " + walkErr.Error()), nil
	}

	res := grepResult{Matches: matches, Truncated: truncated}
	res.Note = joinNotes(state.note(display), policy.note())
	if outsideSkipped > 0 {
		res.SkippedLinks = outsideSkipped
		what := "links pointing outside %s were skipped"
		if outsideSkipped == 1 {
			what = "link pointing outside %s was skipped"
		}
		linkNote := fmt.Sprintf("%d "+what+"; grep a link's target directly to search it", outsideSkipped, shown)
		if res.Note != "" {
			res.Note += "; "
		}
		res.Note += linkNote
	}
	return okResult(res), nil
}

// stateSkipperFor is newStateSkipper for a possibly nil gate (no gate: no
// state directories to skip).
func stateSkipperFor(gate *corefs.Gate, root *os.File) *stateSkipper {
	if gate == nil {
		return nil
	}
	return newStateSkipper(gate, root)
}

// underShown re-roots p (below the resolved root) under the caller's
// spelling of the root.
func underShown(p, root, shown string) string {
	if rel, err := filepath.Rel(root, p); err == nil {
		return filepath.Join(shown, rel)
	}
	return p
}

// insideDir reports whether p is dir or lies below it (both cleaned,
// resolved paths).
func insideDir(p, dir string) bool {
	if p == dir {
		return true
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ─── write_file ─────────────────────────────────────────────────────────────

// WriteFileTool implements kenaz__write_file with atomic-write pattern.
type WriteFileTool struct {
	gate    *corefs.Gate
	enabled func() bool
}

// NewWriteFileTool constructs the write_file tool.
func NewWriteFileTool(opts Options) *WriteFileTool {
	return &WriteFileTool{gate: opts.Gate, enabled: opts.WriteEnabled}
}

func (t *WriteFileTool) Name() string { return NameWriteFile }

func (t *WriteFileTool) Description() string {
	return "Write content to a file, replacing its entire content atomically. " +
		"Creates the file and any missing parent directories. " +
		"Uses a tmp-file-then-rename pattern for crash safety."
}

const writeFileSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Absolute or relative path to the file to write."
    },
    "content": {
      "type": "string",
      "description": "The content to write (UTF-8)."
    },
    "mode": {
      "type": "integer",
      "description": "File permission bits in octal (default 0644)."
    }
  },
  "required": ["path", "content"]
}`

func (t *WriteFileTool) InputSchema() json.RawMessage { return json.RawMessage(writeFileSchema) }

type writeFileArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Mode    int    `json:"mode"`
}

type writeFileResult struct {
	Written int64  `json:"written"`
	Path    string `json:"path"`
}

func (t *WriteFileTool) Call(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if t.enabled != nil && !t.enabled() {
		return errResult("write_file: FSWriteEnabled is off"), nil
	}
	var args writeFileArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return errResult("write_file: invalid args: " + err.Error()), nil
	}
	if args.Path == "" {
		return errResult("write_file: path is required"), nil
	}
	if args.Mode == 0 {
		args.Mode = 0o644
	}

	canonical, ioPath, err := gateCheckPath(ctx, t.gate, corefs.OpWrite, args.Path)
	if err != nil {
		return errResult("write_file: " + err.Error()), nil
	}

	if err := atomicWrite(ioPath, []byte(args.Content), fs.FileMode(args.Mode)); err != nil {
		return errResult("write_file: " + err.Error() + identityHint(err)), nil
	}
	// Read the file back through the same path the read tools use. A
	// write is only reported as done when read_file / list_dir / glob
	// will find it there (E2E-2): "OK" for a file the associate cannot
	// then see is the failure mode, not a success.
	if err := verifyWritten(ioPath, int64(len(args.Content))); err != nil {
		return errResult("write_file: " + err.Error()), nil
	}

	return okResult(writeFileResult{Written: int64(len(args.Content)), Path: canonical}), nil
}

// verifyWritten confirms canonical is now a regular file of size n that
// this process can open for reading (no-follow, as the read tools open it).
func verifyWritten(canonical string, n int64) error {
	f, err := openCheckedForRead(canonical)
	if err != nil {
		return fmt.Errorf("written file is not readable back: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("written file is not readable back: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != n {
		return fmt.Errorf("written file read back as %s with %d bytes, expected a %d-byte regular file", info.Mode().Type(), info.Size(), n)
	}
	return nil
}

// identityHint appends which account the harness writes as when err is
// a permission failure, so "permission denied" on /home/<someone>
// explains itself: on a workbench the served harness runs as its own
// service user whose HOME is its state directory, not the associate's.
func identityHint(err error) string {
	if !errors.Is(err, fs.ErrPermission) {
		return ""
	}
	who := "the harness process"
	if u, uerr := user.Current(); uerr == nil && u.Username != "" {
		who = "user " + u.Username
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return " (the harness writes as " + who + ")"
	}
	return " (the harness writes as " + who + ", HOME=" + home + ")"
}

// ─── edit_file ──────────────────────────────────────────────────────────────

// EditFileTool implements kenaz__edit_file. Enforces that the path was
// read in the current session before accepting an edit.
type EditFileTool struct {
	gate    *corefs.Gate
	readSet *ReadSet
	enabled func() bool
}

// NewEditFileTool constructs the edit_file tool.
func NewEditFileTool(opts Options) *EditFileTool {
	return &EditFileTool{
		gate:    opts.Gate,
		readSet: opts.ReadSet,
		enabled: opts.WriteEnabled,
	}
}

func (t *EditFileTool) Name() string { return NameEditFile }

func (t *EditFileTool) Description() string {
	return "Replace an exact substring in a file with new text. " +
		"Requires a prior read_file call for the same path in the current session. " +
		"Returns an error if old_str appears more than once (ambiguous match) or not at all."
}

const editFileSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Absolute or relative path to the file to edit."
    },
    "old_str": {
      "type": "string",
      "description": "Exact substring to find and replace. Must appear exactly once."
    },
    "new_str": {
      "type": "string",
      "description": "Replacement text."
    }
  },
  "required": ["path", "old_str", "new_str"]
}`

func (t *EditFileTool) InputSchema() json.RawMessage { return json.RawMessage(editFileSchema) }

type editFileArgs struct {
	Path   string `json:"path"`
	OldStr string `json:"old_str"`
	NewStr string `json:"new_str"`
}

type editFileResult struct {
	Written int64  `json:"written"`
	Path    string `json:"path"`
}

func (t *EditFileTool) Call(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if t.enabled != nil && !t.enabled() {
		return errResult("edit_file: FSWriteEnabled is off"), nil
	}
	var args editFileArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return errResult("edit_file: invalid args: " + err.Error()), nil
	}
	if args.Path == "" {
		return errResult("edit_file: path is required"), nil
	}

	// Validate path and check write permission.
	canonical, ioPath, err := gateCheckPath(ctx, t.gate, corefs.OpWrite, args.Path)
	if err != nil {
		return errResult("edit_file: " + err.Error()), nil
	}

	// Enforce ErrEditWithoutRead.
	sessionID := sessionIDFromCtx(ctx)
	if t.readSet != nil && !t.readSet.Has(sessionID, canonical) {
		return errResult(ErrEditWithoutRead.Error()), nil
	}

	// Never read or write through a link: the gate judged the link's own
	// location (resolveFor), not wherever it points. The file is opened
	// without following a link in any component (openNoFollow: a leaf
	// link is ErrEditThroughLink, a swapped directory ErrPathChanged), and
	// its content and mode come from that one handle, so a link swapped in
	// after the gate's check cannot feed another file's content into this
	// edit.
	f, err := openNoFollow(ioPath)
	if err != nil {
		if errors.Is(err, ErrEditThroughLink) || errors.Is(err, ErrPathChanged) {
			return errResult("edit_file: " + err.Error()), nil
		}
		return errResult("edit_file: read: " + err.Error()), nil
	}
	existing, err := io.ReadAll(f)
	info, serr := f.Stat()
	_ = f.Close()
	if err != nil {
		return errResult("edit_file: read: " + err.Error()), nil
	}
	if serr != nil {
		return errResult("edit_file: stat: " + serr.Error()), nil
	}
	content := string(existing)

	// Count occurrences.
	count := strings.Count(content, args.OldStr)
	if count == 0 {
		return errResult("edit_file: old_str not found in file"), nil
	}
	if count > 1 {
		return errResult(fmt.Sprintf("edit_file: old_str appears %d times (must be unique)", count)), nil
	}

	// Apply replacement.
	newContent := strings.Replace(content, args.OldStr, args.NewStr, 1)

	version := &editVersion{info: info, data: existing}
	if err := atomicWriteVersion(ioPath, []byte(newContent), info.Mode(), version); err != nil {
		return errResult("edit_file: " + err.Error()), nil
	}

	return okResult(editFileResult{Written: int64(len(newContent)), Path: canonical}), nil
}

// ─── list_open_worklist ─────────────────────────────────────────────────────

// ListOpenWorklistTool implements kenaz__list_open_worklist.
// It scans a YAML/JSON worklist directory for pending items and returns
// them. When the worklist is empty it also returns a loop-refusal hint.
type ListOpenWorklistTool struct {
	worklistDir string
	enabled     func() bool
}

// NewListOpenWorklistTool constructs the list_open_worklist tool.
func NewListOpenWorklistTool(opts Options) *ListOpenWorklistTool {
	return &ListOpenWorklistTool{
		worklistDir: opts.WorklistDir,
		enabled:     opts.ReadEnabled,
	}
}

func (t *ListOpenWorklistTool) Name() string { return NameListOpenWorklist }

func (t *ListOpenWorklistTool) Description() string {
	return "List pending items in the session worklist. " +
		"Returns items with status 'open' or 'in_progress'. " +
		"When the worklist is empty, returns a loop-refusal hint — " +
		"the model MUST stop and ask the user for the next task rather than inventing work."
}

const listOpenWorklistSchema = `{
  "type": "object",
  "properties": {
    "filter_status": {
      "type": "string",
      "description": "Filter to items with this status (default: open and in_progress)."
    }
  }
}`

func (t *ListOpenWorklistTool) InputSchema() json.RawMessage {
	return json.RawMessage(listOpenWorklistSchema)
}

type worklistArgs struct {
	FilterStatus string `json:"filter_status"`
}

type worklistItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

type worklistResult struct {
	Items       []worklistItem `json:"items"`
	LoopRefusal string         `json:"loop_refusal,omitempty"`
}

func (t *ListOpenWorklistTool) Call(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if t.enabled != nil && !t.enabled() {
		return errResult("list_open_worklist: FSReadEnabled is off"), nil
	}

	var args worklistArgs
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &args)
	}

	items, err := t.loadItems(ctx)
	if err != nil {
		return errResult("list_open_worklist: " + err.Error()), nil
	}

	// Filter.
	var filtered []worklistItem
	for _, item := range items {
		if args.FilterStatus != "" {
			if item.Status == args.FilterStatus {
				filtered = append(filtered, item)
			}
		} else {
			if item.Status == "open" || item.Status == "in_progress" {
				filtered = append(filtered, item)
			}
		}
	}

	result := worklistResult{Items: filtered}
	if len(filtered) == 0 {
		result.LoopRefusal = "The worklist is empty. Stop and ask the user for the next task — do not invent or assume additional work."
	}

	return okResult(result), nil
}

func (t *ListOpenWorklistTool) loadItems(_ context.Context) ([]worklistItem, error) {
	if t.worklistDir == "" {
		return nil, nil
	}

	entries, err := os.ReadDir(t.worklistDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var items []worklistItem
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".json") && !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(t.worklistDir, name))
		if readErr != nil {
			continue
		}
		var item worklistItem
		if strings.HasSuffix(name, ".json") {
			if err := json.Unmarshal(data, &item); err == nil {
				items = append(items, item)
			}
		}
		// YAML parsing would need a dependency; for now accept JSON only
		// and leave YAML as a no-op (documented limitation).
	}

	return items, nil
}

// compile-time BuiltinTool interface assertions.
var (
	_ toolloop.BuiltinTool = (*ReadFileTool)(nil)
	_ toolloop.BuiltinTool = (*ListDirTool)(nil)
	_ toolloop.BuiltinTool = (*GlobTool)(nil)
	_ toolloop.BuiltinTool = (*GrepTool)(nil)
	_ toolloop.BuiltinTool = (*WriteFileTool)(nil)
	_ toolloop.BuiltinTool = (*EditFileTool)(nil)
	_ toolloop.BuiltinTool = (*ListOpenWorklistTool)(nil)
)
