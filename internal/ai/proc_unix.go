//go:build !windows

package ai

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts the CLI in its own process group and kills the whole
// group on cancellation, so helpers it spawned do not outlive the job.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
