package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/rpc"
)

// procnetTable renders one /proc/net/tcp line for a socket local -> remote
// owned by uid, in the kernel's format for this machine's byte order.
func procnetLine(local, remote *net.TCPAddr, uid uint32) string {
	enc := func(a *net.TCPAddr) string {
		ip := a.IP.To4()
		if ip == nil {
			ip = a.IP.To16()
		}
		var sb strings.Builder
		for i := 0; i < len(ip); i += 4 {
			// The kernel prints the native-order word as a number.
			var w uint32
			if isLittleEndian() {
				w = uint32(ip[i]) | uint32(ip[i+1])<<8 | uint32(ip[i+2])<<16 | uint32(ip[i+3])<<24
			} else {
				w = uint32(ip[i])<<24 | uint32(ip[i+1])<<16 | uint32(ip[i+2])<<8 | uint32(ip[i+3])
			}
			fmt.Fprintf(&sb, "%08X", w)
		}
		return fmt.Sprintf("%s:%04X", sb.String(), a.Port)
	}
	return fmt.Sprintf("   0: %s %s 01 00000000:00000000 00:00000000 00000000 %5d        0 12345 1 0000000000000000 20 4 30 10 -1",
		enc(local), enc(remote), uid)
}

func isLittleEndian() bool {
	switch runtime.GOARCH {
	case "ppc64", "s390x", "mips", "mips64":
		return false
	}
	return true
}

func TestFindSocketUID_MatchesPeerSocketOnly(t *testing.T) {
	gate := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 41000}
	harness := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 7880}
	table := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		procnetLine(harness, gate, 990) + "\n" + // our accepted socket: must NOT match
		procnetLine(gate, harness, 977) + "\n"
	uid, err := findSocketUID(strings.NewReader(table), gate, harness)
	if err != nil || uid != 977 {
		t.Fatalf("findSocketUID = %d, %v; want 977", uid, err)
	}
	other := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 41001}
	if _, err := findSocketUID(strings.NewReader(table), other, harness); !errors.Is(err, errPeerNotFound) {
		t.Fatalf("unknown peer: err = %v, want errPeerNotFound", err)
	}
}

func TestFindSocketUID_IPv6(t *testing.T) {
	peer := &net.TCPAddr{IP: net.ParseIP("::1"), Port: 50000}
	ours := &net.TCPAddr{IP: net.ParseIP("::1"), Port: 7880}
	table := "header\n" + procnetLine(peer, ours, 42) + "\n"
	uid, err := findSocketUID(strings.NewReader(table), peer, ours)
	if err != nil || uid != 42 {
		t.Fatalf("findSocketUID v6 = %d, %v; want 42", uid, err)
	}
}

// On Linux the real /proc/net lookup must find this test's own client
// socket and report this process's uid: proves the byte order and the
// local/remote orientation against the kernel, not against our own encoder.
func TestPlatformPeerUID_RealLoopbackSocket(t *testing.T) {
	if platformPeerUID == nil {
		t.Skip("no /proc/net on " + runtime.GOOS)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		accepted <- c
	}()
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	srvConn := <-accepted
	defer srvConn.Close()

	remote := srvConn.RemoteAddr().(*net.TCPAddr)
	local := srvConn.LocalAddr().(*net.TCPAddr)
	uid, err := platformPeerUID(remote, local)
	if err != nil {
		t.Fatalf("platformPeerUID: %v", err)
	}
	if uid != uint32(os.Getuid()) {
		t.Fatalf("platformPeerUID = %d, want %d", uid, os.Getuid())
	}
}

func reqFrom(remote, local string) *http.Request {
	r, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:7880/", nil)
	r.RemoteAddr = remote
	la, _ := net.ResolveTCPAddr("tcp", local)
	return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(la)))
}

func TestBootstrapPolicy(t *testing.T) {
	const gateUID, harnessUID = 977, 990
	vmAddr := &net.IPNet{IP: net.ParseIP("192.168.64.5"), Mask: net.CIDRMask(24, 32)}
	mk := func(peerUID uint32, enforcing, trustLoopback bool) *bootstrapPolicy {
		return &bootstrapPolicy{
			trustLoopback: trustLoopback,
			localAddrs:    func() ([]net.Addr, error) { return []net.Addr{vmAddr}, nil },
			peerUID:       func(_, _ *net.TCPAddr) (uint32, error) { return peerUID, nil },
			gateUID:       func() (uint32, bool) { return gateUID, true },
			gateEnforcing: func() bool { return enforcing },
		}
	}
	cases := []struct {
		name   string
		p      *bootstrapPolicy
		remote string
		want   bool
	}{
		{"gate, enforcing", mk(gateUID, true, false), "127.0.0.1:41000", true},
		{"gate, open mode (Kenaz < 1.49)", mk(gateUID, false, false), "127.0.0.1:41000", false},
		{"agent tool as kenaz-harness", mk(harnessUID, true, false), "127.0.0.1:41000", false},
		{"agent dialling the VM's own address", mk(harnessUID, true, false), "192.168.64.5:41000", false},
		{"off-box peer (Mac forwarder, image without gate)", mk(harnessUID, false, false), "192.168.64.1:51000", true},
		{"dev trust-loopback", mk(harnessUID, false, true), "127.0.0.1:41000", true},
	}
	for _, c := range cases {
		got, reason := c.p.trust(reqFrom(c.remote, "127.0.0.1:7880"))
		if got != c.want {
			t.Errorf("%s: trust = %v (%s), want %v", c.name, got, reason, c.want)
		}
	}

	noProc := mk(gateUID, true, false)
	noProc.peerUID = nil
	if ok, _ := noProc.trust(reqFrom("127.0.0.1:41000", "127.0.0.1:7880")); ok {
		t.Error("local peer with no uid lookup must not be trusted")
	}
	noUser := mk(gateUID, true, false)
	noUser.gateUID = func() (uint32, bool) { return 0, false }
	if ok, _ := noUser.trust(reqFrom("127.0.0.1:41000", "127.0.0.1:7880")); ok {
		t.Error("local peer with no kenaz-app-gate user must not be trusted")
	}
}

func TestGateStatusEnforcing(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) string {
		p := filepath.Join(dir, "status")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if !gateStatusEnforcing(write("mode=enforce\nports=27880\n")) {
		t.Error("mode=enforce not recognised")
	}
	if gateStatusEnforcing(write("mode=open-no-token\nports=27880\n")) {
		t.Error("open mode treated as enforcing")
	}
	if gateStatusEnforcing(filepath.Join(dir, "absent")) {
		t.Error("absent status file treated as enforcing")
	}
}

func TestNew_EmptyTokenMintsAndAuthNeverOff(t *testing.T) {
	t.Setenv(EnvToken, "")
	s := New(rpc.New(nil), "127.0.0.1:0", "", nil, nil)
	if s.token == "" || !s.minted {
		t.Fatalf("token = %q minted = %v; want a minted token", s.token, s.minted)
	}
	r, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1/rpc", nil)
	if s.checkAuth(r) {
		t.Fatal("checkAuth passed a request with no credential")
	}
	s.token = ""
	if s.checkAuth(r) {
		t.Fatal("checkAuth with an empty token must fail closed")
	}
}
