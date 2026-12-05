//go:build linux

package serve

import (
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// platformPeerUID finds the owner uid of the client socket of a loopback
// TCP connection through /proc/net/tcp and /proc/net/tcp6 (the same source
// `ss -tep` reads). The kernel fills that column; a client cannot forge it.
var platformPeerUID peerUIDFunc = func(remote, local *net.TCPAddr) (uint32, error) {
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(table)
		if err != nil {
			continue
		}
		uid, err := findSocketUID(f, remote, local)
		_ = f.Close()
		if err == nil {
			return uid, nil
		}
	}
	return 0, errPeerNotFound
}

// hardenProcess makes the served harness non-dumpable. Its tool
// subprocesses run as the same uid, and for a dumpable process that uid can
// read /proc/<pid>/environ and /proc/<pid>/mem, where the bearer token
// lives. A non-dumpable process's /proc entries belong to root and need
// CAP_SYS_PTRACE, which the harness's unit does not grant to its children
// (NoNewPrivileges). Children get dumpable reset on execve, so tools are
// unaffected.
func hardenProcess() error {
	return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}
