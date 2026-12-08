//go:build windows

package core

import (
	"os/exec"
	"syscall"
)

// CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP. Not DETACHED_PROCESS: a program with no console makes every console
// program it runs (git) open a window of its own; with a hidden console they inherit it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000 | 0x00000200, HideWindow: true}
}

// hideWindow keeps a console program started from a hook (which may run without a console) from opening a window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000, HideWindow: true}
}
