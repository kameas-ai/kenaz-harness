//go:build unix

package bash

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// A foreground shell can be waiting for a pipeline. Killing just the shell
// leaves its children running with the workspace and output pipes open.
func configureForeground(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// Setpgid with Pgid zero makes the child's PID its process group ID.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	// Once the leader has exited, os/exec stops watching the context.
	// Bound pipe drainage even when a surviving process inherited a writer.
	cmd.WaitDelay = time.Second
}
