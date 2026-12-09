//go:build windows

package app

import (
	"os/exec"
	"strings"
	"syscall"
)

// osVersion a Windows verziószámát olvassa ki a rendszerhéjból.
func osVersion() string {
	cmd := exec.Command("cmd", "/c", "ver")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return "Windows"
	}
	text := strings.TrimSpace(string(out))
	if i := strings.Index(text, "["); i >= 0 {
		text = strings.TrimSuffix(text[i+1:], "]")
	}
	if text == "" {
		text = "Windows"
	}
	return text
}
