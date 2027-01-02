package fs

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	cedarlib "github.com/cedar-policy/cedar-go"
	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
)

// Op identifies whether a filesystem gate call is a read or a write.
type Op string

const (
	OpRead  Op = "read"
	OpWrite Op = "write"
)

// PromptResponse is the outcome of a user-facing permission prompt.
type PromptResponse int

const (
	// PromptDeny means the user rejected the request.
	PromptDeny PromptResponse = iota
	// PromptAllowOnce means the user granted a single-use transient grant.
	PromptAllowOnce
	// PromptAllowExact means the user granted a persistent grant for this
	// exact canonical path.
	PromptAllowExact
	// PromptAllowDirectory means the user granted a persistent grant for
	// the parent directory and everything below it.
	PromptAllowDirectory
	// PromptAllowDirectoryReadWrite is PromptAllowDirectory plus, when the
	// prompted op was a write, a read grant for the same directory —
	// reading back what was just written is the usual next step (E2E-1).
	// For a read prompt it is identical to PromptAllowDirectory: a read
	// prompt never widens to writes.
	PromptAllowDirectoryReadWrite
)

// PromptSurface carries the context the permission modal needs to
// render a meaningful explanation for the user.
type PromptSurface struct {
	// Op is "read" or "write".
	Op Op
	// CanonicalPath is the cleaned, absolute target path.
	CanonicalPath string
	// IsDangerous is true when the path is in the dangerous-tier list.
	IsDangerous bool
	// DangerCopy is the hazard-banner text when IsDangerous is true.
	DangerCopy string
	// IsInsideRecipeDir is true when the path falls inside a
	// recipe-declared allowed directory.
	IsInsideRecipeDir bool
	// ParentMissing is true for a write whose parent directory does not
	// exist yet, i.e. the write creates a new directory. The modal
	// defaults its Allow-always scope to "this directory and below" for
	// these: the first file written into a new directory is rarely the
	// last (E2E-1).
	ParentMissing bool
	// Privileged, when non-empty, is the banner text explaining that the
	// path is (or a directory grant here would include) the harness's own
	// state directory (E2E-3). See GateOptions.StateDirs.
	Privileged string
	// ResolvedPath is where CanonicalPath really lands (symlinks of its
	// existing prefix resolved); it keys the registry's allow-once cache.
	ResolvedPath string
	// CheckedPath / CheckedDir are the check-time resolutions grants bind
	// (see cedar.FSPromptSurface); "" when the path could not be resolved.
	CheckedPath string
	CheckedDir  string
}

// Prompter is the interface the gate calls to surface an interactive
// permission prompt. In production this is wired to the frontend RPC
// surface (WP02). Tests inject a stub.
//
// Dangerous-tier paths MUST NOT return PromptAllowExact or
// PromptAllowDirectory when the caller has not set AllowDangerousPersist
// in the GateOptions — the gate enforces this constraint regardless of
// what Prompt returns.
type Prompter interface {
	Prompt(ctx context.Context, s PromptSurface) (PromptResponse, error)
}

// NoOpPrompter is the default Prompter used when no frontend is
// connected. It always returns PromptDeny so unattended runs are safe.
type NoOpPrompter struct{}

// Prompt implements Prompter.
func (NoOpPrompter) Prompt(_ context.Context, _ PromptSurface) (PromptResponse, error) {
	return PromptDeny, nil
}

// GateOptions configures a Gate instance.
type GateOptions struct {
	// Engine is the cedar policy engine. Required.
	Engine cedar.Gate
	// PolicyDir is the directory where generated .cedar snippets are
	// written on AllowAlways decisions. When empty, snippet persistence
	// is disabled (transient grants still work).
	PolicyDir string
	// Prompter is the interactive permission surface. Defaults to
	// NoOpPrompter when nil.
	Prompter Prompter
	// AllowDangerousPersist enables "Allow always" for dangerous-tier
	// paths. Must be explicitly set true; the default is false so the
	// safe posture requires no configuration.
	AllowDangerousPersist bool
	// StateDirs are the harness's own state directories (its DataDir and
	// the per-env root above it — see HarnessStateDirs). A path inside one
	// is PRIVILEGED (E2E-3): it holds the session databases, credential
	// metadata and the Cedar policy directory this gate persists grants
	// into, so a remembered write grant there would let the agent write
	// its own permits. Privileged paths still prompt and may be allowed
	// once, but are never remembered, and a "directory and below" grant
	// whose directory would contain a state dir is narrowed to the exact
	// path. Empty disables the classification.
	StateDirs []string
	// WorkspaceDir, when set, returns the agent workspace. The private
	// fallback workspace lives under DataDir on a grant-less workbench;
	// it is the agent's own working area, not harness state, so paths
	// under it are never privileged.
	WorkspaceDir func() string
}

// HarnessStateDirs returns the state directories GateOptions.StateDirs
// should carry for a harness whose DataDir is dataDir: dataDir itself
// and, when dataDir follows the <root>/harness/<env> layout
// (~/.kenaz/harness/prod), the <root>/harness directory holding every
// env's state. Empty input returns nil.
func HarnessStateDirs(dataDir string) []string {
	if dataDir == "" {
		return nil
	}
	clean, err := Canonicalize(dataDir)
	if err != nil {
		return nil
	}
	out := []string{clean}
	if parent := filepath.Dir(clean); filepath.Base(parent) == "harness" {
		out = append(out, parent)
	}
	return out
}

// reloader is the optional engine capability the gate uses to make a
// just-written grant effective in this process. *cedar.Engine has it.
type reloader interface {
	Reload(ctx context.Context) error
}

// Gate orchestrates the WP04 filesystem permission flow:
//
//  1. Canonicalize the path (rejects .. and control chars).
//  2. Check dangerous tier.
//  3. Evaluate the cedar engine with recipe_dir_match + dangerous_tier.
//  4. On Allow → return allow.
//     On Deny  → return deny.
//     On NotApplicable → invoke Prompter, handle response:
//     - PromptDeny       → deny
//     - PromptAllowOnce  → cache transient grant, return allow
//     - PromptAllowExact → write cedar snippet for this path, return allow
//     - PromptAllowDirectory → write cedar snippet for parent dir, return allow
//
// Gate is safe for concurrent use.
type Gate struct {
	opts GateOptions

	// transientMu protects transientGrants.
	transientMu     sync.RWMutex
	transientGrants map[transientKey]time.Time

	// afterCheck, when set (tests only), runs after the Cedar passes and
	// before the prompt surface is built: the window in which a link can
	// be retargeted after the check.
	afterCheck func()

	// starter is the live host starter-policy reader (SetStarterDefaults).
	starter atomic.Pointer[func() bool]
}

// SetStarterDefaults installs (or, with nil, removes) the host starter
// policy reader (launch spec L09 D1, Option B). While fn returns true, a
// request no policy or grant decided is allowed when it is a read, or a
// write that lands inside WorkspaceDir; everything else still prompts. It
// never overrides a Cedar forbid, and never allows a dangerous-tier path,
// harness state, or a path that could not be resolved. fn is read per
// call, so switching the default applies to the next request. core/rpc
// installs it on the host only, never in served (workbench) mode.
func (g *Gate) SetStarterDefaults(fn func() bool) {
	if g == nil {
		return
	}
	if fn == nil {
		g.starter.Store(nil)
		return
	}
	g.starter.Store(&fn)
}

func (g *Gate) starterActive() bool {
	fn := g.starter.Load()
	return fn != nil && (*fn)()
}

// starterAllows reports whether the host starter policy answers a request
// no policy or grant decided, and why. Reads anywhere, and writes whose
// lexical path and real location both sit inside the agent workspace.
func (g *Gate) starterAllows(op Op, canonical, resolved string, resolvedOK, dangerous bool, priv privilege) (bool, string) {
	if !resolvedOK || dangerous || priv.inside || !g.starterActive() {
		return false, ""
	}
	switch op {
	case OpRead:
		return true, "starter policy: reads are allowed"
	case OpWrite:
		ws := g.workspace()
		if ws == "" {
			return false, ""
		}
		rws := resolvedOrSelf(ws)
		inLexical := lexicalWithinOrEqual(canonical, ws) || lexicalWithinOrEqual(canonical, rws)
		if inLexical && lexicalWithinOrEqual(unaliasDarwin(resolved), unaliasDarwin(rws)) {
			return true, "starter policy: edits inside the workspace are allowed"
		}
	}
	return false, ""
}

// transientKey identifies one transient grant.
type transientKey struct {
	op   Op
	path string
	// resolved is where path landed when the grant was given: a link
	// retargeted since then no longer matches.
	resolved string
}

// transientGrantTTL is how long a PromptAllowOnce grant persists in the
// session without re-prompting. Chosen to cover a typical multi-step
// tool sequence within one conversation turn.
const transientGrantTTL = 5 * time.Minute

// NewGate returns a ready-to-use Gate with the supplied options.
func NewGate(opts GateOptions) *Gate {
	if opts.Prompter == nil {
		opts.Prompter = NoOpPrompter{}
	}
	if opts.Engine == nil {
		opts.Engine = cedar.AllowAll{}
	}
	return &Gate{
		opts:            opts,
		transientGrants: make(map[transientKey]time.Time),
	}
}

// Evaluate runs the full WP04 gate flow and returns a cedar Decision.
// The Decision's Outcome is always one of Allow or Deny when Evaluate
// returns nil error; ErrInvalidPath (from Canonicalize) is surfaced as
// an error so callers can distinguish "bad path" from "denied by policy".
//
// On PromptAllowExact or PromptAllowDirectory the gate writes a cedar
// snippet to PolicyDir (if configured); the write is best-effort and
// does not fail the Allow decision.
func (g *Gate) Evaluate(ctx context.Context, op Op, rawPath string) (cedar.Decision, error) {
	d, _, err := g.EvaluatePath(ctx, op, rawPath)
	return d, err
}

// ErrUnresolvablePath is returned by EvaluatePath's caller-facing helpers
// when a path cannot be resolved (a symlink loop or too many links).
var ErrUnresolvablePath = errors.New("fs: path cannot be resolved (symlink loop or too many links)")

// EvaluatePath is Evaluate that also returns where op on the path really
// acts (resolveFor: every link followed for a read; for a write the parent
// directory resolved and the leaf kept, since a write replaces a leaf
// link): the location the policy, grants and harness-state check were
// judged on. A caller that does I/O
// after an Allow should use it, so a link retargeted between the check
// and the write cannot redirect the write. ok is false when the path
// could not be resolved; the decision then never auto-allows (the path
// is classed as harness state), and a writer should refuse.
func (g *Gate) EvaluatePath(ctx context.Context, op Op, rawPath string) (d cedar.Decision, resolved string, err error) {
	canonical, err := Canonicalize(rawPath)
	if err != nil {
		return cedar.Decision{}, "", err
	}
	resolved, resolvedDir, ok := resolveForWithDir(op, canonical)
	d, err = g.evaluate(ctx, op, canonical, resolved, resolvedDir, ok)
	if err == nil && !ok {
		resolved = ""
	}
	return d, resolved, err
}

// evaluate judges op on canonical. resolved and resolvedDir are the
// check-time resolutions of the path and of its directory (taken together
// in EvaluatePath); nothing here resolves the path again, so a grant can
// only bind what was checked.
func (g *Gate) evaluate(ctx context.Context, op Op, canonical, resolved, resolvedDir string, resolvedOK bool) (cedar.Decision, error) {

	// resolved is where op really acts (resolveFor). Remembered grants
	// bind it, transient grants key on it, and the state, dangerous-tier,
	// recipe-dir and forbid checks judge it as well as the lexical path.
	// An unresolvable path (a link loop) keeps its partial form;
	// privilege() classes it as state.
	priv := g.privilege(canonical)
	if !priv.inside && resolved != canonical {
		if rp := g.privilege(resolved); rp.inside {
			priv = rp
		}
	}

	j := judgePath(op, canonical, resolved)
	// The dangerous tier matches paths case-sensitively, the macOS volume
	// usually does not: read_file ~/.SSH/id_x is ~/.ssh/id_x. Judge the
	// on-disk case too (a no-op off darwin). It can only add the tier.
	if !j.dangerous {
		if d, c := IsDangerousPath(onDiskCase(resolved)); d {
			j.dangerous, j.dangerCopy = d, c
		}
	}
	rcmp, dangerous, dangerCopy, recipeDirMatch := j.rcmp, j.dangerous, j.dangerCopy, j.recipeDirMatch
	d := g.evalAt(ctx, j, canonical, resolved)

	// Forbids are written against canonical_path (filesystem-full-
	// recommended's ~/.ssh, /etc, ...). When the path really acts
	// somewhere else, evaluate that location too and take its Deny: a
	// read through /tmp/x -> ~/.ssh/id_ed25519 is the forbidden read. Only
	// a Deny is taken from this pass; it never widens the decision.
	if d.Outcome != cedar.Deny && rcmp != canonical {
		rd := g.evalAt(ctx, j, rcmp, j.resolved)
		if rd.Outcome == cedar.Deny {
			rd.Reason = "the path points to " + resolved + ": " + rd.Reason
			return rd, nil
		}
		// An Allow that matched only the lexical path (an old-format grant,
		// a broad policy) must also hold where the path really lands — an
		// AND, so it can only narrow. A grant on proj otherwise covered
		// read_file proj/s with s -> ~/Documents/secret.txt. A grant that
		// binds resolved_path already proved the resolved location, so it
		// is told apart by re-evaluating with resolved_path cleared: unless
		// that pass is NotApplicable, the Allow never depended on where the
		// path lands.
		if d.Outcome == cedar.Allow && rd.Outcome != cedar.Allow {
			// Only a cleared pass that is exactly NotApplicable proves the
			// Allow depended on resolved_path. Anything else — Allow, or a
			// Deny from a policy that keys on an empty resolved_path —
			// proves nothing about where the path lands, so ask.
			if ld := g.evalAt(ctx, j, canonical, ""); ld.Outcome != cedar.NotApplicable {
				d.Outcome = cedar.NotApplicable
				d.Reason = "the allow covers " + canonical + ", not " + resolved + " where it points"
			}
		}
	}

	// A case-insensitive volume (macOS) names /Users/me/Secret by any
	// spelling of it; a forbid written in the on-disk case must still hold
	// for /users/me/secret. Deny-only, like the resolved pass.
	if d.Outcome != cedar.Deny {
		if od, ok := g.onDiskDeny(ctx, j, ""); ok {
			return od, nil
		}
	}

	// A policy or remembered-grant Allow never authorises harness state
	// on its own (E2E-3): the grant may predate a retargeted link (a
	// grant on /tmp/pl, then ln -sfn <DataDir>/policy /tmp/pl), or the
	// policy may simply be broad. Ask, with the privileged banner.
	if g.afterCheck != nil {
		g.afterCheck()
	}

	if d.Outcome == cedar.Allow && priv.inside {
		d.Outcome = cedar.NotApplicable
		d.Reason = "a policy allow does not cover the harness state directory"
	}

	switch d.Outcome {
	case cedar.Allow:
		return d, nil
	case cedar.Deny:
		return d, nil
	case cedar.NotApplicable, cedar.Confirm:
		// risk-rated-autonomy-01PMRA01 WP01: Confirm is handled
		// identically to NotApplicable here, explicitly rather than via
		// a bare default. No producer sends Confirm through this gate
		// today (layer 3 lives in the chat kernel tool adapter's
		// resolver, not here), but this path already asks a human on
		// NotApplicable — opts.Prompter defaults to NoOpPrompter, which
		// denies rather than silently allowing — so folding Confirm in
		// here is safe by construction, not merely convenient.
		//
		// Host starter policy (L09): reads, and edits inside the
		// workspace, need no prompt when nothing above decided them.
		if ok, why := g.starterAllows(op, canonical, resolved, resolvedOK, dangerous, priv); ok {
			d.Outcome = cedar.Allow
			d.Reason = why
			return d, nil
		}
		// Check transient cache first.
		if g.hasTransientGrant(op, canonical, resolved) {
			d.Outcome = cedar.Allow
			d.Reason = "transient grant (allow-once)"
			return d, nil
		}
		// Invoke the interactive prompt.
		surface := PromptSurface{
			Op:                op,
			CanonicalPath:     canonical,
			IsDangerous:       dangerous,
			DangerCopy:        dangerCopy,
			IsInsideRecipeDir: recipeDirMatch,
			ParentMissing:     op == OpWrite && parentMissing(canonical),
			Privileged:        priv.copy,
			ResolvedPath:      shownResolved(canonical, resolved),
		}
		// What a grant would bind: the check-time resolutions, never a
		// fresh one (a parent link retargeted after the check must not
		// move "Allow always (this directory)" onto an unshown directory).
		if resolvedOK {
			surface.CheckedPath = resolved
			surface.CheckedDir = resolvedDir
		}
		resp, perr := g.opts.Prompter.Prompt(ctx, surface)
		if perr != nil {
			// Prompt error → deny (fail-safe).
			d.Outcome = cedar.Deny
			d.Reason = "prompt error: " + perr.Error()
			return d, nil
		}

		switch resp {
		case PromptDeny:
			d.Outcome = cedar.Deny
			d.Reason = "user denied in prompt"
			return d, nil

		case PromptAllowOnce:
			g.addTransientGrant(op, canonical, resolved)
			d.Outcome = cedar.Allow
			d.Reason = "user granted allow-once (transient)"
			return d, nil

		case PromptAllowExact, PromptAllowDirectory, PromptAllowDirectoryReadWrite:
			if dangerous && !g.opts.AllowDangerousPersist {
				// Dangerous tier: refuse persistent grant.
				d.Outcome = cedar.Deny
				d.Reason = "dangerous path: allow-always requires AllowDangerousPersist override"
				return d, nil
			}
			grants, note := g.grantsFor(op, canonical, surface.CheckedPath, surface.CheckedDir, resp)
			if len(grants) == 0 {
				// Nothing persistable (privileged path, or a path a
				// policy literal cannot carry): this session only, as
				// Allow once would be.
				g.addTransientGrant(op, canonical, resolved)
				d.Outcome = cedar.Allow
				d.Reason = "user granted allow-always; " + note + ", granted allow-once (transient)"
				return d, nil
			}
			if err := g.persist(ctx, grants); err != nil {
				// The person approved this call; it proceeds. Without a
				// persisted file the grant cannot outlive this session.
				g.addTransientGrant(op, canonical, resolved)
				d.Outcome = cedar.Allow
				d.Reason = "user granted allow-always; persisting failed (" + err.Error() + "), granted allow-once (transient)"
				return d, nil
			}
			d.Outcome = cedar.Allow
			d.Reason = "user granted allow-always (" + describeGrants(grants) + ")"
			if note != "" {
				d.Reason += "; " + note
			}
			return d, nil
		}
	}
	return d, nil
}

// hasTransientGrant reports whether a non-expired transient grant
// exists for (op, canonical).
func (g *Gate) hasTransientGrant(op Op, canonical, resolved string) bool {
	g.transientMu.RLock()
	exp, ok := g.transientGrants[transientKey{op, canonical, resolved}]
	g.transientMu.RUnlock()
	return ok && time.Now().Before(exp)
}

// addTransientGrant stores a time-limited transient grant for
// (op, canonical).
func (g *Gate) addTransientGrant(op Op, canonical, resolved string) {
	g.transientMu.Lock()
	g.transientGrants[transientKey{op, canonical, resolved}] = time.Now().Add(transientGrantTTL)
	g.transientMu.Unlock()
}

// BuildFilesystemAllowSnippet returns the (filename, body) pair for a
// persistent Cedar policy snippet permitting op on the exact canonical
// path — the identical shape Gate.Evaluate's own PromptAllowExact branch
// writes internally (buildExactSnippet + snippetName below), exported so
// a caller can construct the same durable grant WITHOUT going through
// the interactive Prompt flow.
//
// Used by model-scheduled-jobs-01PMSJ01 WP07's surfacing view: granting
// a pending blocked_permission_requests row promotes it to a durable
// permit via this exact snippet shape, written through the same
// WritePolicySnippet path (core/rpc/views/cedarpolicy.API) every other
// persisted grant in the tree uses — AC-008's "a Cedar snippet
// permitting Action::write_filesystem for that path" requirement.
func BuildFilesystemAllowSnippet(op Op, canonicalPath string) (filename, body string) {
	return snippetName(op, canonicalPath, "path"), buildExactSnippet(op, canonicalPath, resolvedOrSelf(canonicalPath))
}

// buildExactSnippet returns the Cedar policy body for an
// "allow this exact path" persistent grant.
//
//	permit (
//	    principal == User::"local",
//	    action == Action::"<action>",
//	    resource is FilesystemOp
//	) when { context.canonical_path == "<canonical>" &&
//	         context has resolved_path && context.resolved_path == "<resolved>" };
//
// FilesystemOp resources don't have a `.path` attribute in Cedar by
// default, so we match on context.canonical_path, which the engine always
// populates. The resolved_path clause binds the grant to where the path
// landed when it was given, so a symlink retargeted afterwards (a grant
// on /tmp/pl, then ln -sfn <DataDir>/policy /tmp/pl) no longer matches.
func buildExactSnippet(op Op, canonical, resolved string) string {
	action := "read_filesystem"
	if op == OpWrite {
		action = "write_filesystem"
	}
	return fmt.Sprintf(
		"permit (\n"+
			"    principal == User::\"local\",\n"+
			"    action == Action::\"%s\",\n"+
			"    resource is FilesystemOp\n"+
			") when {\n"+
			"    context.canonical_path == %s &&\n"+
			"    context has resolved_path && context.resolved_path == %s\n"+
			"};\n",
		action, cedar.QuoteString(canonical), cedar.QuoteString(resolved),
	)
}

// buildDirectorySnippet returns the Cedar policy body for an
// "allow this directory and everything below" persistent grant.
//
//	permit (...) when { (context.canonical_path == "<dir>" ||
//	                     context.canonical_path like "<dir>/*") &&
//	                    context has resolved_path &&
//	                    (context.resolved_path == "<rdir>" ||
//	                     context.resolved_path like "<rdir>/*") };
//
// The directory itself is included: "this directory and below" granted
// on a write into /p/new must also let list_dir /p/new read it back. The
// resolved clause is buildExactSnippet's: the grant covers the directory
// the path really named when it was given, not wherever a link points
// later.
func buildDirectorySnippet(op Op, dir, rdir string) string {
	action := "read_filesystem"
	if op == OpWrite {
		action = "write_filesystem"
	}
	// Ensure the dir pattern ends with / before the wildcard. The
	// prefix is escaped as a Cedar pattern literal: quote, backslash
	// and control characters as in QuoteString, plus a literal `*` in
	// the directory name, which would otherwise widen the grant.
	prefix := strings.TrimSuffix(dir, "/") + "/"
	rprefix := strings.TrimSuffix(rdir, "/") + "/"
	return fmt.Sprintf(
		"permit (\n"+
			"    principal == User::\"local\",\n"+
			"    action == Action::\"%s\",\n"+
			"    resource is FilesystemOp\n"+
			") when {\n"+
			"    (context.canonical_path == %s ||\n"+
			"    context.canonical_path like %s) &&\n"+
			"    context has resolved_path &&\n"+
			"    (context.resolved_path == %s ||\n"+
			"    context.resolved_path like %s)\n"+
			"};\n",
		action, cedar.QuoteString(strings.TrimSuffix(dir, "/")), cedar.QuoteLikePrefix(prefix),
		cedar.QuoteString(strings.TrimSuffix(rdir, "/")), cedar.QuoteLikePrefix(rprefix),
	)
}

// sanitizedPathSegment replaces every character outside [a-z0-9] with an
// underscore so the result is safe for a filename AND satisfies
// core/rpc/views/cedarpolicy's stricter WritePolicySnippet validator
// (`^[a-z][a-z0-9_]{0,127}\.cedar$` — lowercase only, no hyphens).
// Gate's own direct os.WriteFile path (writePolicySnippet below) never
// validated against that pattern, so this used to silently "work" on
// disk for a path like "/Users/Alec/My-Project/file.txt" while failing
// the instant WP07's Grant flow reused the exact same name through the
// stricter, shared WritePolicySnippet path — the two writers must agree
// on what a safe name looks like, so this lowercases and drops hyphens
// too, not just non-alphanumerics.
var nonFileChars = regexp.MustCompile(`[^a-z0-9]+`)

func sanitizePathForFilename(p string) string {
	s := nonFileChars.ReplaceAllString(strings.ToLower(p), "_")
	return strings.Trim(s, "_")
}

// maxSnippetStemLen bounds the filename STEM (before ".cedar") to stay
// under core/rpc/views/cedarpolicy's `{0,127}` cap with headroom for the
// "fs_allow_<op>_..._<scope>" scaffolding around the sanitized path
// segment.
const maxSnippetStemLen = 100

// snippetName returns a deterministic filename for a cedar snippet.
// Format: fs_allow_<op>_<sanitized>_<scope>.cedar — falling back to a
// short content-hash stem when the sanitized path segment would push the
// filename over cedarpolicy's length/charset limits (a long or deeply
// nested real path is not a hypothetical: t.TempDir() paths in this
// repo's own test suite already exceed it — see
// core/rpc/views/blockedrequests's AC-008 test).
func snippetName(op Op, path, scope string) string {
	stem := fmt.Sprintf("fs_allow_%s_%s_%s", op, sanitizePathForFilename(path), scope)
	if len(stem) > maxSnippetStemLen {
		h := sha256.Sum256([]byte(path))
		stem = fmt.Sprintf("fs_allow_%s_%s_%x", op, scope, h[:8])
	}
	return stem + ".cedar"
}

// writePolicySnippet writes body to PolicyDir/<name>. Best-effort:
// errors are returned to the caller (which logs or ignores them) but
// never block the Allow decision.
func (g *Gate) writePolicySnippet(name, body string) error {
	if g.opts.PolicyDir == "" {
		return nil
	}
	if err := cedar.ValidateGeneratedSnippet([]byte(body)); err != nil {
		return err
	}
	if err := os.MkdirAll(g.opts.PolicyDir, 0o700); err != nil {
		return fmt.Errorf("fs/gate: mkdir PolicyDir: %w", err)
	}
	dst := filepath.Join(g.opts.PolicyDir, name)
	return os.WriteFile(dst, []byte(body), 0o600)
}

// shownResolved is the prompt's "Points to" path: resolved when op really
// acts somewhere other than canonical, "" when they differ only by a
// benign macOS alias (unaliasDarwin; every /tmp and /var/folders path
// would otherwise show a link that the person never made).
func shownResolved(canonical, resolved string) string {
	if resolved == canonical || unaliasDarwin(resolved) == canonical {
		return ""
	}
	return resolved
}

// judgement is what the Cedar passes judge a request on, built once per
// request (judgePath) so evaluate and Forbidden send the engine the same
// context and cannot drift apart.
type judgement struct {
	op        Op
	canonical string
	// resolved is where op really acts (resolveFor); rcmp is it with only
	// the benign macOS aliases folded back (unaliasDarwin).
	resolved, rcmp string
	// dangerous is true when either spelling is in the dangerous tier (a
	// planted link to ~/.ssh/x is ~/.ssh/x). It is judged on rcmp, not
	// resolved, or every /tmp and /var/folders path would read as the
	// /private/var system tree; a link into /private/var/db is still
	// judged as /private/var/db.
	dangerous  bool
	dangerCopy string
	// recipeDirMatch widens what policy permits, so it needs both
	// spellings: a link inside a recipe dir that points out of it is not
	// "inside the recipe dir".
	recipeDirMatch bool
}

func judgePath(op Op, canonical, resolved string) judgement {
	j := judgement{
		op:        op,
		canonical: canonical,
		resolved:  resolved,
		rcmp:      unaliasDarwin(resolved),
	}
	j.dangerous, j.dangerCopy = IsDangerousPath(canonical)
	if !j.dangerous && j.rcmp != canonical {
		j.dangerous, j.dangerCopy = IsDangerousPath(j.rcmp)
	}
	j.recipeDirMatch = IsInsideRecipeDir(canonical) && (j.rcmp == canonical || IsInsideRecipeDir(j.rcmp))
	return j
}

// evalAt runs the engine on the request spelled as path: path is the
// canonical_path the policies match (the lexical path, or one of the
// other spellings of the same location), resolvedPath the resolved_path
// context (normally j.resolved; "" for evaluate's cleared pass). It is the
// one place the fs gate picks the Cedar action and builds the context, so
// evaluate and Forbidden cannot drift apart (and the
// shipped-policy-matchable gate sees action, resource type and context
// keys in the same function as the .Evaluate call).
func (g *Gate) evalAt(ctx context.Context, j judgement, path, resolvedPath string) cedar.Decision {
	action := cedar.ActionReadFilesystem
	if j.op == OpWrite {
		action = cedar.ActionWriteFilesystem
	}
	attrs := map[cedarlib.String]cedarlib.Value{
		cedarlib.String(cedar.CtxKeyCanonicalPath):  cedarlib.String(path),
		cedarlib.String(cedar.CtxKeyResolvedPath):   cedarlib.String(resolvedPath),
		cedarlib.String(cedar.CtxKeyRecipeDirMatch): cedarlib.Boolean(j.recipeDirMatch),
		cedarlib.String(cedar.CtxKeyDangerousTier):  cedarlib.Boolean(j.dangerous),
	}
	return g.opts.Engine.Evaluate(ctx, cedar.UserUID(), action, cedar.FilesystemOpUID(path), attrs)
}

// onDiskDeny is the Deny-only pass on the on-disk case of where the
// request lands (onDiskCase; macOS only, a no-op elsewhere). canonical_path
// matching is case-sensitive while the volume usually is not, so a forbid
// on /Users/me/Secret must hold for a read of /users/me/secret. Only a
// Deny is taken: the lexical path still decides Allow and grants, so
// remembered grants keep matching the spelling they were given for.
// onDisk is the on-disk spelling when the caller already has it (a walk
// joins readdir names onto its folded root); "" looks it up.
//
// Fail-closed side effect: a policy that forbids with an exception,
// `forbid ... unless { context.canonical_path like "/users/me/ok/*" }`,
// written in a different case than the disk, now also denies the
// excepted paths, because the on-disk spelling (/Users/me/ok/...) is not
// excepted. Write such exceptions in the on-disk case.
func (g *Gate) onDiskDeny(ctx context.Context, j judgement, onDisk string) (cedar.Decision, bool) {
	od := onDisk
	if od == "" {
		od = onDiskCase(j.resolved)
	}
	if od == "" || od == j.canonical || od == j.rcmp {
		return cedar.Decision{}, false
	}
	d := g.evalAt(ctx, j, od, j.resolved)
	if d.Outcome != cedar.Deny {
		return cedar.Decision{}, false
	}
	d.Reason = "the path is " + od + " on disk: " + d.Reason
	return d, true
}

// Forbidden reports whether policy forbids op on canonical, which lands at
// resolved ("" means canonical itself), and why. It runs evaluate's Cedar
// passes (the lexical path, where it really lands, and its on-disk case)
// with the same context, and answers true only on a Deny. It never
// prompts, never consults or adds grants and never writes a snippet: it
// is for the recursive tools, which judge every entry they walk below a
// root the full gate already allowed (a forbid on /srv/secret holds for a
// grep of /srv). onDisk is resolved's on-disk spelling when the caller
// already has it (OnDiskCase of the walk root joined with readdir names),
// or "" to look it up. A nil Gate forbids nothing.
func (g *Gate) Forbidden(ctx context.Context, op Op, canonical, resolved, onDisk string) (bool, string) {
	if g == nil {
		return false, ""
	}
	canonical = filepath.Clean(canonical)
	if resolved == "" {
		resolved = canonical
	}
	j := judgePath(op, canonical, resolved)
	if d := g.evalAt(ctx, j, canonical, j.resolved); d.Outcome == cedar.Deny {
		return true, d.Reason
	}
	if j.rcmp != canonical {
		if d := g.evalAt(ctx, j, j.rcmp, j.resolved); d.Outcome == cedar.Deny {
			return true, "the path points to " + resolved + ": " + d.Reason
		}
	}
	if d, ok := g.onDiskDeny(ctx, j, onDisk); ok {
		return true, d.Reason
	}
	return false, ""
}

// OnDiskCase is onDiskCase for the recursive tools: p spelled as the
// volume stores it on macOS (benign aliases folded back), p itself
// elsewhere. A walk folds its root once and joins the names it reads
// (already in on-disk case) onto it.
func OnDiskCase(p string) string { return onDiskCase(p) }

// IsDangerousAny reports whether any of paths is in the dangerous tier,
// each judged as evaluate judges a resolved path (the benign macOS aliases
// folded back first). Empty paths are ignored.
func IsDangerousAny(paths ...string) bool {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if d, _ := IsDangerousPath(unaliasDarwin(p)); d {
			return true
		}
	}
	return false
}
