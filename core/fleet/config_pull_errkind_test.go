package fleet

// ConfigPollStatus.LastErrorKind / AwaitingSignIn / Polled: the poller says
// WHY no bundle is in force, so Settings FleetHealth (and the footer chip)
// can tell "fleet unreachable" from "bundle rejected" from "not signed in"
// from "first check still running" without parsing error text.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConfigPollStatus_ErrorKind_FetchRejectedCleared(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	setTestSigningKey(t, pub)

	fake := &fakeFleetConfigServer{response: []byte("{}"), status: http.StatusServiceUnavailable}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	p := newPollerForTest(t, srv, &fakeApplier{}, t.TempDir())
	ctx := context.Background()

	st := p.Status()
	if st.Polled || st.LastErrorKind != "" || st.Source != "default-deny" {
		t.Fatalf("before any round: %+v, want Polled=false, no error kind, default-deny", st)
	}

	// 404: the server answered but sent no bundle.
	fake.mu.Lock()
	fake.status = http.StatusNotFound
	fake.mu.Unlock()
	_ = p.round(ctx)
	st = p.Status()
	if !st.Polled {
		t.Error("Polled = false after a round")
	}
	if st.LastErrorKind != ErrorKindFetch || st.LastError == "" {
		t.Errorf("after 404: kind=%q err=%q, want kind %q and an error", st.LastErrorKind, st.LastError, ErrorKindFetch)
	}
	if st.Source != "default-deny" {
		t.Errorf("Source = %q, want default-deny (nothing applied)", st.Source)
	}

	// A 200 whose body is not a bundle: rejected, nothing applied.
	fake.mu.Lock()
	fake.status = 0
	fake.response = []byte("not json")
	fake.mu.Unlock()
	_ = p.round(ctx)
	st = p.Status()
	if st.LastErrorKind != ErrorKindRejected {
		t.Errorf("after unparseable body: kind=%q, want %q", st.LastErrorKind, ErrorKindRejected)
	}
	if st.Source != "default-deny" {
		t.Errorf("Source = %q, want default-deny after a rejection", st.Source)
	}

	// A badly signed bundle: rejected.
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	fake.setResponse(bundleToJSON(t, buildAndSignBundle(t, otherPriv, 1)))
	_ = p.round(ctx)
	if k := p.Status().LastErrorKind; k != ErrorKindRejected {
		t.Errorf("after bad signature: kind=%q, want %q", k, ErrorKindRejected)
	}

	// A verified bundle clears the error and its kind.
	fake.setResponse(bundleToJSON(t, buildAndSignBundle(t, priv, 1)))
	_ = p.round(ctx)
	st = p.Status()
	if st.LastError != "" || st.LastErrorKind != "" || st.Source != "fleet" {
		t.Errorf("after a verified apply: %+v, want no error, no kind, source fleet", st)
	}
}

// The dev-realm case (2026-12-05): the fleet API host refuses connections.
func TestConfigPollStatus_ErrorKind_Unreachable(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	setTestSigningKey(t, pub)

	srv := httptest.NewServer(http.NotFoundHandler())
	p := newPollerForTest(t, srv, &fakeApplier{}, t.TempDir())
	srv.Close() // nothing listens any more: every attempt is a transport error

	_ = p.round(context.Background())
	st := p.Status()
	if st.LastErrorKind != ErrorKindFetch || st.LastError == "" {
		t.Errorf("unreachable server: kind=%q err=%q, want kind %q and an error", st.LastErrorKind, st.LastError, ErrorKindFetch)
	}
	if st.AwaitingSignIn {
		t.Error("AwaitingSignIn = true, but a session exists")
	}
}

func TestConfigPollStatus_AwaitingSignIn(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	setTestSigningKey(t, pub)

	fake := &fakeFleetConfigServer{status: http.StatusNotFound, response: []byte("{}")}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	p := newPollerForTest(t, srv, &fakeApplier{}, t.TempDir())
	ctx := context.Background()

	_ = p.round(ctx) // fetch fails: kind fetch
	if err := ClearTokens(); err != nil {
		t.Fatalf("ClearTokens: %v", err)
	}
	_ = p.round(ctx) // no session
	st := p.Status()
	if !st.AwaitingSignIn {
		t.Errorf("AwaitingSignIn = false after a poll with no session: %+v", st)
	}
	if !st.Polled {
		t.Error("Polled = false")
	}
}
