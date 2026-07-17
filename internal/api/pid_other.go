//go:build !windows

package api

import (
	"os"
	"syscall"
)

// pidAlive reports whether a process with the given pid currently exists, via
// the standard kill(pid, 0) liveness probe: no error, or EPERM (exists but
// owned by another user), means alive.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || err == syscall.EPERM
}
