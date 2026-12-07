// Command checkchildenv is scripts/ci/check-child-env.sh (R2 of the
// 2026-12-05 sweep, kenaz-workbench #131 review).
//
// THE DEFECT CLASS
// ----------------
// In a Kenaz workbench the served harness starts with per-session secrets
// in its environment: the host auth-broker token and access token, the
// Kenaz session token, the served bearer token. Every child the harness
// starts (bash, MCP stdio servers, hooks, workflow shell steps, the ML
// engine) runs as the same uid and, by default, inherits that environment.
// core/childenv removes those keys; this gate makes sure every spawn site
// actually goes through it, so a new exec.Command written next year does
// not quietly inherit them again.
//
// WHAT THIS CHECKS
// ----------------
// Every non-test .go file under core/ and cmd/, plus the root package, is
// parsed (go/parser, no type checking). For each:
//
//  1. Every call to exec.Command / exec.CommandContext (package os/exec,
//     under whatever import name the file gives it) must be bound to an
//     identifier (`x := exec.Command(...)`, `x = ...`, `var x = ...`), and
//     the innermost enclosing function must assign `x.Env = <expr>` where
//     <expr> calls a function of package core/childenv. A call used
//     inline (`exec.Command(...).Output()`) or returned directly cannot
//     have its Env set and fails.
//  2. An exec.Cmd composite literal must have an `Env:` key whose value
//     calls core/childenv.
//  3. os.StartProcess, syscall.StartProcess, syscall.ForkExec and
//     syscall.Exec are refused outright: they take an explicit env, and
//     there is no reason for harness code to use them.
//  4. os.Environ() may be called only inside core/childenv: the raw
//     process environment is what this gate keeps away from children.
//
// There is no allowlist. A site that genuinely needs the raw environment
// should not exist; if one does, add an allowlist with a dated blocker and
// an owner in the same commit, per CLAUDE.md.
//
// Discovery floor: finding fewer than 10 exec.Command sites means the scan
// looked at the wrong tree, and fails.
//
// LIMITS (honest): syntactic only. It does not prove that the Env
// assignment runs before Start, that the identifier is the same variable
// (shadowing), or that a helper which returns an *exec.Cmd sets Env on
// every path. A process started by a third-party library with its own
// exec call is invisible. One exists today: the desktop build's
// Wails runtime.BrowserOpenURL (core/rpc/views/shell) opens files and URLs
// through github.com/pkg/browser, which inherits the process environment.
// It runs only in the desktop app, whose environment does not carry the
// served session secrets; served mode has no Wails runtime. Tests are excluded: they spawn
// children deliberately with whatever environment they need.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const childenvPath = "github.com/kameas-ai/kenaz-harness/core/childenv"

func repoRoot() string {
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	wd, _ := os.Getwd()
	return wd
}

type fileCtx struct {
	rel      string
	execName string // local name of os/exec, "" when not imported
	osName   string
	sysName  string
	envName  string // local name of core/childenv
}

func importNames(f *ast.File) (execName, osName, sysName, envName string) {
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		name := ""
		if im.Name != nil {
			name = im.Name.Name
		}
		pick := func(def string) string {
			if name != "" {
				return name
			}
			return def
		}
		switch p {
		case "os/exec":
			execName = pick("exec")
		case "os":
			osName = pick("os")
		case "syscall":
			sysName = pick("syscall")
		case childenvPath:
			envName = pick("childenv")
		}
	}
	return
}

func isPkgCall(e ast.Expr, pkg string, names ...string) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || pkg == "" {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Name != pkg {
		return false
	}
	for _, n := range names {
		if sel.Sel.Name == n {
			return true
		}
	}
	return false
}

// callsChildenv reports whether expr contains a call to any function of
// core/childenv.
func callsChildenv(expr ast.Expr, envName string) bool {
	if envName == "" || expr == nil {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == envName {
					found = true
				}
			}
		}
		return true
	})
	return found
}

// envAssigned reports whether body assigns `<name>.Env = <childenv call>`.
func envAssigned(body ast.Node, name, envName string) bool {
	ok := false
	ast.Inspect(body, func(n ast.Node) bool {
		as, isAs := n.(*ast.AssignStmt)
		if !isAs || ok {
			return !ok
		}
		for i, lhs := range as.Lhs {
			sel, isSel := lhs.(*ast.SelectorExpr)
			if !isSel || sel.Sel.Name != "Env" {
				continue
			}
			id, isID := sel.X.(*ast.Ident)
			if !isID || id.Name != name || i >= len(as.Rhs) {
				continue
			}
			if callsChildenv(as.Rhs[i], envName) {
				ok = true
			}
		}
		return !ok
	})
	return ok
}

type violation struct {
	pos string
	msg string
}

func checkFile(fset *token.FileSet, f *ast.File, fc fileCtx, isChildenvPkg bool) (vs []violation, execSites int) {
	at := func(n ast.Node) string {
		p := fset.Position(n.Pos())
		return fmt.Sprintf("%s:%d", fc.rel, p.Line)
	}

	// Rule 3 and 4: anywhere in the file.
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch {
		case isPkgCall(call, fc.osName, "StartProcess"),
			isPkgCall(call, fc.sysName, "StartProcess", "ForkExec", "Exec"):
			vs = append(vs, violation{at(call), "low-level process start; use os/exec with Env from core/childenv"})
		case !isChildenvPkg && isPkgCall(call, fc.osName, "Environ"):
			vs = append(vs, violation{at(call), "os.Environ() outside core/childenv; use childenv.Environ() / childenv.Filter()"})
		}
		return true
	})

	// Rule 2: exec.Cmd literals.
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok || fc.execName == "" {
			return true
		}
		sel, ok := cl.Type.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Cmd" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != fc.execName {
			return true
		}
		execSites++
		good := false
		for _, el := range cl.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Env" && callsChildenv(kv.Value, fc.envName) {
					good = true
				}
			}
		}
		if !good {
			vs = append(vs, violation{at(cl), "exec.Cmd literal without Env: <core/childenv call>"})
		}
		return true
	})

	if fc.execName == "" {
		return vs, execSites
	}

	// Rule 1: walk functions, innermost scope first. funcStack holds the
	// bodies of the enclosing FuncDecl/FuncLit chain.
	var walk func(n ast.Node, scope ast.Node)
	walk = func(n ast.Node, scope ast.Node) {
		ast.Inspect(n, func(c ast.Node) bool {
			if c == nil || c == n {
				return true
			}
			switch x := c.(type) {
			case *ast.FuncLit:
				walk(x.Body, x.Body)
				return false
			case *ast.FuncDecl:
				if x.Body != nil {
					walk(x.Body, x.Body)
				}
				return false
			case *ast.AssignStmt:
				for i, rhs := range x.Rhs {
					if !isPkgCall(rhs, fc.execName, "Command", "CommandContext") {
						continue
					}
					execSites++
					markHandled(rhs)
					if i >= len(x.Lhs) {
						continue
					}
					id, ok := x.Lhs[i].(*ast.Ident)
					if !ok || id.Name == "_" {
						vs = append(vs, violation{at(rhs), "exec.Command result not bound to a local identifier; bind it and set .Env from core/childenv"})
						continue
					}
					if scope == nil || !envAssigned(scope, id.Name, fc.envName) {
						vs = append(vs, violation{at(rhs), fmt.Sprintf("%s.Env is not set from core/childenv in the enclosing function", id.Name)})
					}
				}
			case *ast.ValueSpec:
				for i, v := range x.Values {
					if !isPkgCall(v, fc.execName, "Command", "CommandContext") {
						continue
					}
					execSites++
					markHandled(v)
					if i >= len(x.Names) || scope == nil || !envAssigned(scope, x.Names[i].Name, fc.envName) {
						vs = append(vs, violation{at(v), "exec.Command result's .Env is not set from core/childenv in the enclosing function"})
					}
				}
			case *ast.CallExpr:
				if isPkgCall(x, fc.execName, "Command", "CommandContext") && !handled[x] {
					execSites++
					handled[x] = true
					vs = append(vs, violation{at(x), "exec.Command used inline; bind it and set .Env from core/childenv"})
				}
			}
			return true
		})
	}
	walk(f, nil)
	return vs, execSites
}

// handled marks exec.Command calls already accounted for by an assignment,
// so the generic CallExpr case does not report them as inline. ast.Inspect
// visits the AssignStmt before its children, so marking happens first.
var handled = map[*ast.CallExpr]bool{}

func markHandled(e ast.Expr) {
	if c, ok := e.(*ast.CallExpr); ok {
		handled[c] = true
	}
}

func main() {
	root := repoRoot()
	if err := os.Chdir(root); err != nil {
		fmt.Fprintln(os.Stderr, "checkchildenv:", err)
		os.Exit(1)
	}
	var files []string
	for _, dir := range []string{"core", "cmd"} {
		if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch d.Name() {
				case "testdata", "node_modules", "vendor":
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				files = append(files, p)
			}
			return nil
		}); err != nil {
			fmt.Fprintln(os.Stderr, "checkchildenv: walk", dir+":", err)
			os.Exit(1)
		}
	}
	rootGo, _ := filepath.Glob("*.go")
	for _, p := range rootGo {
		if !strings.HasSuffix(p, "_test.go") {
			files = append(files, p)
		}
	}
	sort.Strings(files)

	fset := token.NewFileSet()
	var all []violation
	sites := 0
	for _, p := range files {
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			fmt.Fprintln(os.Stderr, "checkchildenv: parse", p+":", err)
			os.Exit(1)
		}
		e, o, s, c := importNames(f)
		fc := fileCtx{rel: filepath.ToSlash(p), execName: e, osName: o, sysName: s, envName: c}
		isChildenv := strings.HasPrefix(fc.rel, "core/childenv/")
		vs, n := checkFile(fset, f, fc, isChildenv)
		all = append(all, vs...)
		sites += n
	}

	if sites < 10 {
		fmt.Fprintf(os.Stderr, "checkchildenv: FAIL — found only %d exec.Command sites under core/ and cmd/; the scan is looking at the wrong tree.\n", sites)
		os.Exit(1)
	}
	if len(all) > 0 {
		for _, v := range all {
			fmt.Fprintf(os.Stderr, "  %s: %s\n", v.pos, v.msg)
		}
		fmt.Fprintf(os.Stderr, "checkchildenv: FAIL — %d spawn site(s) bypass core/childenv. A child that inherits the raw environment inherits the session secrets (childenv.Denied).\n", len(all))
		os.Exit(2)
	}
	fmt.Printf("checkchildenv: clean — %d spawn sites take their environment from core/childenv; os.Environ() is called only there.\n", sites)
}
