package settings

// FleetHealth.ConfigDenyReason: why no fleet config bundle is in force. The
// footer chip used to read "fleet: default-deny" alike for an unreachable
// fleet server (the dev realm with dev Fleet powered off, 2026-12-05), a
// rejected bundle, no session and a poller that never started.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/fleet"
)

func TestConfigDenyReason_Mapping(t *testing.T) {
	cases := []struct {
		name     string
		st       fleet.ConfigPollStatus
		signedIn bool
		want     string
	}{
		{"fleet source has no reason", fleet.ConfigPollStatus{Source: "fleet", Polled: true}, true, ""},
		{"cache source has no reason", fleet.ConfigPollStatus{Source: "cache"}, true, ""},
		{"no round yet", fleet.ConfigPollStatus{Source: "default-deny"}, true, DenyReasonChecking},
		{"fetch failing", fleet.ConfigPollStatus{Source: "default-deny", Polled: true, LastError: "x", LastErrorKind: fleet.ErrorKindFetch}, true, DenyReasonFetchFailed},
		{"bundle rejected", fleet.ConfigPollStatus{Source: "default-deny", Polled: true, LastError: "x", LastErrorKind: fleet.ErrorKindRejected}, true, DenyReasonBundleRejected},
		{"cached bundle rejected before first poll", fleet.ConfigPollStatus{Source: "default-deny", LastError: "x", LastErrorKind: fleet.ErrorKindRejected}, true, DenyReasonBundleRejected},
		{"signed out wins over a stale fetch error", fleet.ConfigPollStatus{Source: "default-deny", Polled: true, LastError: "old", LastErrorKind: fleet.ErrorKindFetch, AwaitingSignIn: true}, false, DenyReasonSignedOut},
		{"polled cleanly, nothing applied", fleet.ConfigPollStatus{Source: "default-deny", Polled: true}, true, DenyReasonNoneApplied},
		// Review of #531: the poller is not woken by a sign-out, and a
		// fetch backoff can run 60 minutes, so its record goes stale.
		{"signed out after a fetch failure (poller not re-polled)", fleet.ConfigPollStatus{Source: "default-deny", Polled: true, LastError: "fetch config: refused", LastErrorKind: fleet.ErrorKindFetch}, false, DenyReasonSignedOut},
		{"signed out before the first round", fleet.ConfigPollStatus{Source: "default-deny"}, false, DenyReasonSignedOut},
		// A session arrived (desktop sign-in, or the served host broker
		// delivering its token after boot) after the last poll found none:
		// the woken poll is running, so not "signed-out".
		{"signed in after the poller parked", fleet.ConfigPollStatus{Source: "default-deny", Polled: true, AwaitingSignIn: true}, true, DenyReasonChecking},
	}
	for _, tc := range cases {
		if got := configDenyReason(tc.st, tc.signedIn); got != tc.want {
			t.Errorf("%s: configDenyReason = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFleetHealth_DenyReason_PollerNotRunning(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	defer fleet.SetSigningKeyForTesting(pub)()
	// Signed in, but no config poller in this process.
	if err := fleet.SaveTokens(fleet.TokenSet{AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatalf("SaveTokens: %v", err)
	}
	defer func() { _ = fleet.ClearTokens() }()

	api := &API{fleet: &fleetState{client: fleet.NewClientForTesting("http://127.0.0.1:1")}}
	h, err := api.FleetHealth(context.Background())
	if err != nil {
		t.Fatalf("FleetHealth: %v", err)
	}
	if h.ConfigSource != "default-deny-degraded" || h.ConfigDenyReason != DenyReasonPollerNotRunning {
		t.Errorf("no poller: source=%q reason=%q, want default-deny-degraded / %q", h.ConfigSource, h.ConfigDenyReason, DenyReasonPollerNotRunning)
	}
}

// FleetSignOut stops the config poller (StopFleetBackground), so a
// signed-out device has no poller: the reason is "signed-out", not
// "poller-not-running".
func TestFleetHealth_DenyReason_NoPollerSignedOut(t *testing.T) {
	if fleet.Disabled() {
		t.Skip("HARNESS_FLEET_DISABLED: there is no session to be signed out of")
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	defer fleet.SetSigningKeyForTesting(pub)()
	_ = fleet.ClearTokens()

	api := &API{fleet: &fleetState{client: fleet.NewClientForTesting("http://127.0.0.1:1")}}
	h, err := api.FleetHealth(context.Background())
	if err != nil {
		t.Fatalf("FleetHealth: %v", err)
	}
	if h.SignedIn || h.ConfigDenyReason != DenyReasonSignedOut {
		t.Errorf("signed out, no poller: signedIn=%v reason=%q, want false / %q", h.SignedIn, h.ConfigDenyReason, DenyReasonSignedOut)
	}
}

// A real ConfigPoller against a fleet server that answers every config GET
// with an error status: FleetHealth says the fetch failed, and still reports
// default-deny with nothing applied.
func TestFleetHealth_DenyReason_FetchFailed(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	defer fleet.SetSigningKeyForTesting(pub)()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	if err := fleet.SaveTokens(fleet.TokenSet{AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatalf("SaveTokens: %v", err)
	}
	defer func() { _ = fleet.ClearTokens() }()
	fleet.SeedFleetConfigForTesting(srv.URL, fleet.FleetConfig{Issuer: srv.URL, ClientID: "test", APIBaseURL: srv.URL, FetchedAt: time.Now().UTC()})

	client := fleet.NewClientForTesting(srv.URL)
	state := &fleetState{client: client}
	poller := fleet.NewConfigPoller(client, t.TempDir(), &compositeConfigApplier{state: state})
	state.configPoller = poller
	api := &API{fleet: state}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	poller.Start(ctx)
	defer poller.Stop()

	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) && poller.Status().LastErrorKind == "" {
		time.Sleep(10 * time.Millisecond)
	}

	h, err := api.FleetHealth(context.Background())
	if err != nil {
		t.Fatalf("FleetHealth: %v", err)
	}
	if h.ConfigSource != "default-deny" {
		t.Errorf("ConfigSource = %q, want default-deny", h.ConfigSource)
	}
	if h.ConfigDenyReason != DenyReasonFetchFailed {
		t.Errorf("ConfigDenyReason = %q, want %q", h.ConfigDenyReason, DenyReasonFetchFailed)
	}
	if h.ConfigLastError == "" || h.LastAppliedID != 0 {
		t.Errorf("want an error and nothing applied, got err=%q id=%d", h.ConfigLastError, h.LastAppliedID)
	}
}
