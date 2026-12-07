package authbroker_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
	"github.com/kameas-ai/kenaz-harness/core/serve/authbroker"
)

// R2 (2026-12-05 sweep): the served entry points take the broker config out
// of the environment once and then scrub it, so agent tools cannot inherit
// it. Sign-in must keep working on the in-memory copy: renewal and
// connector-token calls carry the broker token although the environment
// no longer holds it.

func TestTakeConfigFromEnv_ReadsOnceAndRemoves(t *testing.T) {
	t.Setenv(authbroker.EnvBrokerAddr, "192.0.2.1:9501")
	t.Setenv(authbroker.EnvBrokerToken, "broker-secret")
	t.Setenv(authbroker.EnvSignedIn, "true")
	t.Setenv(authbroker.EnvSeedAccessToken, "seed")

	cfg := authbroker.TakeConfigFromEnv()
	want := authbroker.Config{BrokerAddr: "192.0.2.1:9501", BrokerToken: "broker-secret", SignedIn: true, SeedAccessToken: "seed"}
	if cfg != want {
		t.Fatalf("cfg = %+v, want %+v", cfg, want)
	}
	for _, k := range []string{authbroker.EnvBrokerAddr, authbroker.EnvBrokerToken, authbroker.EnvSignedIn, authbroker.EnvSeedAccessToken} {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("%s still in the environment after TakeConfigFromEnv", k)
		}
	}
}

// recordingBroker answers /auth/token and /connector/<id>/token and records
// the Authorization header of every call.
type recordingBroker struct {
	mu    sync.Mutex
	auths []string
}

func (b *recordingBroker) handle(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	b.auths = append(b.auths, r.Header.Get("Authorization"))
	b.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": "fresh-" + strings.TrimPrefix(r.URL.Path, "/"),
		"token_type":   "Bearer",
		"expires_in":   3600,
	})
}

func (b *recordingBroker) snapshot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.auths...)
}

func TestTakeConfigFromEnv_AuthWorksAfterScrub(t *testing.T) {
	rb := &recordingBroker{}
	srv := httptest.NewServer(http.HandlerFunc(rb.handle))
	t.Cleanup(srv.Close)

	t.Setenv(authbroker.EnvBrokerAddr, strings.TrimPrefix(srv.URL, "http://"))
	t.Setenv(authbroker.EnvBrokerToken, "broker-secret")
	t.Setenv(authbroker.EnvSignedIn, "true")
	t.Setenv(authbroker.EnvSeedAccessToken, "seed")

	// The order both served entry points use.
	cfg := authbroker.TakeConfigFromEnv()
	childenv.ScrubProcess()
	if os.Getenv(authbroker.EnvBrokerToken) != "" {
		t.Fatal("broker token still readable from the environment")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tf := &timerFactory{}
	s := authbroker.NewSession(ctx, cfg, nil,
		authbroker.WithHTTPClient(srv.Client()),
		authbroker.WithTimerFactory(tf.new))
	if s.State() != authbroker.StateSignedIn || s.AccessToken() != "seed" {
		t.Fatalf("after scrub: state=%v token=%q, want signed_in with the seed", s.State(), s.AccessToken())
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && tf.count() == 0; {
		time.Sleep(5 * time.Millisecond)
	}
	s.NotifyOn401() // force a renewal through the broker
	for deadline := time.Now().Add(2 * time.Second); s.AccessToken() != "fresh-auth/token"; {
		if time.Now().After(deadline) {
			t.Fatalf("renewal did not complete; token=%q", s.AccessToken())
		}
		time.Sleep(5 * time.Millisecond)
	}

	conn := authbroker.NewConnectorTokens(cfg, nil, authbroker.WithConnectorHTTPClient(srv.Client()))
	tok, err := conn.ConnectorToken(context.Background(), "datadog")
	if err != nil || tok != "fresh-connector/datadog/token" {
		t.Fatalf("connector token = %q, %v", tok, err)
	}

	auths := rb.snapshot()
	if len(auths) < 2 {
		t.Fatalf("broker calls = %d, want renewal + connector", len(auths))
	}
	for _, a := range auths {
		if a != "Bearer broker-secret" {
			t.Errorf("broker call carried Authorization %q, want the in-memory broker token", a)
		}
	}
}
