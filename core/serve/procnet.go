package serve

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os/user"
	"strconv"
	"strings"
	"sync"
)

// errPeerNotFound means no socket in the table matched the connection.
var errPeerNotFound = errors.New("serve: peer socket not found")

// lookupUID returns a cached resolver for name's uid. A failed lookup is
// retried on the next call (the user may be created after the harness
// starts); a successful one is kept.
func lookupUID(name string) func() (uint32, bool) {
	var (
		mu    sync.Mutex
		found bool
		uid   uint32
	)
	return func() (uint32, bool) {
		mu.Lock()
		defer mu.Unlock()
		if found {
			return uid, true
		}
		u, err := user.Lookup(name)
		if err != nil {
			return 0, false
		}
		n, err := strconv.ParseUint(u.Uid, 10, 32)
		if err != nil {
			return 0, false
		}
		uid, found = uint32(n), true
		return uid, true
	}
}

// findSocketUID scans a /proc/net/tcp or /proc/net/tcp6 table for the socket
// whose local end is peer and whose remote end is ours, and returns its
// owner uid. Both ends of a loopback connection appear in the table; the
// peer's own socket is the one with local == peer.
//
// Line format (fields split on blanks):
//
//	sl local_address rem_address st tx:rx tr:when retrnsmt uid timeout inode ...
//
// Addresses are hex IP:port. The IP is printed as 32-bit words in host byte
// order (one word for IPv4, four for IPv6); the port is a plain hex number.
func findSocketUID(table io.Reader, peer, ours *net.TCPAddr) (uint32, error) {
	sc := bufio.NewScanner(table)
	first := true
	for sc.Scan() {
		if first { // header line
			first = false
			continue
		}
		f := strings.Fields(sc.Text())
		if len(f) < 8 {
			continue
		}
		lip, lport, err := parseProcNetAddr(f[1])
		if err != nil || lport != peer.Port || !lip.Equal(peer.IP) {
			continue
		}
		rip, rport, err := parseProcNetAddr(f[2])
		if err != nil || rport != ours.Port || !rip.Equal(ours.IP) {
			continue
		}
		uid, err := strconv.ParseUint(f[7], 10, 32)
		if err != nil {
			return 0, err
		}
		return uint32(uid), nil
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	return 0, errPeerNotFound
}

// parseProcNetAddr decodes "0100007F:1F68" (IPv4) or the 32-hex-digit IPv6
// form.
func parseProcNetAddr(s string) (net.IP, int, error) {
	h, p, ok := strings.Cut(s, ":")
	if !ok {
		return nil, 0, errors.New("serve: bad /proc/net address")
	}
	port, err := strconv.ParseUint(p, 16, 16)
	if err != nil {
		return nil, 0, err
	}
	if len(h) != 8 && len(h) != 32 {
		return nil, 0, errors.New("serve: bad /proc/net address length")
	}
	raw, err := hex.DecodeString(h)
	if err != nil {
		return nil, 0, err
	}
	ip := make(net.IP, len(raw))
	for i := 0; i < len(raw); i += 4 {
		// The kernel printed the in-memory word as a number; writing that
		// number back in native order restores the network-order bytes.
		w := binary.BigEndian.Uint32(raw[i : i+4])
		binary.NativeEndian.PutUint32(ip[i:i+4], w)
	}
	return ip, int(port), nil
}
