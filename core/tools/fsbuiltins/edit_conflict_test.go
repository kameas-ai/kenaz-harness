package fsbuiltins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/toolloop"
)

func TestConcurrentEditsPreserveWinner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source")
	if err := os.WriteFile(path, []byte("one two"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := Options{ReadSet: NewReadSet()}
	read, edit := NewReadFileTool(opts), NewEditFileTool(opts)
	words := []string{"one", "two"}
	run := func(word string) string {
		ctx := toolloop.WithSessionID(context.Background(), word)
		raw, _ := json.Marshal(readFileArgs{Path: path})
		if data, err := read.Call(ctx, raw); err != nil || strings.Contains(string(data), "is_error") {
			t.Errorf("read: %s %v", data, err)
		}
		raw, _ = json.Marshal(editFileArgs{Path: path, OldStr: word, NewStr: strings.ToUpper(word)})
		data, err := edit.Call(ctx, raw)
		var reply struct {
			Error string `json:"error"`
		}
		if err != nil || json.Unmarshal(data, &reply) != nil {
			t.Errorf("edit: %s %v", data, err)
		}
		return reply.Error
	}
	staged := make(chan struct{}, 2)
	release := make(chan struct{})
	beforeRename = func() { staged <- struct{}{}; <-release }
	t.Cleanup(func() { beforeRename = nil })
	var replies [2]string
	var calls sync.WaitGroup
	for i, word := range words {
		calls.Go(func() { replies[i] = run(word) })
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for range 2 {
		select {
		case <-staged:
		case <-timer.C:
			close(release)
			calls.Wait()
			t.Fatalf("edits did not both reach rename: %q", replies)
		}
	}
	close(release)
	calls.Wait()
	beforeRename = nil
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	loser := 0
	switch string(data) {
	case "ONE two":
		loser = 1
	case "one TWO":
	default:
		t.Fatalf("unexpected winner %q", data)
	}
	if replies[1-loser] != "" || !strings.Contains(replies[loser], "read_file") {
		t.Fatalf("file %q, replies %q; expected one conflict", data, replies)
	}
	if msg := run(words[loser]); msg != "" {
		t.Fatal(msg)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "ONE TWO" {
		t.Fatalf("retry: %q %v", data, err)
	}
}

func TestEditVersionChangedWhileStaging(t *testing.T) {
	for _, change := range []string{"in-place", "replace", "remove", "chmod", "link", "missing parent"} {
		t.Run(change, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "sub")
			path := filepath.Join(dir, "source")
			original := []byte(strings.Repeat("a", 65536) + "1")
			if err := atomicWrite(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			version := &editVersion{info: info, data: original}
			if change == "missing parent" {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
			}
			beforeRename = func() {
				switch change {
				case "in-place":
					updated := append([]byte(nil), original...)
					updated[len(updated)-1] = '2'
					if err := os.WriteFile(path, updated, 0o600); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				case "replace":
					if err := os.Rename(path, filepath.Join(root, "old")); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, original, 0o600); err != nil {
						t.Fatal(err)
					}
				case "remove":
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				case "chmod":
					if err := os.Chmod(path, 0o400); err != nil {
						t.Fatal(err)
					}
				case "link":
					target := filepath.Join(root, "target")
					if err := os.Rename(path, target); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(target, path); err != nil {
						t.Skipf("symlink unavailable: %v", err)
					}
				}
			}
			t.Cleanup(func() { beforeRename = nil })
			if err := atomicWriteVersion(path, []byte("stale"), info.Mode(), version); !errors.Is(err, errEditConflict) {
				t.Fatalf("expected conflict, got %v", err)
			}
			if change == "missing parent" {
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("parent recreated: %v", err)
				}
				return
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if entry.Name() != "source" {
					t.Fatalf("staging file left behind: %s", entry.Name())
				}
			}
			if change == "remove" {
				if len(entries) != 0 {
					t.Fatal("deleted target recreated")
				}
				return
			}
			if change == "link" {
				if _, err := os.Readlink(path); err != nil {
					t.Fatal(err)
				}
			}
			got, err := os.ReadFile(path)
			if err != nil || len(got) != len(original) || change == "in-place" && got[len(got)-1] != '2' {
				t.Fatalf("unexpected final file: %d bytes, %v", len(got), err)
			}
		})
	}
}
