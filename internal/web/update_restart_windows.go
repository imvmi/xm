//go:build windows

package web

import (
	"errors"
	"os"
	"os/exec"
)

// RestartUpdated starts the installed binary with the same arguments. Windows
// cannot replace a process image, so the caller exits after this returns.
func RestartUpdated() error {
	restartMu.Lock()
	p := restartPath
	restartMu.Unlock()
	if p == "" {
		return errors.New("没有待重启的程序")
	}
	cmd := exec.Command(p, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Start()
}
