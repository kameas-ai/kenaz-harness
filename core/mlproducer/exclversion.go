package mlproducer

// exclversion.go — the harness's file-backed mlcore.ExclusionsVersionStore:
// the org exclusions version the consent gate last purged the unsent
// outbox for (mlcore/gate.go, "Purge on an exclusions change"). It lives
// next to the local activity store so the rule survives a restart: rows
// recorded under v1 before a shutdown are purged, never shipped, when the
// first /me/ml read after the restart serves v2.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ExclusionsVersionFileName is the marker's file name.
const ExclusionsVersionFileName = "exclusions_applied.json"

// FileExclusionsVersion persists the applied exclusions version as
// {"version": N} at path, written atomically (tmp + rename, 0600; the
// directory is created 0700 when missing). A missing, unreadable or
// malformed file loads as "never saved" (ok=false): the gate then records
// the version it reads without purging, as on a first run.
type FileExclusionsVersion struct {
	path string
	mu   sync.Mutex
}

var _ ExclusionsVersionStore = (*FileExclusionsVersion)(nil)

// NewFileExclusionsVersion returns the store at path. An empty path is a
// store that never loads and whose saves fail (the gate keeps the version
// in memory).
func NewFileExclusionsVersion(path string) *FileExclusionsVersion {
	return &FileExclusionsVersion{path: path}
}

type exclusionsVersionFile struct {
	Version *int `json:"version"`
}

// Load implements mlcore.ExclusionsVersionStore.
func (f *FileExclusionsVersion) Load() (int, bool) {
	if f == nil || f.path == "" {
		return 0, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	data, err := os.ReadFile(f.path)
	if err != nil {
		return 0, false
	}
	var env exclusionsVersionFile
	if err := json.Unmarshal(data, &env); err != nil || env.Version == nil {
		return 0, false
	}
	return *env.Version, true
}

// Save implements mlcore.ExclusionsVersionStore.
func (f *FileExclusionsVersion) Save(v int) error {
	if f == nil || f.path == "" {
		return errors.New("mlproducer: exclusions version: no path")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return fmt.Errorf("mlproducer: exclusions version mkdir: %w", err)
	}
	data, err := json.Marshal(exclusionsVersionFile{Version: &v})
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("mlproducer: exclusions version write: %w", err)
	}
	if err := os.Rename(tmp, f.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("mlproducer: exclusions version rename: %w", err)
	}
	return nil
}
