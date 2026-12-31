package bundle

// TestInstall_HTTPMirror_FR002Leg is UNIT-6's AC-005 obligation (spec
// FR-002): "a bundle is installed from a URL the test serves, through
// channels.Registry.Open → Channel.Fetch". This exercises Install's
// full UNIT-5 pipeline against the http_mirror channel via a
// TEST-LOCAL registry built with WithChannelRegistry — the production
// registry constructed in core/rpc/api.go does NOT register
// http_mirror until UNIT-7's commit (plan.md Rule 2: the gate must
// exist before the fetch-from-a-caller-supplied-URL primitive is
// armed in production wiring). Exercising the pipeline here, package-
// scoped and gated behind an explicit test-only registry, is exactly
// what UNIT-6's task file sanctions: "it is acceptable for UNIT-6 to
// land the channel package and its tests; it is not acceptable for a
// commit to register the http factory into the production registry."

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/bundle/cache"
	"github.com/kameas-ai/kenaz-harness/core/bundle/channels"
	httpchannel "github.com/kameas-ai/kenaz-harness/core/bundle/channels/http"
	"github.com/kameas-ai/kenaz-harness/core/bundle/channels/localpath"
	"github.com/kameas-ai/kenaz-harness/core/bundle/integrity"
	"github.com/kameas-ai/kenaz-harness/core/secrets"
)

func TestInstall_HTTPMirror_FR002Leg(t *testing.T) {
	artifactBytes := []byte("bytes served over http_mirror for FR-002")
	digest := sha256Hex(artifactBytes)
	manifestYAML := `schema_version: 1
name: remote-bundle
version: 1.0.0
license: MIT
artifacts:
  - name: policy.toml
    kind: policy
    path: policy/policy.toml
    content_hash: "` + digest + `"
`
	mux := http.NewServeMux()
	mux.HandleFunc("/kenaz.yaml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(manifestYAML))
	})
	mux.HandleFunc("/policy/policy.toml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(artifactBytes)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// A test-local registry with BOTH local_path (harmless, unused
	// here) and http_mirror registered — never the production registry
	// NewDefaultRegistry() builds, which UNIT-7 alone extends with
	// http_mirror.
	reg := channels.NewRegistry()
	if err := reg.Register(localpath.Kind, localpath.Factory); err != nil {
		t.Fatalf("register local_path: %v", err)
	}
	if err := reg.Register(httpchannel.Kind, httpchannel.Factory); err != nil {
		t.Fatalf("register http_mirror: %v", err)
	}

	rw := &memReadWriter{}
	casDir := t.TempDir()
	realCAS, err := cache.New(casDir)
	if err != nil {
		t.Fatalf("cache.New: %v", err)
	}
	api := NewAPI(
		WithReader(rw), WithWriter(rw),
		WithCAS(CASFromCache(realCAS)),
		WithChannelRegistry(reg),
		WithSecretsResolver(secrets.NoopResolver{}),
		// This test is about the fetch leg, and its fixture is unsigned.
		// Since HARNESSBE-011 the default ("optional") requires a
		// signature for every channel but local_path, so the test names
		// the operator's explicit opt-out ("forbidden": no signature
		// checking) instead. TestInstall_HTTPMirror_UnsignedRefusedByDefault
		// covers the default.
		WithSigningPolicyFunc(func() integrity.SigningPolicy { return integrity.SigningForbidden }),
	)

	got, err := api.Install(context.Background(), InstallRequest{Kind: httpchannel.Kind, URL: srv.URL})
	if err != nil {
		t.Fatalf("Install over http_mirror: %v", err)
	}
	if got.Name != "remote-bundle" {
		t.Errorf("Install returned %+v", got)
	}
	if strings.Contains(got.Tier, "(uncached)") {
		t.Errorf("freshly-installed remote bundle should not carry (uncached); got tier=%q", got.Tier)
	}
	if !realCAS.Has(digest) {
		t.Fatalf("artifact digest %s not present in CAS after an http_mirror install", digest)
	}

	// The whole point of routing through the CAS: no local directory
	// backs this install at all (Path was never set), and Get still
	// resolves the artifact from the CAS.
	got2, err := api.Get(context.Background(), "remote-bundle")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(got2.Artifacts) != 1 || got2.Artifacts[0].ContentHash != digest {
		t.Fatalf("Get = %+v, want 1 artifact with digest %s", got2.Artifacts, digest)
	}
}

// HARNESSBE-011: under the default policy an unsigned bundle from a mirror
// is refused before any artifact is fetched or any lockfile row written.
// Before the fix "optional" installed it.
func TestInstall_HTTPMirror_UnsignedRefusedByDefault(t *testing.T) {
	var artifactFetched bool
	mux := http.NewServeMux()
	mux.HandleFunc("/kenaz.yaml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("schema_version: 1\nname: remote-bundle\nversion: 1.0.0\nlicense: MIT\nartifacts:\n  - name: p\n    kind: policy\n    path: p.toml\n    content_hash: \"" + sha256Hex([]byte("x")) + "\"\n"))
	})
	mux.HandleFunc("/p.toml", func(w http.ResponseWriter, r *http.Request) {
		artifactFetched = true
		_, _ = w.Write([]byte("x"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	reg := channels.NewRegistry()
	if err := reg.Register(httpchannel.Kind, httpchannel.Factory); err != nil {
		t.Fatal(err)
	}
	rw := &memReadWriter{}
	realCAS, err := cache.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api := NewAPI(WithReader(rw), WithWriter(rw), WithCAS(CASFromCache(realCAS)),
		WithChannelRegistry(reg), WithSecretsResolver(secrets.NoopResolver{}))

	_, err = api.Install(context.Background(), InstallRequest{Kind: httpchannel.Kind, URL: srv.URL})
	if err == nil || !strings.Contains(err.Error(), "no signatures") {
		t.Fatalf("Install = %v, want a refusal for the unsigned remote bundle", err)
	}
	if artifactFetched {
		t.Fatal("an artifact was fetched before the signature check refused the bundle")
	}
}

func TestEffectiveSigningPolicy(t *testing.T) {
	for _, c := range []struct {
		in   integrity.SigningPolicy
		kind string
		want integrity.SigningPolicy
	}{
		{integrity.SigningOptional, "local_path", integrity.SigningOptional},
		{integrity.SigningOptional, "http_mirror", integrity.SigningRequired},
		{integrity.SigningOptional, "git", integrity.SigningRequired},
		{integrity.SigningRequired, "local_path", integrity.SigningRequired},
		{integrity.SigningForbidden, "http_mirror", integrity.SigningForbidden},
	} {
		if got := effectiveSigningPolicy(c.in, c.kind); got != c.want {
			t.Errorf("effectiveSigningPolicy(%v, %q) = %v, want %v", c.in, c.kind, got, c.want)
		}
	}
}
