//go:build unix

package bash

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRunPipelineTimeout(t *testing.T) {
	t.Parallel()
	res, err := Run(context.Background(), RunOpts{
		Argv:    []string{"/bin/sh", "-c", "printf started; sleep 4 | cat; echo finished"},
		Cwd:     t.TempDir(),
		Timeout: 500 * time.Millisecond,
	})
	if !errors.Is(err, context.DeadlineExceeded) || res.ExitCode == 0 || string(res.Stdout) != "started" || res.Duration > 2*time.Second {
		t.Fatalf("deadline did not stop pipeline promptly with partial output: %+v, %v", res, err)
	}
}

func TestRunCancelStopsChild(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Leave a second command running in the same directory during cancellation.
	sibling := make(chan error, 1)
	go func() {
		res, err := Run(context.Background(), RunOpts{
			Argv:    []string{"/bin/sh", "-c", "touch sibling; while [ ! -f released ]; do sleep 0.05; done"},
			Cwd:     dir,
			Timeout: 6 * time.Second,
		})
		if err == nil && res.ExitCode != 0 {
			err = errors.New("sibling did not exit cleanly")
		}
		sibling <- err
	}()
	done := make(chan error, 1)
	go func() {
		_, err := Run(ctx, RunOpts{
			CommandLine: "(touch ready; sleep 1; touch unexpected) >/dev/null 2>&1 & wait",
			Cwd:         dir,
		})
		done <- err
	}()
	deadline := time.Now().Add(4 * time.Second)
	for _, file := range []string{"sibling", "ready"} {
		for {
			if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not start", file)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("cancel returned %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "released"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := <-sibling; err != nil {
		t.Errorf("concurrent run: %v", err)
	}
	// A surviving child would still write even though it has no capture pipes.
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "unexpected")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("cancelled child wrote after Run returned: %v", err)
	}
}

func TestRunInheritedPipesAfterShellExit(t *testing.T) {
	t.Parallel()
	res, err := Run(context.Background(), RunOpts{
		Argv:    []string{"/bin/sh", "-c", "printf early; sleep 4 & exit 0"},
		Cwd:     t.TempDir(),
		Timeout: 2 * time.Second,
	})
	if !errors.Is(err, exec.ErrWaitDelay) || res.ExitCode == 0 || string(res.Stdout) != "early" || res.Duration > 2500*time.Millisecond {
		t.Fatalf("unbounded or silent pipe drain: %+v, %v", res, err)
	}
}

func TestRunDeadlineDuringPipeDrain(t *testing.T) {
	t.Parallel()
	res, err := Run(context.Background(), RunOpts{
		Argv:    []string{"/bin/sh", "-c", "printf early; sleep 0.6 & exit 0"},
		Cwd:     t.TempDir(),
		Timeout: 250 * time.Millisecond,
	})
	if !errors.Is(err, context.DeadlineExceeded) || res.ExitCode == 0 || string(res.Stdout) != "early" {
		t.Fatalf("deadline during drain: %+v, %v", res, err)
	}
}
