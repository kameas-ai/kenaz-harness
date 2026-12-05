// Package serve implements the harness HTTP/WebSocket served mode.
//
// When the harness is launched with --serve (or HARNESS_SERVE_LISTEN is set),
// it skips the Wails desktop path and instead exposes a subset of the
// core/rpc API surface over HTTP so a browser in the same VM can reach it.
//
// # Protocol
//
// POST /rpc   — JSON-RPC-style body {method: string, params: any}
//
//	→ 200 {result: any} or {error: string}
//
// GET  /ws    — WebSocket; connect then send {method: string, params: any}
//
//	→ server streams {event: string, data: any} frames until close
//
// GET  /healthz — unauthenticated; returns 200 {"ok":true}
//
// GET  / (and all other paths) — serves the embedded dist-served bundle.
// The page shell (served.html) carries the bearer token in a
// <meta name="harness-token"> tag ONLY for a client that bootstrapTrust
// vouches for (guard.go): the Mac forwarder through the enforcing in-guest
// app gate, or an off-box peer. Any other local client — the agent's own
// tools included — gets 403 for the shell and never sees the token.
//
// # Auth
//
// All endpoints except /healthz and static assets require:
//
//	Authorization: Bearer <token>
//
// where <token> matches HARNESS_SERVE_TOKEN.  Comparison is constant-time.
// A missing or wrong token yields 401.  When HARNESS_SERVE_TOKEN is empty the
// server mints a random per-process token: there is no unauthenticated mode.
//
// Every route but /healthz also checks Host (IP literal, localhost, or
// HARNESS_SERVE_ALLOWED_HOSTS), and /rpc, /ws and every non-GET request check
// that a present Origin is the request's own origin. See guard.go.
//
// # Embedding the bundle
//
// The caller (main.go) is responsible for embedding frontend/dist-served via
// //go:embed and passing the resulting fs.FS to New.  This keeps core/serve
// free of a direct dependency on the build artifact layout.
// When staticFS is nil the static-file handler returns 404 (test / minimal
// deployments).
package serve

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/websocket"

	"github.com/kameas-ai/kenaz-harness/core/logging"
	"github.com/kameas-ai/kenaz-harness/core/mcp/connectors"
	"github.com/kameas-ai/kenaz-harness/core/rpc"
	agentsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/agents"
	documentsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/documents"
	elicitview "github.com/kameas-ai/kenaz-harness/core/rpc/views/elicit"
	llmview "github.com/kameas-ai/kenaz-harness/core/rpc/views/llm"
	permissionsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/permissions"
	searchview "github.com/kameas-ai/kenaz-harness/core/rpc/views/search"
	sessionsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/sessions"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/settings"
	"github.com/kameas-ai/kenaz-harness/core/serve/authbroker"
)

const (
	// DefaultListenAddr is the default bind address for serve mode when
	// neither --listen nor HARNESS_SERVE_LISTEN is given: loopback only.
	// The workbench passes --listen 0.0.0.0:7880 explicitly
	// (kenaz-workbench nix/apps/kenaz-harness/live-entrypoint.sh), because
	// on an image without the in-guest app gate the Mac forwarder dials the
	// guest's network address directly.
	DefaultListenAddr = "127.0.0.1:7880"

	// EnvListenAddr is the env var that overrides the default listen address.
	EnvListenAddr = "HARNESS_SERVE_LISTEN"

	// EnvToken is the env var holding the bearer token (constant-time compared).
	EnvToken = "HARNESS_SERVE_TOKEN"

	// EnvStreamQueueCap overrides the per-WebSocket-client frame queue
	// depth (see [WithStreamQueueCap]). KENAZ_-prefixed rather than
	// HARNESS_SERVE_-prefixed because this is a workbench-provisioning
	// concern set by the image, the same class as KENAZ_HARNESS_WORKSPACE
	// and KENAZ_MCP_ALLOWLIST — not a serve.New-level transport setting
	// like EnvListenAddr/EnvToken above.
	//
	// SD-16 (served-mode-is-a-real-mode-01PMZ707 WP08): WithStreamQueueCap's
	// docstring named TWO purposes — making the truncation path
	// deterministic in tests (which sets it directly via the option, no env
	// needed) and "capping per-client memory in a very constrained
	// workbench" — but nothing wired the second one to any configuration
	// surface; both served entry points called serve.New with no
	// WithStreamQueueCap option at all, so streamQueueCap() always fell to
	// the default outside a test. This env var IS that surface.
	EnvStreamQueueCap = "KENAZ_SERVE_STREAM_QUEUE_CAP"
)

// StreamQueueCapFromEnv reads [EnvStreamQueueCap] via getenv and returns the
// parsed value, or 0 if the var is absent, empty, non-numeric, or <= 0 —
// [WithStreamQueueCap]'s own contract is that values <= 0 keep the default,
// so callers can pass this straight through unconditionally:
//
//	serve.WithStreamQueueCap(serve.StreamQueueCapFromEnv(os.Getenv))
//
// Shared by both served entry points (main.go, cmd/harness-served/main.go)
// so they read this one way, not two — "both served entry points must
// agree" applies to config surfaces as much as to signal handling.
func StreamQueueCapFromEnv(getenv func(string) string) int {
	raw := getenv(EnvStreamQueueCap)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// tokenPlaceholder is the HTML comment that served.html uses as a slot for
// the injected bearer-token meta tag.
const tokenPlaceholder = "<!--HARNESS_TOKEN_META-->"

// cspPlaceholder is the sentinel that the Vite `inject-csp` plugin normally
// substitutes at build time (see frontend/vite.config.ts). The server
// replaces it defensively at serve time so a bundle that shipped the raw
// placeholder (e.g. built without the plugin) can never serve a literal
// "__CSP_PLACEHOLDER__" as its Content-Security-Policy.
const cspPlaceholder = "__CSP_PLACEHOLDER__"

// servedCSP is the Content-Security-Policy for served mode. It must be kept
// in sync with SERVED_CSP in frontend/vite.config.ts. Unlike the desktop
// production CSP (connect-src 'none'), served mode allows same-origin
// connect-src so the browser can reach /rpc and /ws on the harness server.
//
// script-src carries a CSP hash-source (not 'unsafe-inline') that allowlists
// exactly one inline script: the "read ?theme= before first paint" snippet
// in served.html (P0 theme fix). If that script's text ever changes, this
// hash AND THEME_SCRIPT_HASH in frontend/vite.config.ts must be
// recomputed together — see the comment there.
const servedCSP = "default-src 'none'; connect-src 'self'; " +
	"script-src 'self' 'sha256-S9VfhoaWcxszZps4jluBpniHVTyGsrOIZlLNj5x7ekE='; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"font-src 'self'; base-uri 'none'; form-action 'none'; " +
	"frame-ancestors 'none'; object-src 'none'"

// Server is the harness HTTP/WS server for served mode.  Construct with New
// and call Serve to block until the context is cancelled.
type Server struct {
	api         *rpc.API
	bus         *rpc.EventBus // in-process event bus for real-time WS push
	token       string
	staticFS    fs.FS // embedded dist-served bundle; nil → 404 for static paths
	log         *slog.Logger
	srv         *http.Server
	authSession *authbroker.Session    // nil when serve mode is not wired with auth (tests / anonymous)
	fleetEnroll *FleetEnrollSupervisor // nil outside a workbench
	elicit      elicitview.ElicitAPI   // nil → falls back to api.Elicit(); injected for a stable pending surface
	queueCap    int                    // per-WS-client frame queue depth; 0 → defaultStreamQueueCap
	connectors  *connectors.Supervisor // nil → Connectors_* report "not provisioned" (spec 091 D11)

	// minted is true when no token was configured and New generated one.
	minted bool
	// allowedHosts holds the extra DNS names from EnvAllowedHosts.
	allowedHosts map[string]bool
	// bootstrapTrust decides who receives the token in the page shell.
	bootstrapTrust bootstrapTrustFunc

	// baseCtx is the server's lifetime context, captured in Serve. It is
	// the context handed to RPCs that spawn work OUTLIVING the HTTP
	// request that started them — see backgroundCtx.
	baseCtx context.Context
}

// backgroundCtx returns a context scoped to the SERVER's lifetime rather
// than to one HTTP request.
//
// This is not a nicety. LLM_StartStream returns a subscription id
// immediately and leaves the chat runner streaming in a goroutine; the
// tokens arrive later over the WebSocket. Handing it r.Context() means
// the turn is cancelled the instant the POST response is written — the
// runner dies with "context canceled" on its first history read and the
// browser sits watching a stream that will never produce a token.
//
// The desktop transport has always had this right by accident: its
// bindings pass the long-lived Wails app context. This is the served
// equivalent, and it still cancels on shutdown so in-flight turns are
// torn down when the harness stops.
func (s *Server) backgroundCtx() context.Context {
	if s.baseCtx != nil {
		return s.baseCtx
	}
	return context.Background()
}

// ServerOption is a functional option for [New].
type ServerOption func(*Server)

// FleetTelemetryStatusResult is Fleet_TelemetryStatus in served mode: the
// export snapshot plus the enroll supervisor's.
type FleetTelemetryStatusResult struct {
	settings.FleetTelemetryStatusView
	Enroll *FleetEnrollStatus `json:"enroll,omitempty"`
}

// WithFleetEnroll exposes the enroll supervisor's status. nil is fine.
func WithFleetEnroll(sup *FleetEnrollSupervisor) ServerOption {
	return func(s *Server) { s.fleetEnroll = sup }
}

// WithAuthSession wires an [authbroker.Session] into the server.  When set,
// the Auth_State RPC method returns the current auth state.  When nil (default)
// Auth_State returns "anonymous".
func WithAuthSession(s *authbroker.Session) ServerOption {
	return func(srv *Server) { srv.authSession = s }
}

// WithElicitAPI wires a stable [elicitview.ElicitAPI] into the server so the
// Elicit_ListPending RPC and the elicit:pending:snapshot WS frame observe a
// single, long-lived pending-ask registry.
//
// This matters because [rpc.API.Elicit] returns a fresh zero-config stub on
// every call when the API was constructed with a nil core (the test chassis
// path), which would make any registered pending ask invisible to a later
// snapshot read. Production wiring (rpc.New(core)) already returns a stable
// surface, so this option is primarily used by tests and by callers that want
// to guarantee the pending registry the served frontend sees is the same one
// the tool layer writes to.
func WithElicitAPI(e elicitview.ElicitAPI) ServerOption {
	return func(srv *Server) { srv.elicit = e }
}

// WithConnectors wires the served-mode connector supervisor so the
// read-only Connectors_List / Connectors_Status RPC methods (spec 091
// D11) can report the whitelist, per-connector boot outcomes, and live
// health. When nil (default — tests, host-style embedding) both methods
// answer as "not provisioned".
func WithConnectors(sup *connectors.Supervisor) ServerOption {
	return func(srv *Server) { srv.connectors = sup }
}

// WithStreamQueueCap overrides the per-WebSocket-client frame queue depth
// (default [defaultStreamQueueCap]).
//
// The queue is what stands between a browser that stalls and the event bus
// that must not stall with it; see the backpressure policy in wsstream.go.
// Lower it to make the truncation path reachable deterministically in
// tests, or to cap per-client memory in a very constrained workbench.
// Values <= 0 keep the default.
func WithStreamQueueCap(n int) ServerOption {
	return func(srv *Server) { srv.queueCap = n }
}

// New constructs a Server backed by the given *rpc.API.
//
// staticFS is the embedded frontend/dist-served bundle (pass the fs.FS
// sub-rooted at the dist-served directory).  When nil, GET / returns 404.
//
// If token is empty it is taken from HARNESS_SERVE_TOKEN (and removed from
// the environment, see [TakeTokenFromEnv]); if that is empty too, New mints
// a random per-process token. Auth is never off.
//
// opts are optional [ServerOption] values, e.g. [WithAuthSession].
func New(api *rpc.API, addr, token string, staticFS fs.FS, log *slog.Logger, opts ...ServerOption) *Server {
	if addr == "" {
		addr = DefaultListenAddr
		if v := os.Getenv(EnvListenAddr); v != "" {
			addr = v
		}
	}
	if token == "" {
		token = TakeTokenFromEnv()
	}
	minted := false
	if token == "" {
		t, err := mintToken()
		if err != nil {
			// crypto/rand failing is not recoverable; refusing to serve is
			// the fail-closed answer.
			panic("serve: cannot mint a bearer token: " + err.Error())
		}
		token, minted = t, true
	}
	if log == nil {
		log = slog.Default()
	}

	s := &Server{
		api:            api,
		bus:            api.EventBus(),
		token:          token,
		minted:         minted,
		staticFS:       staticFS,
		log:            log,
		allowedHosts:   parseAllowedHosts(os.Getenv(EnvAllowedHosts)),
		bootstrapTrust: newBootstrapPolicy().trust,
	}
	for _, o := range opts {
		o(s)
	}

	// wsServer wraps handleWS with a custom handshake that:
	//  1. Selects exactly one sub-protocol from the client's offered list
	//     (required by the WS spec and by golang.org/x/net/websocket when
	//     the client offers multiple protocols).
	//  2. Preserves the auth-agnostic origin check from the default handler.
	//  When the client sends "harness-v1, harness-auth.<token>", the server
	//  selects "harness-v1" as the agreed protocol and the auth token is
	//  extracted from the offered list in checkAuth() (before upgrade).
	wsServer := websocket.Server{
		Handshake: func(cfg *websocket.Config, req *http.Request) error {
			// Parse Origin (mirrors the default Handler). guardMiddleware
			// has already refused a present Origin that is not this
			// request's own origin, before the upgrade.
			var err error
			cfg.Origin, err = websocket.Origin(cfg, req)
			if err != nil {
				return err
			}
			// Select exactly one protocol: prefer "harness-v1" if offered.
			// This resolves the AcceptHandshake "multiple protocols" error.
			for _, p := range cfg.Protocol {
				if p == "harness-v1" {
					cfg.Protocol = []string{"harness-v1"}
					return nil
				}
			}
			// No recognized control protocol — select nothing (pre-v2 compat).
			cfg.Protocol = nil
			return nil
		},
		Handler: websocket.Handler(s.handleWS),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.Handle("/ws", s.authMiddleware(&wsServer))
	mux.Handle("/rpc", s.authMiddleware(http.HandlerFunc(s.handleRPC)))
	// All other paths are served from the embedded static bundle. Assets
	// are public (they hold no secret); the page shell carries the token
	// only for a client bootstrapTrust vouches for (serveIndex).
	mux.HandleFunc("/", s.handleStatic)

	s.srv = &http.Server{
		Addr:              addr,
		Handler:           s.guardMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

// Serve starts listening and blocks until ctx is cancelled or the listener
// encounters a fatal error.  It always returns a non-nil error; a context
// cancellation surfaces as context.Canceled.
func (s *Server) Serve(ctx context.Context) error {
	// Capture the server-lifetime context for RPCs whose work outlives the
	// request that started them (see backgroundCtx).
	s.baseCtx = ctx

	ln, err := net.Listen("tcp", s.srv.Addr)
	if err != nil {
		return err
	}
	tokenSource := "configured"
	if s.minted {
		tokenSource = "minted"
	}
	s.log.Info("harness.serve.listening",
		"addr", s.srv.Addr,
		"auth", true,
		"token_source", tokenSource,
	)

	// Shut down when the context is cancelled. Recover panics (FR-003).
	go func() {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				logging.L().Error("serve.server.shutdown_goroutine.panic",
					"panic", fmt.Sprintf("%v", r),
					"stack", string(stack),
				)
			}
		}()
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(shutCtx)
	}()

	err = s.srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return context.Canceled
	}
	return err
}

// Addr returns the configured listen address.
func (s *Server) Addr() string { return s.srv.Addr }

// ─── auth middleware ───────────────────────────────────────────────────────

// authMiddleware wraps h with bearer-token validation. There is always a
// token (New mints one when none is configured).
func (s *Server) authMiddleware(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkAuth(r) {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// checkAuth returns true when auth is satisfied.  Constant-time token compare.
//
// Two auth paths are accepted (FR-004):
//  1. HTTP Authorization header: "Bearer <token>" — used by non-browser
//     clients (curl, the Go test client, etc.).
//  2. WebSocket sub-protocol: "harness-auth.<base64url-token>" — used by
//     browsers, which cannot set the Authorization header during a WS
//     handshake.  The client sends Sec-WebSocket-Protocol: harness-v1,
//     harness-auth.<base64(token)> and the server extracts the token from
//     the matching sub-protocol label.
func (s *Server) checkAuth(r *http.Request) bool {
	if s.token == "" {
		return false // unreachable: New always sets a token; fail closed regardless
	}
	// Path 1: Authorization header.
	hdr := r.Header.Get("Authorization")
	const bearerPrefix = "Bearer "
	if strings.HasPrefix(hdr, bearerPrefix) {
		provided := hdr[len(bearerPrefix):]
		return subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) == 1
	}
	// Path 2: Sec-WebSocket-Protocol sub-protocol auth.
	// The browser sends: Sec-WebSocket-Protocol: harness-v1, harness-auth.<base64token>
	// We scan the comma-separated list for a label starting with "harness-auth.".
	const wsAuthPrefix = "harness-auth."
	for _, proto := range strings.Split(r.Header.Get("Sec-Websocket-Protocol"), ",") {
		proto = strings.TrimSpace(proto)
		if strings.HasPrefix(proto, wsAuthPrefix) {
			encoded := proto[len(wsAuthPrefix):]
			// Re-pad the base64 string (the client strips trailing = characters).
			switch len(encoded) % 4 {
			case 2:
				encoded += "=="
			case 3:
				encoded += "="
			}
			decoded, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return false
			}
			return subtle.ConstantTimeCompare(decoded, []byte(s.token)) == 1
		}
	}
	return false
}

// ─── /healthz ─────────────────────────────────────────────────────────────

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"ok":true}` + "\n"))
}

// ─── static file serving ──────────────────────────────────────────────────

// handleStatic serves the embedded dist-served bundle.  GET / and GET
// /index.html both serve served.html with the token placeholder replaced.
// Asset requests (e.g. /assets/foo.js) are served verbatim.
//
// If staticFS is nil a 404 is returned immediately.
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if s.staticFS == nil {
		http.Error(w, "static bundle not available", http.StatusNotFound)
		return
	}

	// Normalise the path: strip leading slash and collapse dots.
	p := path.Clean(r.URL.Path)
	p = strings.TrimPrefix(p, "/")

	// Index: serve served.html with token injection regardless of the exact
	// path requested (SPA hash-router handles client-side routing).
	isIndex := p == "" || p == "." || p == "index.html" || !strings.Contains(p, ".")
	if isIndex {
		s.serveIndex(w, r)
		return
	}

	f, err := s.staticFS.Open(p)
	if err != nil {
		// Fall back to index for unknown paths so SPA deep-links work.
		s.serveIndex(w, r)
		return
	}
	defer f.Close() //nolint:errcheck

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		s.serveIndex(w, r)
		return
	}

	// Serve the file with a detected content type.
	ext := path.Ext(p)
	ct := mime.TypeByExtension(ext)
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// untrustedShellBody is the page a client gets when bootstrapTrust does not
// vouch for it. It names what to do, and carries no token.
const untrustedShellBody = "This page is available only through Kenaz.\n" +
	"Open the workbench in Kenaz (1.49.0 or later) to use the harness.\n"

// serveIndex reads served.html from the embedded FS, injects the token meta
// tag in place of <!--HARNESS_TOKEN_META--> for a trusted client, and writes
// it to w. Any other client gets 403 and no token (HARNESSBE-001).
func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	if ok, reason := s.bootstrapTrust(r); !ok {
		s.log.Warn("harness.serve.shell_refused", "reason", reason)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(untrustedShellBody))
		return
	}
	raw, err := fs.ReadFile(s.staticFS, "served.html")
	if err != nil {
		http.Error(w, "served.html not found in bundle", http.StatusInternalServerError)
		return
	}

	metaTag := fmt.Sprintf(`<meta name="harness-token" content=%q />`,
		s.token)
	injected := bytes.ReplaceAll(raw, []byte(tokenPlaceholder), []byte(metaTag))

	// Defensively substitute the CSP placeholder. The Vite `inject-csp` plugin
	// normally replaces it at build time; doing it here too means a bundle
	// built without that plugin can never serve a literal "__CSP_PLACEHOLDER__"
	// as its Content-Security-Policy (which would break the page). No-op when
	// the placeholder is already substituted.
	injected = bytes.ReplaceAll(injected, []byte(cspPlaceholder), []byte(servedCSP))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Prevent caching of the index so browsers always get a fresh token.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(injected)
}

// ─── /rpc ─────────────────────────────────────────────────────────────────

// RPCRequest is the JSON body for POST /rpc.
type RPCRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// RPCResponse is the JSON body returned by POST /rpc.
type RPCResponse struct {
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	// A browser can send a cross-site "simple" POST (text/plain) without a
	// preflight; requiring application/json closes that shape outright.
	if !isJSONContentType(r.Header.Get("Content-Type")) {
		writeJSON(w, http.StatusUnsupportedMediaType, RPCResponse{Error: "content type must be application/json"})
		return
	}
	var req RPCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, RPCResponse{Error: "bad request: " + err.Error()})
		return
	}

	result, err := s.dispatch(r.Context(), req.Method, req.Params)
	if err != nil {
		writeJSON(w, http.StatusOK, RPCResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, RPCResponse{Result: result})
}

// AuthStateResult is the response shape for the Auth_State RPC method.
// It exposes the current in-VM auth state to the served frontend so the UI
// can show signed-in vs anonymous vs signed-out without token bytes.
//
// Privacy: no token bytes, claims, email, or PII are included here.
type AuthStateResult struct {
	// State is one of "anonymous", "signed_in", or "signed_out".
	State string `json:"state"`
}

// decodeDocumentsParams decodes Documents_* params, reporting a malformed
// payload in the contract's error form (contracts/documents-rpc.md §4) so
// the client's code parser sees bad_params rather than a bare string.
func decodeDocumentsParams(method string, params json.RawMessage, v any) error {
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	if err := json.Unmarshal(params, v); err != nil {
		return &documentsview.Error{Code: documentsview.CodeBadParams, Message: "the request was malformed: " + method}
	}
	return nil
}

// elicitAPI returns the elicitation surface the served frontend should read.
// It prefers an explicitly-injected surface (WithElicitAPI) and otherwise
// falls back to api.Elicit(). The fallback is safe for production where
// rpc.New(core) returns a stable surface; injection is needed for the test
// chassis where rpc.New(nil).Elicit() hands back a fresh stub each call.
func (s *Server) elicitAPI() elicitview.ElicitAPI {
	if s.elicit != nil {
		return s.elicit
	}
	return s.api.Elicit()
}

// dispatch routes a method name to the appropriate rpc.API call.
//
// The wired surface is deliberately a subset of the desktop binding
// surface, chosen so that a browser inside a Kenaz workbench can do the
// thing the harness exists to do — hold a conversation — end to end:
// browse and create sessions, read and append messages, start and stop a
// streaming turn, and answer the permission prompts a turn raises.
//
// Everything outside that set still returns the explicit "not ported"
// error below rather than fake data. When adding to this switch, the bar
// is: a method belongs here only when the whole user-visible flow it
// participates in can actually complete inside a VM. Half a flow is worse
// than an honest refusal, because the user only finds out at the point
// where it breaks.
func (s *Server) dispatch(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "AppInfo":
		return s.api.AppInfo(ctx)

	case "ShellStatus":
		return s.api.ShellStatus(ctx)

	// Serve_ListMethods enumerates the served surface from the RUNNING
	// binary. It takes no params and touches no core API, so it answers even
	// when the harness is otherwise misconfigured.
	//
	// This is the discovery path for anyone debugging a workbench: it settles
	// "does this build have LLM_ListProviders?" against the binary that is
	// actually listening, rather than against a source checkout that may not
	// be what got baked into the image.
	case "Serve_ListMethods":
		return methodList(), nil

	case "Sessions_List":
		return s.api.Sessions().List(ctx)

	// Search_Sessions is read-only full-text search over session
	// messages — the same messages Sessions_List / Sessions_ListMessages
	// already serve — so a workbench user's Cmd+F stops answering
	// "No results" to every query (HARNESSUI-011). Search_Unified is NOT
	// served: it also reaches memory and audit, which this surface does
	// not expose.
	case "Search_Sessions":
		var p struct {
			Query   string                   `json:"query"`
			Filters searchview.SearchFilters `json:"filters"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Search_Sessions: bad params: " + err.Error())
		}
		p.Filters.Corpora = nil
		return s.api.Search().Search(ctx, p.Query, p.Filters)

	case "Sessions_Get":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_Get: bad params: " + err.Error())
		}
		return s.api.Sessions().Get(ctx, p.ID)

	// ── chat: session lifecycle ──────────────────────────────────────
	//
	// These mirror the desktop Sessions_* bindings one-for-one. Without
	// them a served harness could list conversations it could never start
	// or continue — the default app in every Kenaz workbench was unable to
	// hold a conversation at all.

	case "Sessions_Create":
		var p struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_Create: bad params: " + err.Error())
		}
		return s.api.Sessions().Create(ctx, p.Name)

	case "Sessions_ListMessages":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_ListMessages: bad params: " + err.Error())
		}
		return s.api.Sessions().ListMessages(ctx, p.ID)

	case "Sessions_ListMessagesActive":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_ListMessagesActive: bad params: " + err.Error())
		}
		return s.api.Sessions().ListMessagesActive(ctx, p.ID)

	case "Sessions_ListMessagesAll":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_ListMessagesAll: bad params: " + err.Error())
		}
		return s.api.Sessions().ListMessagesAll(ctx, p.ID)

	case "Sessions_AppendMessage":
		var p struct {
			ID      string `json:"id"`
			Role    string `json:"role"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_AppendMessage: bad params: " + err.Error())
		}
		return s.api.Sessions().AppendMessage(ctx, p.ID, p.Role, p.Content)

	// Sessions_SendMessageWithBlocks goes through API.SendMessageBlocks so
	// the fleet emergency-lockdown gate is the SAME code the desktop
	// binding runs — a served client must not be able to dispatch a turn
	// the desktop app would refuse. See core/rpc/chat_gates.go.
	case "Sessions_SendMessageWithBlocks":
		var p struct {
			ID     string                      `json:"id"`
			Blocks []sessionsview.ContentBlock `json:"contentBlocks"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_SendMessageWithBlocks: bad params: " + err.Error())
		}
		return rpc.SendMessageBlocks(ctx, s.api, p.ID, p.Blocks)

	case "Sessions_SaveDraft":
		var p struct {
			ID    string `json:"id"`
			Draft string `json:"draft"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_SaveDraft: bad params: " + err.Error())
		}
		return nil, s.api.Sessions().SaveDraft(ctx, p.ID, p.Draft)

	case "Sessions_LoadDraft":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_LoadDraft: bad params: " + err.Error())
		}
		return s.api.Sessions().LoadDraft(ctx, p.ID)

	// controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-8 WP13
	// (FR-021): mirrors the SaveDraft/LoadDraft pair above.
	case "Sessions_SaveScrollPosition":
		var p struct {
			ID  string `json:"id"`
			Pos int64  `json:"pos"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_SaveScrollPosition: bad params: " + err.Error())
		}
		return nil, s.api.Sessions().SaveScrollPosition(ctx, p.ID, p.Pos)

	case "Sessions_LoadScrollPosition":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_LoadScrollPosition: bad params: " + err.Error())
		}
		return s.api.Sessions().LoadScrollPosition(ctx, p.ID)

	case "Sessions_GetUsage":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_GetUsage: bad params: " + err.Error())
		}
		return s.api.Sessions().GetUsage(ctx, p.ID)

	case "Sessions_Rename":
		var p struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_Rename: bad params: " + err.Error())
		}
		return nil, s.api.Sessions().Rename(ctx, p.ID, p.Name)

	case "Sessions_Delete":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_Delete: bad params: " + err.Error())
		}
		return nil, s.api.Sessions().Delete(ctx, p.ID)

	// SetSystemPrompt + MoveToProject + Projects_List exist here because the
	// new-session dialog needs all three: it optionally files the session
	// under a project and seeds it with a system prompt. Porting Create
	// alone would leave that dialog throwing halfway through.
	case "Sessions_SetSystemPrompt":
		var p struct {
			ID      string `json:"id"`
			Content string `json:"content"`
			Kind    string `json:"kind"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_SetSystemPrompt: bad params: " + err.Error())
		}
		return nil, s.api.Sessions().SetSystemPrompt(ctx, p.ID, p.Content, p.Kind)

	case "Sessions_MoveToProject":
		var p struct {
			ID        string `json:"id"`
			ProjectID string `json:"projectId"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_MoveToProject: bad params: " + err.Error())
		}
		return nil, s.api.Sessions().MoveToProject(ctx, p.ID, p.ProjectID)

	case "Projects_List":
		return s.api.Projects().List(ctx)

	// ── documents + local knowledge sites ────────────────────────────
	//
	// contracts/documents-rpc.md. Every method but Preview/ExportsDir names
	// a session; the view checks it exists and core/docs decides what that
	// session may see. The whole flow — list, open, edit, preview, build a
	// site into /workspace — completes inside a VM; nothing is uploaded.

	case "Documents_List":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := decodeDocumentsParams("Documents_List", params, &p); err != nil {
			return nil, err
		}
		return s.api.Documents().List(ctx, p.SessionID)

	case "Documents_Get":
		var p struct {
			SessionID string `json:"sessionId"`
			ID        string `json:"id"`
		}
		if err := decodeDocumentsParams("Documents_Get", params, &p); err != nil {
			return nil, err
		}
		return s.api.Documents().Get(ctx, p.SessionID, p.ID)

	case "Documents_Create":
		var p struct {
			SessionID string `json:"sessionId"`
			Title     string `json:"title"`
			Body      string `json:"body"`
		}
		if err := decodeDocumentsParams("Documents_Create", params, &p); err != nil {
			return nil, err
		}
		return s.api.Documents().Create(ctx, p.SessionID, p.Title, p.Body)

	case "Documents_Update":
		var p struct {
			SessionID   string `json:"sessionId"`
			ID          string `json:"id"`
			BaseVersion *int   `json:"baseVersion"`
			Body        string `json:"body"`
		}
		if err := decodeDocumentsParams("Documents_Update", params, &p); err != nil {
			return nil, err
		}
		if p.BaseVersion == nil {
			// A missing baseVersion must not decode to 0 and silently pass
			// the conflict check against a version-0 document.
			return nil, &documentsview.Error{Code: documentsview.CodeBadParams, Message: "the request was malformed: baseVersion is required"}
		}
		return s.api.Documents().Update(ctx, p.SessionID, p.ID, *p.BaseVersion, p.Body)

	case "Documents_Preview":
		var p struct {
			Body string `json:"body"`
		}
		if err := decodeDocumentsParams("Documents_Preview", params, &p); err != nil {
			return nil, err
		}
		return s.api.Documents().Preview(ctx, p.Body)

	case "Documents_BuildSite":
		var p struct {
			SessionID   string   `json:"sessionId"`
			Slug        string   `json:"slug"`
			Title       string   `json:"title"`
			DocumentIDs []string `json:"documentIds"`
		}
		if err := decodeDocumentsParams("Documents_BuildSite", params, &p); err != nil {
			return nil, err
		}
		return s.api.Documents().BuildSite(ctx, p.SessionID, p.Slug, p.Title, p.DocumentIDs)

	case "Documents_ExportsDir":
		return s.api.Documents().ExportsDir(ctx)

	// Agents_* ports the existing sub-agent profile registry CRUD
	// (contracts/agents-served-rpc.md). No new wire shape — ProfileWire /
	// ProfileSummaryWire are the same structs the desktop Wails binding
	// already uses.
	case "Agents_ListProfiles":
		return s.api.Agents().ListProfiles(ctx)

	case "Agents_LoadProfile":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Agents_LoadProfile: bad params: " + err.Error())
		}
		return s.api.Agents().LoadProfile(ctx, p.ID)

	case "Agents_SaveProfile":
		var p agentsview.ProfileWire
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Agents_SaveProfile: bad params: " + err.Error())
		}
		return nil, s.api.Agents().SaveProfile(ctx, p)

	case "Agents_DeleteProfile":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Agents_DeleteProfile: bad params: " + err.Error())
		}
		return nil, s.api.Agents().DeleteProfile(ctx, p.ID)

	// Sessions_ResolveAutonomy — a read on session state the served build
	// already owns (folds global → project → session autonomy layers).
	// Ported per served-mode-is-a-real-mode-01PMZ707 WP04. NOTE: this does
	// NOT make SessionHeader.vue's plan-mode badge appear — no producer
	// emits a plan-mode event on desktop either (NG7); porting the read
	// closes the lie in the seed, not the missing badge.
	case "Sessions_ResolveAutonomy":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_ResolveAutonomy: bad params: " + err.Error())
		}
		return s.api.Sessions().ResolveAutonomy(ctx, p.ID)

	// Sessions_SuggestTitle — runs a model call the served build can already
	// make (LLM_StartStream is served), and the whole "suggest a title"
	// flow completes inside the VM. Ported per WP04.
	case "Sessions_SuggestTitle":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Sessions_SuggestTitle: bad params: " + err.Error())
		}
		return s.api.Sessions().SuggestTitle(ctx, p.ID)

	// Config_GetFlags — a side-effect-free read (env-derived flags only, no
	// settings store or database access) whose absence made every flag read
	// silently fall back to a hardcoded default. Ported per WP04, through
	// the SAME rpc.ComputeFeatureFlags() projection the desktop binding
	// uses so this is not a second hand-maintained flag list.
	case "Config_GetFlags":
		return rpc.ComputeFeatureFlags(), nil

	// Fleet telemetry consent + status. Served mode is where everyday work
	// happens (the workbench), and these were desktop-only: a workbench user
	// had no way to move consent off "none", so a workbench could never
	// report. Tier gating and the opt-in push are inside the view.
	case "Fleet_GetTelemetryConsent":
		return s.api.Fleet().GetTelemetryConsent(ctx)
	case "Fleet_SetTelemetryConsent":
		var p struct {
			Level string `json:"level"`
			// NoticeEdition: the Agent Telemetry notice the panel showed
			// ("" or absent = none), contract-harness-sync §17.2.
			NoticeEdition string `json:"noticeEdition"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Fleet_SetTelemetryConsent: bad params: " + err.Error())
		}
		return nil, s.api.Fleet().SetTelemetryConsentWithNotice(ctx, p.Level, p.NoticeEdition)
	// Settings_FleetSession — the single fleet-session snapshot
	// (fleet-session-truth-01DOGF0A FR-1). Without it a served client had no
	// way to read the session at all, and every fleet surface rendered the
	// "signed out" a ServedUnsupportedError collapses to. Read-only and
	// network-free; served mode still has no sign-in affordance (the host
	// broker owns the session), so only the READ is ported.
	case "Settings_FleetSession":
		return s.api.Settings().FleetSession(ctx)

	// Settings_FleetConfigPullStatus / Settings_FleetHealth — read-only,
	// network-free snapshots of the config poller (fleet-policy push-down):
	// which bundle is applied, when, the last error, and whether fleet
	// Cedar rules / an MCP allow-list restriction are in force. Without them
	// the in-VM FleetHealthChip and CedarEditor could not show the applied
	// fleet policy at all. Rule ids only — never rule text or tokens.
	case "Settings_FleetConfigPullStatus":
		return s.api.Settings().FleetConfigPullStatus(ctx)
	case "Settings_FleetHealth":
		return s.api.Settings().FleetHealth(ctx)

	// Settings_ModelSlots: the effective model slots (default sub-agent +
	// advisor / compaction / branch advisor / risk rater) and which layer
	// set each one (derived / host / org / settings). Read-only; the
	// served Settings page renders it (fleet-workbench-next-plan B11).
	case "Settings_ModelSlots":
		return s.api.ModelSlots(ctx)

	case "Fleet_TelemetryStatus":
		st, err := s.api.Settings().FleetTelemetryStatus(ctx)
		if err != nil {
			return nil, err
		}
		out := FleetTelemetryStatusResult{FleetTelemetryStatusView: st}
		if s.fleetEnroll != nil {
			enroll := s.fleetEnroll.Status()
			out.Enroll = &enroll
		}
		return out, nil

	// Auth_State returns the current in-VM auth state.
	// Privacy: no token bytes are included in the response.
	//
	// SD-05 (served-mode-is-a-real-mode-01PMZ707 WP08): the comment here
	// used to say "for the served frontend", implying a UI consumer that
	// does not exist — RAN, zero hits for 'Auth_State' anywhere in
	// harnessClient.ts. Disposition: operator-facing by design, the same
	// class D-708 already carves out for Serve_ListMethods — served mode
	// has no sign-in affordance at all (main.go: "served mode has no
	// sign-in affordance"), so there is no live UI surface this would
	// feed even if wired, and inventing one is new capability work this
	// mission does not scope. An operator debugging a workbench's auth
	// wiring can read this directly (curl / Serve_ListMethods discovery)
	// without a source checkout.
	case "Auth_State":
		state := authbroker.StateAnonymous
		if s.authSession != nil {
			state = s.authSession.State()
		}
		return AuthStateResult{State: state.String()}, nil

	// Elicit_ListPending returns in-flight blocking elicitations (FR-007).
	// The served frontend calls this on WS reconnect to re-render any
	// dialog that was open before the connection was lost.
	case "Elicit_ListPending":
		return s.elicitAPI().ListPending(ctx)

	// Elicit_SubmitAnswer is the return leg — the only thing that ends the
	// pause. kenaz__ask_user_question parks the turn on a channel inside
	// elicitview.OpenDialog; a served frontend that can list the pending
	// ask but cannot answer it leaves the model stalled until the
	// ten-minute deadline fires. Listing without answering is the
	// confirm-each bug in a different costume.
	//
	// answer is the answer VALUE (json.RawMessage), matching the desktop
	// Elicit_SubmitAnswer binding. Nothing here is re-encoded.
	case "Elicit_SubmitAnswer":
		var p struct {
			RequestID string          `json:"requestId"`
			Answer    json.RawMessage `json:"answer"`
			Cancelled bool            `json:"cancelled"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Elicit_SubmitAnswer: bad params: " + err.Error())
		}
		return nil, s.elicitAPI().SubmitAnswer(ctx, p.RequestID, p.Answer, p.Cancelled)

	// ── confirm-each (confirm-each-enforcement-01PMAG05 WP02) ────────
	//
	// A served harness parks tool calls exactly like the desktop one:
	// the confirm_each verdict blocks the dispatch goroutine with NO
	// deadline. Without these five methods the browser could see the
	// "tool:confirm-pending" frame and have no way to answer it, so
	// every confirm_each tool call in a workbench would hang forever —
	// the served equivalent of the bug this mission fixed.
	//
	// Privacy: nothing here moves argument values in either direction.

	case "Confirm_Resolve":
		var p struct {
			SessionID       string `json:"sessionId"`
			CallID          string `json:"callId"`
			Approved        bool   `json:"approved"`
			Reason          string `json:"reason"`
			RememberSession bool   `json:"rememberSession"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Confirm_Resolve: bad params: " + err.Error())
		}
		return nil, s.api.Confirm().Resolve(ctx, p.SessionID, p.CallID, p.Approved, p.Reason, p.RememberSession)

	case "Confirm_ResolveAlways":
		var p struct {
			SessionID string `json:"sessionId"`
			CallID    string `json:"callId"`
			Reason    string `json:"reason"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Confirm_ResolveAlways: bad params: " + err.Error())
		}
		return nil, s.api.Confirm().ResolveAlways(ctx, p.SessionID, p.CallID, p.Reason)

	case "Confirm_ApproveBatch":
		var p struct {
			BatchID         string `json:"batchId"`
			RememberSession bool   `json:"rememberSession"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Confirm_ApproveBatch: bad params: " + err.Error())
		}
		return s.api.Confirm().ApproveBatch(ctx, p.BatchID, p.RememberSession)

	case "Confirm_CancelBatch":
		var p struct {
			BatchID string `json:"batchId"`
			Reason  string `json:"reason"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Confirm_CancelBatch: bad params: " + err.Error())
		}
		return s.api.Confirm().CancelBatch(ctx, p.BatchID, p.Reason)

	case "Confirm_ListPending":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if len(params) > 0 {
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, errors.New("Confirm_ListPending: bad params: " + err.Error())
			}
		}
		return s.api.Confirm().ListPending(ctx, p.SessionID)

	// ── connectors (spec 091 D11) ────────────────────────────────────
	//
	// READ-ONLY. The connector whitelist is host policy: management
	// (install / uninstall / import / key entry) stays host-side, so no
	// write method exists here and none should be added. provisioned:
	// false distinguishes "connectors not provisioned" from an empty list
	// as if the operator had granted nothing on purpose (FR-004's
	// block-all-by-absence is the COMMON legacy case).
	//
	// SD-06 (served-mode-is-a-real-mode-01PMZ707 WP08): "the UI" above
	// was aspirational — RAN, zero hits for 'Connectors_List' or
	// 'Connectors_Status' anywhere in harnessClient.ts. Disposition:
	// operator-facing by design, not a gap to close with a new widget.
	// The only connector UI (ToolsView's connector list) is
	// boundary-panelled in served mode BY DESIGN — connector
	// install/uninstall is desktop-only capability, and showing a
	// read-only health view for a management surface that does not exist
	// here would invite exactly the "half a flow" confusion server.go's
	// dispatch docstring warns against. These two stay served, unwired,
	// for the same operator-debugging reason as Auth_State above: an
	// operator can verify which whitelisted connectors actually booted in
	// a given workbench without a source checkout.
	case "Connectors_List":
		return s.connectorsList(ctx), nil

	case "Connectors_Status":
		return s.connectorsStatus(ctx), nil

	// LLM_ListProviders is READ-ONLY provider state. It exists so a served
	// harness inside a Kenaz workbench can tell its user the truth about
	// provider configuration instead of the old dead end ("Providers is not
	// available in served mode … run the harness as a desktop app" — advice
	// nobody inside a VM can act on).
	//
	// The only providers a served harness has are the ones the host control
	// plane delivered (Source "host", seeded from the EnvGrant environment
	// via rpc.WithHostProviders). The corresponding WRITE methods
	// (LLM_AddProvider / Update / Remove) are deliberately NOT ported: host
	// providers are immutable from inside the VM, so a write surface here
	// would be a lie with a spinner on it.
	//
	// Privacy: Provider carries only an INDIRECT credential reference — the
	// credential env var NAME (e.g. "ANTHROPIC_API_KEY"), never its bytes.
	case "LLM_ListProviders":
		return s.api.LLMConnector().ListProviders(ctx)
	case "LLM_ListCredentialKeys":
		// Same projection as the desktop binding. Served mode has no
		// keychain and receives no Fleet keys (spec R4), so it lists
		// only what its providers reference.
		provs, err := s.api.LLMConnector().ListProviders(ctx)
		if err != nil {
			return nil, err
		}
		return llmview.CredentialKeys(provs), nil

	// ── chat: the turn itself ────────────────────────────────────────
	//
	// Both go through API.StartLLMStream / API.StopLLMStream — the same
	// entry points the desktop Wails bindings call — so the lockdown gate,
	// the provider resolution and the error taxonomy cannot drift between
	// the two transports. The resulting llm:stream-chunk /
	// llm:stream-closed events reach this browser over the Sessions_Stream
	// WebSocket (see wsstream.go).

	case "LLM_StartStream":
		var p struct {
			ProfileID     string `json:"profileId"`
			SessionID     string `json:"sessionId"`
			ModelOverride string `json:"modelOverride"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("LLM_StartStream: bad params: " + err.Error())
		}
		// Server-lifetime context, NOT the request context: the turn keeps
		// streaming long after this POST has been answered.
		return rpc.StartLLMStream(s.backgroundCtx(), s.api, p.ProfileID, p.SessionID, p.ModelOverride)

	case "LLM_StopStream":
		var p struct {
			SubID string `json:"subId"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("LLM_StopStream: bad params: " + err.Error())
		}
		return nil, rpc.StopLLMStream(ctx, s.api, p.SubID)

	// ── interactive gates ────────────────────────────────────────────
	//
	// The permission modal is not a nicety for an agentic harness: the
	// first tool call a turn makes raises a `<family>:permission-pending`
	// event and then BLOCKS on the user's answer. Forwarding the event
	// without porting Resolve would put a dialog on screen whose buttons
	// do nothing, so the pair ships together.

	case "Permissions_Resolve":
		var p struct {
			RequestID string `json:"requestId"`
			Decision  string `json:"decision"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Permissions_Resolve: bad params: " + err.Error())
		}
		return nil, s.api.Permissions().Resolve(ctx, p.RequestID, permissionsview.Decision(p.Decision))

	// Permissions_Extend is the modal's "I need more time" (WCAG 2.2 SC
	// 2.2.1). Served beside Resolve for the same reason: a countdown the
	// workbench user cannot extend is a timer they can only lose to.
	case "Permissions_Extend":
		var p struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("Permissions_Extend: bad params: " + err.Error())
		}
		return s.api.Permissions().Extend(ctx, p.RequestID)

	// Permissions_ListPending mirrors Elicit_ListPending / Confirm_ListPending
	// above: a served frontend that reconnects (or a workbench browser tab
	// that reloads) needs to rebuild its permission-modal queue from the
	// server's parked set, not just wait for the next live
	// `<family>:permission-pending` push. Flattened through the SAME
	// rpc.FlattenPendingRequest the live topic and the desktop
	// Permissions_ListPending binding both use (FR-005: one projection
	// function, so this payload is byte-identical to the live one).
	case "Permissions_ListPending":
		pending, err := s.api.Permissions().ListPending(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]rpc.FlatPermissionRequest, 0, len(pending))
		for _, p := range pending {
			out = append(out, rpc.FlattenPendingRequest(p))
		}
		return out, nil

	default:
		// FR-005: no fake success — the caller gets a clear error, never
		// silent fake data.
		//
		// unknownMethodError draws the distinction this branch's comment used
		// to claim but never made: a misspelled name gets the correct
		// spelling, a stream method gets pointed at /ws, and only a name that
		// is genuinely absent from the surface is described as possibly
		// unported. See methods.go for why that distinction is load-bearing.
		return nil, unknownMethodError(method)
	}
}

// ─── /ws ──────────────────────────────────────────────────────────────────

// wsFrame is the shape of messages sent over the WebSocket.
type wsFrame struct {
	Event string `json:"event"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

// wsRequest is the shape of messages received over the WebSocket.
type wsRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// handleWS handles a WebSocket connection for streaming subscriptions.
// Protocol:
//
//	client → {"method": "Sessions_Stream", "params": {"id": "sess-abc"}}
//	server → {"event": "sessions:snapshot", "data": [...]}  (initial)
//	server → {"event": "sessions:update", "data": {...}}    (on change)
//	server → {"event": "closed"}                            (on close)
//
// params.id is REQUIRED (served-mode-is-a-real-mode-01PMZ707 WP01,
// AC-703): it is the session this connection subscribes to, and it
// scopes every session-bearing frame streamSessions forwards. An
// absent or empty id is a hard refusal, not a fall-back to an
// unscoped, all-sessions stream — the fall-back was the cross-session
// authorization leak this WP closes (a served client could otherwise
// receive, and resolve, every other session's parked confirmations,
// blocking elicitations and permission prompts). No frontend change is
// needed: frontend/src/lib/harnessClient.ts already sends
// params:{id}, and frontend/src/lib/useSession.ts opens exactly one
// stream per active session.
func (s *Server) handleWS(ws *websocket.Conn) {
	defer ws.Close() //nolint:errcheck

	// Read first message to understand what stream the client wants.
	var req wsRequest
	if err := websocket.JSON.Receive(ws, &req); err != nil {
		_ = websocket.JSON.Send(ws, wsFrame{Error: "bad request: " + err.Error()})
		return
	}

	ctx, cancel := context.WithCancel(ws.Request().Context())
	defer cancel()

	switch req.Method {
	case "Sessions_Stream":
		var p struct {
			ID string `json:"id"`
		}
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				_ = websocket.JSON.Send(ws, wsFrame{Error: "Sessions_Stream: bad params: " + err.Error()})
				return
			}
		}
		if p.ID == "" {
			_ = websocket.JSON.Send(ws, wsFrame{Error: "Sessions_Stream: params.id is required"})
			return
		}
		s.streamSessions(ctx, ws, p.ID)
	default:
		_ = websocket.JSON.Send(ws, wsFrame{Error: "unknown stream method: " + req.Method})
	}
}

// ─── helpers ──────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	_ = enc.Encode(v)
}
