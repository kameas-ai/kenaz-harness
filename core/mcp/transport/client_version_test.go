package transport

import "testing"

// HARNESSBE-009: clientInfo.version carried a fixed "0.0.0". It now
// reports the build version set at boot.
func TestClientVersion(t *testing.T) {
	t.Cleanup(func() { SetClientVersion("dev") })
	for _, tc := range []struct{ in, want string }{
		{"v0.108.5", "0.108.5"},
		{"0.108.5", "0.108.5"},
		{"  ", "dev"},
		{"dev", "dev"},
		{"vNext", "vNext"},
	} {
		SetClientVersion(tc.in)
		if got := ClientVersion(); got != tc.want {
			t.Errorf("SetClientVersion(%q): ClientVersion() = %q, want %q", tc.in, got, tc.want)
		}
	}
}
