//go:build !windows

package media

import "syscall"

func lowPriority(pid int) { _ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 15) }
