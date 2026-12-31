package childenv_test

import (
	"os"
	"slices"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/childenv"
	"github.com/kameas-ai/kenaz-harness/core/serve"
	"github.com/kameas-ai/kenaz-harness/core/serve/authbroker"
)

// The denylist names the keys their owners read. A rename on either side
// without the other would silently let the renamed secret through.
func TestDenied_MatchesOwners(t *testing.T) {
	want := []string{
		serve.EnvToken,
		"SIGIL_INGEST_TOKEN",
		"HARNESS_VM_TOKEN",
		authbroker.EnvBrokerToken,
		authbroker.EnvSeedAccessToken,
	}
	got := childenv.Denied()
	for _, k := range want {
		if !slices.Contains(got, k) {
			t.Errorf("Denied() is missing %s", k)
		}
	}
}

func TestFilter_RemovesDeniedKeepsRest(t *testing.T) {
	in := []string{
		"PATH=/usr/bin",
		"KENAZ_AUTH_BROKER_TOKEN=b",
		"KENAZ_AUTH_ACCESS_TOKEN=a",
		"KENAZ_AUTH_BROKER_TOKENX=keep", // near-miss: exact key match only
		"HARNESS_SERVE_TOKEN=s",
		"SIGIL_INGEST_TOKEN=i",
		"HARNESS_VM_TOKEN=v",
		"KENAZ_AUTH_BROKER_ADDR=1.2.3.4:9501",
		"EMPTY=",
		"=C:=C:\\",
	}
	got := childenv.Filter(in)
	want := []string{"PATH=/usr/bin", "KENAZ_AUTH_BROKER_TOKENX=keep", "KENAZ_AUTH_BROKER_ADDR=1.2.3.4:9501", "EMPTY=", "=C:=C:\\"}
	if !slices.Equal(got, want) {
		t.Fatalf("Filter = %q, want %q", got, want)
	}
	if len(in) != 10 || in[1] != "KENAZ_AUTH_BROKER_TOKEN=b" {
		t.Fatal("Filter modified its input")
	}
}

func TestFilter_NilInheritsFilteredProcessEnv(t *testing.T) {
	t.Setenv("KENAZ_AUTH_BROKER_TOKEN", "secret")
	t.Setenv("CHILDENV_PROBE", "yes")
	got := childenv.Filter(nil)
	if got == nil {
		t.Fatal("Filter(nil) returned nil, which os/exec reads as inherit-everything")
	}
	if !slices.Contains(got, "CHILDENV_PROBE=yes") {
		t.Error("Filter(nil) dropped an ordinary key")
	}
	for _, kv := range got {
		if kv == "KENAZ_AUTH_BROKER_TOKEN=secret" {
			t.Error("Filter(nil) kept the broker token")
		}
	}
}

func TestFilter_EmptyStaysEmpty(t *testing.T) {
	got := childenv.Filter([]string{})
	if got == nil || len(got) != 0 {
		t.Fatalf("Filter([]) = %#v, want empty non-nil", got)
	}
}

func TestScrubProcess_UnsetsEveryDeniedKey(t *testing.T) {
	for _, k := range childenv.Denied() {
		t.Setenv(k, "x")
	}
	childenv.ScrubProcess()
	for _, k := range childenv.Denied() {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("%s still set after ScrubProcess", k)
		}
	}
}
