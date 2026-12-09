//go:build windows

package app

import (
	"os/exec"
	"syscall"
)

// hideWindow elrejti a segédfolyamat konzolablakát.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
