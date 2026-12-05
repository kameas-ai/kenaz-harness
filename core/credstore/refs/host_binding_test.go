package refs_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/credstore/refs"
	"github.com/kameas-ai/kenaz-harness/core/event/secretref"
	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
)

// HARNESSBE-003: a secret resolves into a request only for a host it is
// bound to. Before the fix Resolve ignored DestinationHost entirely, so
// every case below that expects ErrHostNotBound resolved the plaintext.

func TestHostBinding_Resolve(t *testing.T) {
	lookup := &fakeLookup{
		data: map[string][]byte{
			"user:gh":      []byte("ghp-secret"),
			"user:wild":    []byte("wild-secret"),
			"user:unbound": []byte("legacy-secret"),
		},
		hosts: map[string][]string{
			"user:gh":   {"api.github.com"},
			"user:wild": {"*.example.com"},
		},
	}
	cases := []struct {
		locator, dest string
		wantErr       bool
	}{
		{"user:gh", "api.github.com", false},
		{"user:gh", "API.GitHub.com.", false},
		{"user:gh", "attacker.example", true},
		{"user:gh", "api.github.com.attacker.example", true},
		{"user:wild", "a.example.com", false},
		{"user:wild", "example.com", true}, // the wildcard does not cover the apex
		{"user:wild", "badexample.com", true},
		{"user:unbound", "api.github.com", true}, // legacy secret, destination known: refused, host named
		{"user:unbound", "", false},              // legacy secret into a destination-less tool: unchanged
		{"user:gh", "", true},                    // bound secret, no destination to check: refused
	}
	for _, c := range cases {
		em := &fakeEmitter{}
		r := makeResolver(lookup, nil, nil, em)
		got, _, err := r.Resolve(context.Background(), refs.Reference{Locator: c.locator},
			cedar.ResolveContext{ToolName: "kenaz__web_fetch", DestinationHost: c.dest})
		refs.ZeroBuffer(got)
		if c.wantErr {
			if !errors.Is(err, refs.ErrHostNotBound) {
				t.Errorf("%s -> %q: err = %v, want ErrHostNotBound", c.locator, c.dest, err)
				continue
			}
			if c.dest != "" && !strings.Contains(err.Error(), c.dest) {
				t.Errorf("%s -> %q: error does not name the host: %v", c.locator, c.dest, err)
			}
			if evts := em.snapshot(); len(evts) != 1 || evts[0].Outcome != secretref.OutcomeDenied {
				t.Errorf("%s -> %q: want one denied audit event, got %+v", c.locator, c.dest, evts)
			}
		} else if err != nil {
			t.Errorf("%s -> %q: unexpected error %v", c.locator, c.dest, err)
		}
	}
}

// plainLookup is a SecretLookup with no host-binding support.
type plainLookup struct{ fakeLookup }

func (p *plainLookup) Use(ctx context.Context, l string, op func([]byte) error) error {
	return p.fakeLookup.Use(ctx, l, op)
}

func TestHostBinding_LookupWithoutBindingsFailsClosed(t *testing.T) {
	lookup := &plainLookup{fakeLookup{data: map[string][]byte{"user:x": []byte("v")}}}
	r := refs.NewResolver(refs.ResolverOptions{Lookup: struct{ refs.SecretLookup }{lookup}})
	_, _, err := r.Resolve(context.Background(), refs.Reference{Locator: "user:x"},
		cedar.ResolveContext{DestinationHost: "api.example.com"})
	if !errors.Is(err, refs.ErrHostNotBound) {
		t.Fatalf("err = %v, want ErrHostNotBound", err)
	}
}
