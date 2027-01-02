package fsbuiltins_test

import (
	"encoding/json"
	"os"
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

// wantNoForbidden asserts the result names none of the forbidden entries
// and none of their content, that the ordinary file was still reached, and
// that the note reports the policy skip.
func wantNoForbidden(t *testing.T, m map[string]any, reached string, forbidden ...string) {
	t.Helper()
	b := resultJSON(t, m)
	if strings.Contains(b, "FORBIDDEN-CONTENT") {
		t.Fatalf("forbidden content in result: %s", b)
	}
	note, _ := m["note"].(string)
	body := strings.Replace(b, jsonEscaped(note), "", 1)
	for _, f := range forbidden {
		if strings.Contains(body, f) {
			t.Fatalf("forbidden entry %q in result: %s", f, b)
		}
	}
	if reached != "" && !strings.Contains(b, reached) {
		t.Fatalf("ordinary entry %q not reached: %s", reached, b)
	}
	if !strings.Contains(note, "skipped by policy") {
		t.Fatalf("note = %q, want the policy skip reported", note)
	}
}

func jsonEscaped(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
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
		wantNoForbidden(t, m, "a.txt", "s.txt", "t.txt", "l.txt")
		if n := matchCount(m); n != 1 {
			t.Fatalf("matches = %d, want 1 (ok/a.txt only): %v", n, m)
		}
		note := m["note"].(string)
		if !strings.Contains(note, secret) || !strings.Contains(note, filepath.Join(root, "ok", "l.txt")) {
			t.Fatalf("note %q should name the pruned dir and the skipped link", note)
		}
		if strings.Contains(note, filepath.Join(secret, "sub")) {
			t.Fatalf("note %q names an entry below a pruned dir: the walk descended", note)
		}
	})
	t.Run("glob", func(t *testing.T) {
		root, secret := walkTree(t)
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewGlobTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": filepath.Join(root, "**", "*.txt")})
		wantNoForbidden(t, m, "a.txt", "s.txt", "t.txt", "l.txt")
	})
	t.Run("list_dir recursive", func(t *testing.T) {
		root, secret := walkTree(t)
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewListDirTool(fsbuiltins.Options{Gate: g}), map[string]any{"path": root, "recursive": true})
		wantNoForbidden(t, m, "a.txt", "s.txt", "t.txt", "l.txt")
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
		if note, _ := m["note"].(string); !strings.Contains(note, "skipped by policy: "+secret) {
			t.Fatalf("note = %q", note)
		}
	})
	t.Run("shown through the caller's spelling", func(t *testing.T) {
		root, secret := walkTree(t)
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Fatal(err)
		}
		g := forbidGate(t, forbidDir(secret))
		m := call(t, fsbuiltins.NewGrepTool(fsbuiltins.Options{Gate: g}), map[string]any{"pattern": "needle", "path": alias})
		wantNoForbidden(t, m, "a.txt", "s.txt", "t.txt")
		if note := m["note"].(string); !strings.Contains(note, filepath.Join(alias, "secret")) {
			t.Fatalf("note = %q, want the skip shown under %s", note, alias)
		}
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
			wantNoForbidden(t, m, "", "s.txt", "t.txt", "sub")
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
	wantNoForbidden(t, m, "ok.txt")
	if n := matchCount(m); n != 1 {
		t.Fatalf("matches = %d, want 1: %v", n, m)
	}
	note := m["note"].(string)
	if !strings.Contains(note, key) || !strings.Contains(note, link) {
		t.Fatalf("note = %q, want both the file and the link to it", note)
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
