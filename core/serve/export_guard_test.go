package serve

import "net/http"

// WithBootstrapTrustForTest replaces the peer-based bootstrap policy, so the
// external tests can stand in for the Kenaz forwarder behind the app gate.
func WithBootstrapTrustForTest(f func(*http.Request) bool) ServerOption {
	return func(s *Server) {
		s.bootstrapTrust = func(r *http.Request) (bool, string) {
			if f(r) {
				return true, "test"
			}
			return false, "test"
		}
	}
}
