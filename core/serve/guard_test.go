package serve_test

// HARNESSBE-001 regression tests for the served-surface guard. Each of these
// failed on a8c9020 (before the guard): GET / returned the token to any
// client, no Host or Origin was checked, a text/plain POST ran an RPC, and
// an empty token meant no auth at all.

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"golang.org/x/net/websocket"

	"github.com/kameas-ai/kenaz-harness/core/serve"
)

// An unauthenticated GET / from a local peer the bootstrap policy does not
// vouch for — here the test process itself, standing in for the agent's own
// tools curl-ing 127.0.0.1:7880 — gets 403 and no token. This runs the
// PRODUCTION policy (no test override): on Linux the peer uid is looked up
// in /proc/net and is not kenaz-app-gate's; elsewhere a local peer is
// unverifiable. Either way: refused.
func TestGuard_UntrustedLocalPeerGetsNoToken(t *testing.T) {
	t.Setenv(serve.EnvTrustLoopback, "")
	_, baseURL, cancel := newTestServerWithStatic(t, "secret-token-value")
	defer cancel()

	for _, p := range []string{"/", "/index.html", "/sessions/abc"} {
		resp, err := http.Get(baseURL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s: want 403, got %d", p, resp.StatusCode)
		}
		if strings.Contains(string(body), "secret-token-value") || strings.Contains(string(body), "harness-token") {
			t.Errorf("GET %s: response leaks the token: %s", p, body)
		}
	}
	// Assets carry no secret and stay public.
	resp, err := http.Get(baseURL + "/assets/app.js")
	if err != nil {
		t.Fatalf("GET asset: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("asset: want 200, got %d", resp.StatusCode)
	}
}

func TestGuard_ForeignHostRefused(t *testing.T) {
	_, baseURL, cancel := newTestServerWithStatic(t, "tok", trustedShell)
	defer cancel()

	do := func(method, path, host, body string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, baseURL+path, strings.NewReader(body))
		req.Host = host
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		resp.Body.Close()
		return resp
	}

	// A DNS-rebinding page names its own domain as Host.
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodPost, "/rpc"},
		{http.MethodGet, "/ws"},
	} {
		if r := do(c.method, c.path, "attacker.example:7880", `{"method":"AppInfo"}`); r.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s with foreign Host: want 403, got %d", c.method, c.path, r.StatusCode)
		}
	}
	// Loopback names and IP literals pass.
	for _, h := range []string{"127.0.0.1:50001", "localhost:50001", "[::1]:7880", "192.168.64.5:7880"} {
		if r := do(http.MethodPost, "/rpc", h, `{"method":"AppInfo","params":{}}`); r.StatusCode != http.StatusOK {
			t.Errorf("Host %q: want 200, got %d", h, r.StatusCode)
		}
	}
	// /healthz is exempt (a probe; it carries nothing).
	if r := do(http.MethodGet, "/healthz", "attacker.example", ""); r.StatusCode != http.StatusOK {
		t.Errorf("/healthz with foreign Host: want 200, got %d", r.StatusCode)
	}
}

func TestGuard_AllowedHostsEnv(t *testing.T) {
	t.Setenv(serve.EnvAllowedHosts, "harness.workbench.internal")
	_, baseURL, cancel := newTestServer(t, "tok")
	defer cancel()
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/rpc", strings.NewReader(`{"method":"AppInfo","params":{}}`))
	req.Host = "harness.workbench.internal:7880"
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("configured host: want 200, got %d", resp.StatusCode)
	}
}

func TestGuard_ForeignOriginRefusedOnRPC(t *testing.T) {
	_, baseURL, cancel := newTestServer(t, "tok")
	defer cancel()

	post := func(origin string) int {
		req, _ := http.NewRequest(http.MethodPost, baseURL+"/rpc", strings.NewReader(`{"method":"AppInfo","params":{}}`))
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, o := range []string{"https://attacker.example", "null", "http://localhost:1"} {
		if got := post(o); got != http.StatusForbidden {
			t.Errorf("Origin %q: want 403, got %d", o, got)
		}
	}
	if got := post(baseURL); got != http.StatusOK {
		t.Errorf("own Origin: want 200, got %d", got)
	}
	if got := post(""); got != http.StatusOK {
		t.Errorf("no Origin (non-browser client): want 200, got %d", got)
	}
}

// A cross-site "simple" POST (text/plain) needs no preflight; it must not
// reach dispatch even with a valid token.
func TestGuard_RPCRequiresJSONContentType(t *testing.T) {
	_, baseURL, cancel := newTestServer(t, "tok")
	defer cancel()
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/rpc", strings.NewReader(`{"method":"AppInfo","params":{}}`))
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain: want 415, got %d", resp.StatusCode)
	}
}

func TestGuard_WSForeignOriginRefused(t *testing.T) {
	_, baseURL, cancel := newTestServer(t, "tok")
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws"

	cfg, err := websocket.NewConfig(wsURL, "https://attacker.example")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Header = http.Header{"Authorization": {"Bearer tok"}}
	if ws, err := websocket.DialConfig(cfg); err == nil {
		ws.Close()
		t.Fatal("WS upgrade with a foreign Origin succeeded; want refused")
	}
}

func TestGuard_WSWithoutCredentialRefused(t *testing.T) {
	_, baseURL, cancel := newTestServer(t, "tok")
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws"

	cfg, err := websocket.NewConfig(wsURL, wsOrigin(wsURL))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Protocol = []string{"harness-v1"}
	if ws, err := websocket.DialConfig(cfg); err == nil {
		ws.Close()
		t.Fatal("WS upgrade without a credential succeeded; want refused")
	}
}

func TestTakeTokenFromEnv_RemovesIt(t *testing.T) {
	t.Setenv(serve.EnvToken, "from-env")
	if got := serve.TakeTokenFromEnv(); got != "from-env" {
		t.Fatalf("TakeTokenFromEnv = %q", got)
	}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, serve.EnvToken+"=") {
			t.Fatalf("%s still in the environment children inherit", serve.EnvToken)
		}
	}
}

// The served harness inherits kenaz-meta.env, which carries the session
// token the app-gate credential is derived from and the host auth-broker
// credentials. Tools must inherit none of them.
func TestScrubGuestSessionSecrets_RemovesThem(t *testing.T) {
	keys := []string{"SIGIL_INGEST_TOKEN", "HARNESS_VM_TOKEN", "KENAZ_AUTH_BROKER_TOKEN", "KENAZ_AUTH_ACCESS_TOKEN"}
	for _, k := range keys {
		t.Setenv(k, "session-secret")
	}
	serve.ScrubGuestSessionSecrets()
	for _, kv := range os.Environ() {
		for _, k := range keys {
			if strings.HasPrefix(kv, k+"=") {
				t.Fatalf("%s still in the environment children inherit", k)
			}
		}
	}
}
