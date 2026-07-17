//go:build windows

package api

import "golang.org/x/sys/windows"

// stillActive is the Windows exit-code sentinel meaning the process has not
// yet terminated (STILL_ACTIVE, defined as STATUS_PENDING). Not exported by
// this version of golang.org/x/sys/windows, so named locally.
const stillActive = 259

// pidAlive reports whether a process with the given pid currently exists on
// Windows. os.FindProcess never fails on Windows (it does not check
// liveness), so it cannot be used for this; OpenProcess + GetExitCodeProcess
// is the correct check.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false // e.g. ERROR_INVALID_PARAMETER -> no such process
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}
