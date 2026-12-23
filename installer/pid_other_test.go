//go:build !windows

package installer

import "syscall"

func pidRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }
