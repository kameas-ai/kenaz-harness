//go:build !unix

package bash

import "os/exec"

// Keep CommandContext's default cancellation on platforms without Unix process groups.
func configureForeground(_ *exec.Cmd) {}
