//go:build darwin

package fs

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// onDiskCase returns p spelled the way the volume stores it: the deepest
// existing ancestor of p (p itself when it exists) as fcntl F_GETPATH
// reports it, plus the components that do not exist yet, unchanged. On a
// case-insensitive volume /users/me/secret comes back as /Users/me/Secret.
// p should already be resolved (resolveFor). The result has the benign
// macOS aliases folded back (unaliasDarwin), as the gate's resolved pass
// compares them. When nothing can be looked up, p is returned unchanged.
//
// A lookup is only taken when it names the same path up to case: F_GETPATH
// on a hard-linked file may report another of its names, and that other
// path was never requested, so the walk moves to the parent instead.
func onDiskCase(p string) string {
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		return p
	}
	cur := p
	var tail []string
	for {
		if got, ok := getPath(cur); ok && strings.EqualFold(unaliasDarwin(got), unaliasDarwin(cur)) {
			return unaliasDarwin(filepath.Join(append([]string{got}, tail...)...))
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

// getPath is fcntl(F_GETPATH) on p, opened without following a leaf link,
// without read permission (O_EVTONLY) and without blocking on a FIFO. Only
// directories and regular files are opened: opening a device can have side
// effects.
func getPath(p string) (string, bool) {
	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		return "", false
	}
	if t := st.Mode & unix.S_IFMT; t != unix.S_IFDIR && t != unix.S_IFREG {
		return "", false
	}
	fd, err := unix.Open(p, unix.O_EVTONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", false
	}
	defer unix.Close(fd)
	buf := make([]byte, unix.PathMax)
	if _, _, errno := unix.Syscall(unix.SYS_FCNTL, uintptr(fd), unix.F_GETPATH, uintptr(unsafe.Pointer(&buf[0]))); errno != 0 {
		return "", false
	}
	got := unix.ByteSliceToString(buf)
	if got == "" || !filepath.IsAbs(got) {
		return "", false
	}
	return filepath.Clean(got), true
}
