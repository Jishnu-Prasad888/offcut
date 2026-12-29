//go:build !windows

package app

import (
	"os/exec"
	"syscall"
)

// ownGroup lets Stop end the agent and everything it started.
func ownGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }
}
