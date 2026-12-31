package serve

// Served-surface guard (sweep finding HARNESSBE-001).
//
// What the served harness must defend, and against whom:
//
//   - A web page in a browser on the Mac. Kenaz's host forwarder already
//     refuses foreign Host/Origin (kenaz internal/forwarder/hostguard.go),
//     but the harness must not depend on every client path going through
//     it: an old image with no in-guest gate exposes :7880 to the Mac
//     directly. Hence the Host and Origin checks below (DNS rebinding,
//     cross-site WebSocket; OWASP ASVS 5.0 V3.5.1, V4.4.2).
//
//   - Any process inside the workbench VM, above all the agent's own tools.
//     The harness spawns them (bash, MCP stdio servers, hooks) as its own
//     uid, kenaz-harness. Loopback traffic inside the guest bypasses the
//     in-guest kenaz-app-gate (kenaz-workbench guest/app-gate: nftables
//     redirects only non-loopback traffic to the gate). A process that can
//     read the bearer token can call Confirm_Resolve / Permissions_Resolve
//     and approve its own parked tool calls (OWASP LLM06 Excessive Agency).
//     So the token is never written into a response for such a caller,
//     never left in the environment children inherit, and the process is
//     made non-dumpable so /proc/<pid>/{environ,mem} are closed to the
//     same uid (see hardenProcess).
//
// Who gets the token (the page shell's <meta name="harness-token">):
// decided per request by bootstrapTrust, which looks at the TCP peer, not at
// anything the client wrote in the request:
//
//   - A peer that is not this machine (not loopback, not one of this
//     machine's interface addresses). That is the Mac's forwarder on an
//     image with no gate; host-ingress.nix admits only the Mac's address.
//     An operator who binds a non-loopback address is choosing this.
//   - A loopback peer whose socket belongs to the kenaz-app-gate user, and
//     only while the gate reports mode=enforce. The gate admits a request
//     only with the per-session X-Kenaz-App-Gate credential that the Kenaz
//     forwarder adds and that no guest process except root and the gate can
//     read. In open mode (a Kenaz older than 1.49.0 writes no gate token)
//     the gate passes every loopback client through, so it vouches for
//     nobody and the token is not handed out.
//   - Every other local peer (any other uid, including kenaz-harness
//     itself) gets 403 for the page shell and never sees the token.
//
// Fail closed: when no token is configured the server mints one at start
// (New). There is no unauthenticated mode any more.

import (
	"crypto/rand"
	"encoding/base64"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
)

const (
	// EnvAllowedHosts is an optional comma-separated list of extra DNS
	// names the served surface answers to (Host header). Loopback names
	// and IP literals are always accepted; an IP literal cannot be
	// rebound, a DNS name can.
	EnvAllowedHosts = "HARNESS_SERVE_ALLOWED_HOSTS"

	// EnvTrustLoopback, set to "1", hands the token to every loopback
	// peer. Local development only (a desktop `--serve` run on a Mac,
	// where there is no gate and no /proc/net). Never set it in a
	// workbench image: it gives the token to the agent's own tools.
	EnvTrustLoopback = "HARNESS_SERVE_TRUST_LOOPBACK"

	// AppGateUser is the guest user kenaz-app-gate runs as
	// (kenaz-workbench guest/distro-headless/modules/app-gate.nix).
	AppGateUser = "kenaz-app-gate"

	// AppGateStatusFile is where kenaz-app-gate records its mode
	// ("mode=enforce" / "mode=open-no-token"), world-readable.
	AppGateStatusFile = "/run/kenaz-app-gate-status/status"
)

// TakeTokenFromEnv returns HARNESS_SERVE_TOKEN and removes it from this
// process's environment. Tool subprocesses (bash, MCP stdio servers, hooks)
// are started with os.Environ(), so a token left there is handed to the
// agent. Both served entry points call this before anything is spawned.
func TakeTokenFromEnv() string {
	t := os.Getenv(EnvToken)
	_ = os.Unsetenv(EnvToken)
	return t
}

// ScrubGuestSessionSecrets removes every per-session secret
// (childenv.Denied: the served bearer token, the Kenaz session token in both
// spellings, and the auth-broker token and access token) from this
// process's environment, so tool subprocesses do not inherit them.
//
// SIGIL_INGEST_TOKEN is the session token Kenaz derives the kenaz-app-gate
// credential from (kenaz internal/workbench/tartvm/appgate.go:
// HMAC-SHA256(session token, label || workbench id)); HARNESS_VM_TOKEN is
// the same value for kenaz-harness-vm. A tool that inherited either could
// compute X-Kenaz-App-Gate, call the gate on 127.0.0.1:27880 and be served
// the page shell with the bearer token as if it were Kenaz. A tool holding
// KENAZ_AUTH_BROKER_TOKEN can ask the Mac's auth broker for the user's
// access tokens.
//
// Both served entry points call it after TakeTokenFromEnv and
// authbroker.TakeConfigFromEnv (which keep what the harness needs in
// memory) and before anything is spawned. Every spawn site also filters
// its child's environment through core/childenv, so this is one of two
// layers, not the only one.
func ScrubGuestSessionSecrets() { childenv.ScrubProcess() }

// HardenProcess makes the served process non-dumpable on Linux (no-op
// elsewhere), so the same-uid tool subprocesses cannot read the token from
// /proc/<pid>/environ or /proc/<pid>/mem. Call it once, early, in served
// mode only.
func HardenProcess() error { return hardenProcess() }

// mintToken returns a fresh 256-bit bearer token, base64url without padding.
func mintToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ─── Host / Origin ────────────────────────────────────────────────────────

// hostAllowed reports whether a request's Host names this server in a way a
// DNS-rebinding page cannot reproduce: an IP literal, "localhost", or a name
// listed in extra.
func hostAllowed(hostHeader string, extra map[string]bool) bool {
	h := strings.ToLower(strings.TrimSpace(hostHeader))
	if h == "" {
		return false
	}
	name := h
	if hn, _, err := net.SplitHostPort(h); err == nil {
		name = hn
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	if name == "" {
		return false
	}
	if name == "localhost" || net.ParseIP(name) != nil {
		return true
	}
	return extra[name]
}

// originAllowed reports whether a request may proceed on Origin grounds.
// An absent Origin is a non-browser client (curl, the Go tests, a native
// caller); it still needs the bearer token. A present Origin must be the
// request's own origin, http://<Host>: the Kenaz iframe loads
// http://127.0.0.1:<forwarder port>/ and the forwarder keeps that Host. A
// "null" or foreign Origin is refused.
func originAllowed(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// parseAllowedHosts reads EnvAllowedHosts.
func parseAllowedHosts(raw string) map[string]bool {
	out := map[string]bool{}
	for _, h := range strings.Split(raw, ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			out[h] = true
		}
	}
	return out
}

// guardMiddleware applies the Host check to every route except /healthz
// (a liveness probe that carries nothing), and the Origin check to every
// route that changes state or carries RPC/stream traffic: /rpc, /ws, and any
// method other than GET/HEAD/OPTIONS.
func (s *Server) guardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		if !hostAllowed(r.Host, s.allowedHosts) {
			s.log.Warn("harness.serve.refused", "reason", "foreign-host", "path_class", pathClass(r.URL.Path))
			http.Error(w, `{"error":"forbidden host"}`, http.StatusForbidden)
			return
		}
		stateful := r.URL.Path == "/rpc" || r.URL.Path == "/ws" ||
			(r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions)
		if stateful && !originAllowed(r) {
			s.log.Warn("harness.serve.refused", "reason", "foreign-origin", "path_class", pathClass(r.URL.Path))
			http.Error(w, `{"error":"forbidden origin"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// pathClass is a value-free label for logs (never the attacker-chosen path).
func pathClass(p string) string {
	switch p {
	case "/rpc", "/ws", "/healthz", "/":
		return p
	}
	return "static"
}

// isJSONContentType reports whether ct names application/json.
func isJSONContentType(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	return err == nil && mt == "application/json"
}

// ─── token bootstrap ──────────────────────────────────────────────────────

// bootstrapTrustFunc decides whether the client of r may receive the bearer
// token in the page shell. reason is a fixed word for the log.
type bootstrapTrustFunc func(r *http.Request) (ok bool, reason string)

// peerUIDFunc returns the uid owning the client socket of a TCP connection
// from remote to local on this machine.
type peerUIDFunc func(remote, local *net.TCPAddr) (uint32, error)

// bootstrapPolicy is the production bootstrapTrustFunc's state.
type bootstrapPolicy struct {
	trustLoopback bool
	localAddrs    func() ([]net.Addr, error)
	peerUID       peerUIDFunc // nil on platforms without /proc/net
	gateUID       func() (uint32, bool)
	gateEnforcing func() bool
}

func newBootstrapPolicy() *bootstrapPolicy {
	return &bootstrapPolicy{
		trustLoopback: os.Getenv(EnvTrustLoopback) == "1",
		localAddrs:    net.InterfaceAddrs,
		peerUID:       platformPeerUID,
		gateUID:       lookupUID(AppGateUser),
		gateEnforcing: func() bool { return gateStatusEnforcing(AppGateStatusFile) },
	}
}

func (p *bootstrapPolicy) trust(r *http.Request) (bool, string) {
	remote, err := net.ResolveTCPAddr("tcp", r.RemoteAddr)
	if err != nil {
		return false, "no-peer"
	}
	if !p.isLocal(remote.IP) {
		return true, "off-box-peer"
	}
	if p.trustLoopback {
		return true, "trust-loopback-dev"
	}
	if p.peerUID == nil {
		return false, "local-peer-unverifiable"
	}
	la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return false, "no-local-addr"
	}
	local, err := net.ResolveTCPAddr("tcp", la.String())
	if err != nil {
		return false, "no-local-addr"
	}
	uid, err := p.peerUID(remote, local)
	if err != nil {
		return false, "peer-uid-unknown"
	}
	gate, ok := p.gateUID()
	if !ok || uid != gate {
		return false, "local-peer-not-gate"
	}
	if !p.gateEnforcing() {
		return false, "gate-not-enforcing"
	}
	return true, "app-gate"
}

// isLocal reports whether ip is loopback or one of this machine's addresses.
func (p *bootstrapPolicy) isLocal(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	addrs, err := p.localAddrs()
	if err != nil {
		// Cannot tell: treat as local, which is the stricter branch.
		return true
	}
	for _, a := range addrs {
		var aip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			aip = v.IP
		case *net.IPAddr:
			aip = v.IP
		}
		if aip != nil && aip.Equal(ip) {
			return true
		}
	}
	return false
}

// gateStatusEnforcing reports whether kenaz-app-gate's status file says
// mode=enforce. Absent or unreadable = not enforcing.
func gateStatusEnforcing(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "mode=enforce" {
			return true
		}
	}
	return false
}
