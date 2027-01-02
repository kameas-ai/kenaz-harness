package fsbuiltins_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
	corefs "github.com/kameas-ai/kenaz-harness/core/tools/fs"
	"github.com/kameas-ai/kenaz-harness/core/tools/fsbuiltins"
)

const forbiddenText = "needle FORBIDDEN-CONTENT"

// forbidGate is a gate over a real Cedar engine that permits every read
// and adds forbids (Cedar forbid-wins) on top. forbids is raw Cedar.
func forbidGate(t *testing.T, forbids string) *corefs.Gate {
	t.Helper()
	eng, err := cedar.NewEngine(cedar.Options{LoadFromDisk: false, IncludeEmbedded: false})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	src := "permit (principal, action == Action::\"read_filesystem\", resource);\n" + forbids
	if err := eng.SetPolicyText("walk_test.cedar", []byte(src)); err != nil {
		t.Fatalf("SetPolicyText: %v", err)
	}
	return corefs.NewGate(corefs.GateOptions{Engine: eng})
}

// forbidDir is a read forbid on dir and everything below it.
func forbidDir(dir string) string {
	return "forbid (principal, action == Action::\"read_filesystem\", resource) when {\n" +
		"    context.canonical_path == " + cedar.QuoteString(dir) + " ||\n" +
		"    context.canonical_path like " + cedar.QuoteLikePrefix(dir+"/") + "\n};\n"
}

// forbidBelowOnly is a forbid written with only the `like "dir/*"` clause:
// it does not cover dir itself, so the gate allows a walk rooted at dir.
func forbidBelowOnly(dir string) string {
	return "forbid (principal, action == Action::\"read_filesystem\", resource) when {\n" +
		"    context.canonical_path like " + cedar.QuoteLikePrefix(dir+"/") + "\n};\n"
}

// forbidExact is a read forbid on one path.
func forbidExact(p string) string {
	return "forbid (principal, action == Action::\"read_filesystem\", resource) when {\n" +
		"    context.canonical_path == " + cedar.QuoteString(p) + "\n};\n"
}

// walkTree is root/{ok/a.txt, ok/l.txt -> ../secret/s.txt,
// secret/s.txt, secret/sub/t.txt}. Everything holds "needle"; only the
// files under secret hold forbiddenText.
func walkTree(t *testing.T) (root, secret string) {
	t.Helper()
	root = t.TempDir()
	secret = filepath.Join(root, "secret")
	for _, d := range []string{filepath.Join(root, "ok"), filepath.Join(secret, "sub")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for p, body := range map[string]string{
		filepath.Join(root, "ok", "a.txt"):    "needle plain",
		filepath.Join(secret, "s.txt"):        forbiddenText,
		filepath.Join(secret, "sub", "t.txt"): forbiddenText,
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join("..", "secret", "s.txt"), filepath.Join(root, "ok", "l.txt")); err != nil {
		t.Fatal(err)
	}
	return root, secret
}

func resultJSON(t *testing.T, m map[string]any) string {
	t.Helper()
	if isError(m) {
		t.Fatalf("error: %v", m["error"])
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// wantNoForbidden asserts the whole result, note included, names none of
// the forbidden entries and none of their content, that the ordinary file
// was still reached, and that the note counts skipped entries
// (wantSkipped; -1 means any count).
func wantNoForbidden(t *testing.T, m map[string]any, reached string, wantSkipped int, forbidden ...string) {
	t.Helper()
	b := resultJSON(t, m)
	if strings.Contains(b, "FORBIDDEN-CONTENT") {
		t.Fatalf("forbidden content in result: %s", b)
	}
	for _, f := range forbidden {
		if strings.Contains(b, f) {
			t.Fatalf("forbidden entry %q in result (the note must not name it either): %s", f, b)
		}
	}
	if reached != "" && !strings.Contains(b, reached) {
		t.Fatalf("ordinary entry %q not reached: %s", reached, b)
	}
	note, _ := m["note"].(string)
	if !strings.Contains(note, "skipped by policy") {
		t.Fatalf("note = %q, want the policy skip reported", note)
	}
	if wantSkipped >= 0 && !strings.Contains(note, skippedNote(wantSkipped)) {
		t.Fatalf("note = %q, want %q", note, skippedNote(wantSkipped))
	}
}

func skippedNote(n int) string {
	if n == 1 {
		return "1 entry skipped by policy"
	}
	return fmt.Sprintf("%d entries skipped by policy", n)
}

func entryPaths(m map[string]any) []string {
	var out []string
	ents, _ := m["entries"].([]any)
	for _, e := range ents {
		p, _ := e.(map[string]any)["path"].(string)
		out = append(out, p)
	}
	return out
}

// A forbid on root/secret (and below) holds for grep, glob and list_dir
// rooted at root, its ancestor: the gate allowed root, and every entry
// below is judged on its own.
func TestRecursiveTools_ForbidBelowRoot(t *testing.T) {
	t.Run("grep", func(t *testing.T) {
		root, secret := walkTree(t)
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": root})
		// Two skips: the link ok/l.txt and the pruned dir secret — nothing
		// below secret is counted, so the walk never descended into it.
		wantNoForbidden(t, m, "a.txt", 2, "s.txt", "t.txt", "l.txt", "secret")
		if n := matchCount(m); n != 1 {
			t.Fatalf("matches = %d, want 1 (ok/a.txt only): %v", n, m)
		}
	})
	t.Run("glob", func(t *testing.T) {
		root, secret := walkTree(t)
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewGlobTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": filepath.Join(root, "**", "*.txt")})
		wantNoForbidden(t, m, "a.txt", 2, "s.txt", "t.txt", "l.txt", "secret")
	})
	t.Run("list_dir recursive", func(t *testing.T) {
		root, secret := walkTree(t)
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewListDirTool(fsbuiltins.Options{Gate: g}), map[string]any{"path": root, "recursive": true})
		wantNoForbidden(t, m, "a.txt", 2, "s.txt", "t.txt", "l.txt", "secret")
		for _, p := range entryPaths(m) {
			if p == "secret" || strings.HasPrefix(p, "secret"+string(filepath.Separator)) {
				t.Fatalf("listed forbidden entry %s", p)
			}
		}
	})
	t.Run("list_dir flat", func(t *testing.T) {
		root, secret := walkTree(t)
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewListDirTool(fsbuiltins.Options{Gate: g}), map[string]any{"path": root})
		got := entryPaths(m)
		if len(got) != 1 || got[0] != "ok" {
			t.Fatalf("entries = %v, want [ok]", got)
		}
		if note, _ := m["note"].(string); note != skippedNote(1) || strings.Contains(resultJSON(t, m), "secret") {
			t.Fatalf("note = %q, result %s", note, resultJSON(t, m))
		}
	})
	t.Run("through an aliased root", func(t *testing.T) {
		root, secret := walkTree(t)
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Fatal(err)
		}
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": alias})
		wantNoForbidden(t, m, "a.txt", 2, "s.txt", "t.txt", "secret")
	})
}

// A forbid written only as `like "dir/*"` does not cover dir, so the gate
// allows a walk rooted at dir itself; nothing below it may be read.
func TestRecursiveTools_LikeOnlyForbidRootedAtDir(t *testing.T) {
	tools := map[string]func(g *corefs.Gate, secret string) map[string]any{
		"grep": func(g *corefs.Gate, secret string) map[string]any {
			return call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": secret})
		},
		"glob": func(g *corefs.Gate, secret string) map[string]any {
			return call(t, fsbuiltins.NewGlobTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": filepath.Join(secret, "**", "*.txt")})
		},
		"list_dir": func(g *corefs.Gate, secret string) map[string]any {
			return call(t, fsbuiltins.NewListDirTool(fsbuiltins.Options{Gate: g}), map[string]any{"path": secret, "recursive": true})
		},
	}
	for name, run := range tools {
		t.Run(name, func(t *testing.T) {
			_, secret := walkTree(t)
			g := forbidGate(t, forbidBelowOnly(secret))
			m := run(g, secret)
			// s.txt and the pruned sub.
			wantNoForbidden(t, m, "", 2, "s.txt", "t.txt", "sub")
		})
	}
}

// An in-tree link to a forbidden file is judged on where it points: the
// file is skipped both where it lies and through the link.
func TestGrep_ForbiddenFileThroughInTreeLink(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"private", "pub"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	key := filepath.Join(root, "private", "key.txt")
	if err := os.WriteFile(key, []byte(forbiddenText), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pub", "ok.txt"), []byte("needle ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "pub", "k")
	if err := os.Symlink(filepath.Join("..", "private", "key.txt"), link); err != nil {
		t.Fatal(err)
	}

	// Planted violation: without the forbid the same walk reads the key
	// twice (directly and through the link), so the assertions below are
	// not vacuous.
	open := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: forbidGate(t, "")}), map[string]any{"pattern": "FORBIDDEN", "path": root})
	if n := matchCount(open); n != 2 {
		t.Fatalf("control: matches = %d, want 2: %v", n, open)
	}

	g := forbidGate(t, forbidExact(key))
	m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": root})
	// Both the file and the link to it.
	wantNoForbidden(t, m, "ok.txt", 2, "key.txt", `"k"`, filepath.Join("pub", "k"))
	if n := matchCount(m); n != 1 {
		t.Fatalf("matches = %d, want 1: %v", n, m)
	}

	// list_dir does not list the link either.
	ld := call(t, fsbuiltins.NewListDirTool(fsbuiltins.Options{Gate: g}), map[string]any{"path": filepath.Join(root, "pub")})
	if got := entryPaths(ld); len(got) != 1 || got[0] != "ok.txt" {
		t.Fatalf("list_dir entries = %v, want [ok.txt]", got)
	}
}

// Planted violation for the walk check itself: the same tree and gate
// without the forbid reads every forbidden file, and with no gate at all
// nothing is skipped (and no note is added).
func TestRecursiveTools_ForbidControls(t *testing.T) {
	root, _ := walkTree(t)
	for name, g := range map[string]*corefs.Gate{"no forbid": forbidGate(t, ""), "nil gate": nil} {
		t.Run(name, func(t *testing.T) {
			m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "FORBIDDEN", "path": root})
			// secret/s.txt, secret/sub/t.txt and ok/l.txt -> secret/s.txt.
			if n := matchCount(m); n != 3 {
				t.Fatalf("matches = %d, want 3: %v", n, m)
			}
			if m["note"] != nil {
				t.Fatalf("unexpected note %v", m["note"])
			}
		})
	}
}

// grep resolves an in-tree link once and judges the exact target it
// opens. The hook retargets the link from an allowed file to a forbidden
// one inside each window: before grep resolves it (the old code had
// judged an earlier resolution and read this one unchecked) and after the
// target is judged, before it is opened (the open must use the judged
// target, not follow the link again).
func TestGrep_LinkRetargetCannotReadForbidden(t *testing.T) {
	for _, stage := range []string{"resolve", "open"} {
		t.Run(stage, func(t *testing.T) {
			root, secret := walkTree(t)
			link := filepath.Join(root, "ok", "l.txt")
			// Start pointing at an allowed file.
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("a.txt", link); err != nil {
				t.Fatal(err)
			}
			fired := 0
			defer fsbuiltins.SetGrepLinkHook(func(st, p string) {
				if st != stage || !strings.HasSuffix(p, filepath.Join("ok", "l.txt")) {
					return
				}
				fired++
				_ = os.Remove(link)
				if err := os.Symlink(filepath.Join("..", "secret", "s.txt"), link); err != nil {
					t.Error(err)
				}
			})()
			g := forbidGate(t, forbidDir(secret))
			m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": root})
			if fired != 1 {
				t.Fatalf("hook fired %d times, want 1", fired)
			}
			b := resultJSON(t, m)
			if strings.Contains(b, "FORBIDDEN-CONTENT") {
				t.Fatalf("read forbidden content through a retargeted link: %s", b)
			}
		})
	}
}

// Dangerous-tier entries are skipped in a walk whose root is not itself
// dangerous: under the starter policy a direct read of ~/.ssh/id_x
// prompts (and the default prompter denies), so grep ~ must not return
// it either. It runs in a child process with a sandboxed HOME, because
// the dangerous tier caches the home directory once per process.
func TestRecursiveTools_SkipDangerousTierUnderStarter(t *testing.T) {
	const childEnv = "FSBUILTINS_DANGEROUS_CHILD"
	if os.Getenv(childEnv) == "" {
		home := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestRecursiveTools_SkipDangerousTierUnderStarter$", "-test.v", "-test.count=1")
		cmd.Env = append(os.Environ(), "HOME="+home, childEnv+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestRecursiveTools_SkipDangerousTierUnderStarter") {
			t.Fatalf("child: %v\n%s", err, out)
		}
		return
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := corefs.IsDangerousPath(filepath.Join(home, ".ssh")); !d {
		t.Fatalf("sandboxed HOME %s not seen by the dangerous tier", home)
	}
	for p, body := range map[string]string{
		filepath.Join(home, ".ssh", "id_x"):  forbiddenText,
		filepath.Join(home, "proj", "a.txt"): "needle plain",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, ".ssh", "id_x"), filepath.Join(home, "proj", "key")); err != nil {
		t.Fatal(err)
	}
	eng, err := cedar.NewEngine(cedar.Options{LoadFromDisk: false, IncludeEmbedded: true})
	if err != nil {
		t.Fatal(err)
	}
	starter := corefs.NewGate(corefs.GateOptions{Engine: eng})
	starter.SetStarterDefaults(func() bool { return true })

	// Control: the direct read is not allowed unprompted.
	if m := call(t, fsbuiltins.NewReadFileTool(fsbuiltins.Options{Gate: starter}), map[string]any{"path": filepath.Join(home, ".ssh", "id_x")}); !isError(m) {
		t.Fatalf("direct read of ~/.ssh/id_x allowed under the starter: %v", m)
	}
	// The same key spelled in another case is the same file on a
	// case-insensitive volume (macOS): the dangerous tier must see it.
	upper := filepath.Join(home, ".SSH", "ID_X")
	if _, err := os.Stat(upper); err == nil {
		if m := call(t, fsbuiltins.NewReadFileTool(fsbuiltins.Options{Gate: starter}), map[string]any{"path": upper}); !isError(m) {
			t.Fatalf("direct read of ~/.SSH/ID_X allowed under the starter: %v", m)
		}
	}

	// .ssh (pruned) and proj/key (a link into it).
	m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: starter}), map[string]any{"pattern": "needle", "path": home})
	wantNoForbidden(t, m, "a.txt", 2, ".ssh", "id_x")
	m = call(t, fsbuiltins.NewGlobTool(fsbuiltins.Options{Gate: starter}), map[string]any{"pattern": filepath.Join(home, "**", "*")})
	wantNoForbidden(t, m, "a.txt", 2, ".ssh", "id_x")
	m = call(t, fsbuiltins.NewListDirTool(fsbuiltins.Options{Gate: starter}), map[string]any{"path": home, "recursive": true})
	wantNoForbidden(t, m, "a.txt", 2, ".ssh", "id_x")

	// A dangerous root was judged on its own (here a policy permits it),
	// so its entries are not skipped: the content is reachable, and the
	// skips above are not vacuous.
	m = call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: forbidGate(t, "")}), map[string]any{"pattern": "FORBIDDEN", "path": filepath.Join(home, ".ssh")})
	if matchCount(m) != 1 || m["note"] != nil {
		t.Fatalf("grep of a permitted dangerous root = %v, want its content and no skip", m)
	}
}
