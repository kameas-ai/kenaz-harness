package fs

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
)

// forbidEngine is a real Cedar engine that permits every read and forbids
// reads of dir and everything below it.
func forbidEngine(t *testing.T, dir string) *cedar.Engine {
	t.Helper()
	eng, err := cedar.NewEngine(cedar.Options{LoadFromDisk: false, IncludeEmbedded: false})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	src := "permit (principal, action == Action::\"read_filesystem\", resource);\n" +
		"forbid (principal, action == Action::\"read_filesystem\", resource) when {\n" +
		"    context.canonical_path == " + cedar.QuoteString(dir) + " ||\n" +
		"    context.canonical_path like " + cedar.QuoteLikePrefix(dir+"/") + "\n};\n"
	if err := eng.SetPolicyText("forbidden_test.cedar", []byte(src)); err != nil {
		t.Fatalf("SetPolicyText: %v", err)
	}
	return eng
}

func canon(t *testing.T, p string) string {
	t.Helper()
	c, err := Canonicalize(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Forbidden answers exactly the Deny evaluate gives, on the lexical path
// and on where a link really lands, and never prompts.
func TestForbidden_MatchesEvaluateDeny(t *testing.T) {
	t.Parallel()
	root := canon(t, t.TempDir())
	secret := filepath.Join(root, "secret")
	if err := os.MkdirAll(secret, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secret, "k"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "l")
	if err := os.Symlink(filepath.Join(secret, "k"), link); err != nil {
		t.Fatal(err)
	}
	p := &stubPrompter{response: PromptAllowOnce}
	g := NewGate(GateOptions{Engine: forbidEngine(t, secret), Prompter: p})
	ctx := context.Background()

	for _, tc := range []struct {
		path string
		want bool
	}{
		{secret, true},
		{filepath.Join(secret, "k"), true},
		{filepath.Join(secret, "missing"), true},
		{link, true}, // judged on where it points
		{root, false},
		{filepath.Join(root, "other"), false},
	} {
		resolved, _ := resolveFor(OpRead, tc.path)
		got, why := g.Forbidden(ctx, OpRead, tc.path, resolved, "")
		d, err := g.Evaluate(ctx, OpRead, tc.path)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want || (d.Outcome == cedar.Deny) != tc.want {
			t.Fatalf("%s: Forbidden = %v (%s), Evaluate = %v; want forbidden=%v", tc.path, got, why, d.Outcome, tc.want)
		}
	}
	if p.last.CanonicalPath != "" {
		t.Fatalf("a prompt was raised for %s (the engine allowed every other path)", p.last.CanonicalPath)
	}
}

// Forbidden is deny-only: a request nothing decides is not forbidden, and
// it raises no prompt and leaves no grant (the next Evaluate still asks).
func TestForbidden_NeverPromptsOrGrants(t *testing.T) {
	t.Parallel()
	p := &stubPrompter{response: PromptAllowOnce}
	g := NewGate(GateOptions{Engine: &stubEngine{outcome: cedar.NotApplicable}, Prompter: p})
	path := canon(t, filepath.Join(t.TempDir(), "f"))
	if f, _ := g.Forbidden(context.Background(), OpRead, path, "", ""); f {
		t.Fatal("NotApplicable reported as forbidden")
	}
	if p.last.CanonicalPath != "" {
		t.Fatal("Forbidden prompted")
	}
	if g.hasTransientGrant(OpRead, path, path) {
		t.Fatal("Forbidden added a grant")
	}
	var nilGate *Gate
	if f, _ := nilGate.Forbidden(context.Background(), OpRead, path, "", ""); f {
		t.Fatal("a nil gate forbade a path")
	}
}
