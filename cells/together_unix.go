//go:build !windows

package cells

import (
	"os/exec"
	"syscall"
	"time"
)

// together makes a suite that is stopped take with it what it started.
func together(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		all := -cmd.Process.Pid
		// As Ctrl-C does: a runner has servers in groups of their own, and only it can stop them.
		_ = syscall.Kill(all, syscall.SIGINT)
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if syscall.Kill(all, 0) != nil {
				return nil
			}
		}
		return syscall.Kill(all, syscall.SIGKILL)
	}
}
