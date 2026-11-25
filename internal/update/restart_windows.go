//go:build windows

package update

import "errors"

// Restart is not supported on Windows: the user restarts breview.
func Restart(string, []string, []string) error {
	return errors.New("restarting in place is not supported on Windows")
}
