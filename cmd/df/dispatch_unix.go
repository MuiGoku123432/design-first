//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Shell wrappers commonly wait on a child CLI. Keep both in the job's process group.
func configureAdapterCancellation(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
