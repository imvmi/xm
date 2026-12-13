//go:build !windows

package web

import (
	"errors"
	"os"
	"syscall"
)

// RestartUpdated replaces the current process image with the installed binary.
// The PID stays the same, so process supervisors (supervisord, systemd) see
// the service keep running instead of exiting. Call it only after every lock
// and database handle has been released.
func RestartUpdated() error {
	restartMu.Lock()
	p := restartPath
	restartMu.Unlock()
	if p == "" {
		return errors.New("没有待重启的程序")
	}
	return syscall.Exec(p, os.Args, os.Environ())
}
