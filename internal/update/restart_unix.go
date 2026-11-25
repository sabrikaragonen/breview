//go:build !windows

package update

import "syscall"

// Restart replaces the current process with exe (same pid, same listening
// port once the caller has closed its listener).
func Restart(exe string, args, env []string) error {
	return syscall.Exec(exe, args, env)
}
