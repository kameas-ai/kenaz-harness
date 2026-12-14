package fsbuiltins

import (
	"bytes"
	"errors"
	"hash/maphash"
	"io"
	"os"
	"sync"
)

var errEditConflict = errors.New("file changed during edit. Call read_file again and retry against the current contents")

// The version comes from edit_file's own open handle, not an earlier
// (possibly paginated) read_file. Reuse the bytes already held by the edit.
type editVersion struct {
	info os.FileInfo
	data []byte
}

// Commit locks cover validation through rename for both edit_file and
// write_file. A fixed set bounds memory even across many distinct paths.
// External writers can still race the last check and rename.
var (
	commitSeed  = maphash.MakeSeed()
	commitLocks [128]sync.Mutex
)

func commitLock(path string) *sync.Mutex {
	return &commitLocks[maphash.String(commitSeed, path)%uint64(len(commitLocks))]
}

func (v *editVersion) matches(dir *os.File, base string) bool {
	f, err := openInDir(dir, base, os.O_RDONLY, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(v.info, info) || info.Mode() != v.info.Mode() || info.Size() != int64(len(v.data)) {
		return false
	}

	// Size and timestamps alone miss in-place edits. Compare in bounded
	// chunks and check for an append since Stat.
	buf := make([]byte, 32*1024)
	for remaining := v.data; len(remaining) > 0; {
		n := min(len(buf), len(remaining))
		if _, err := io.ReadFull(f, buf[:n]); err != nil || !bytes.Equal(buf[:n], remaining[:n]) {
			return false
		}
		remaining = remaining[n:]
	}
	_, err = f.Read(buf[:1])
	return err == io.EOF
}
