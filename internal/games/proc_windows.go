//go:build windows

package games

import (
	"os/exec"
	"syscall"
)

// hideWindow elrejti a segédfolyamat konzolablakát.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// consoleWindow saját, látható konzolablakot ad a folyamatnak
// (CREATE_NEW_CONSOLE), így játékonként külön terminál jelenik meg.
func consoleWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    false,
		CreationFlags: 0x00000010, // CREATE_NEW_CONSOLE
	}
}
