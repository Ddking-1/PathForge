//go:build windows

package elevate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// FixFirewall best-effort módon engedélyezi a PathForge bejövő forgalmát a
// Windows tűzfalon. Először némán próbálja (ha már emelt), különben UAC-val
// kér engedélyt. Ha a felhasználó elutasítja, nem hiba: a program tovább fut.
func FixFirewall(exePath string) error {
	args := []string{
		"advfirewall", "firewall", "add", "rule",
		"name=PathForge",
		"dir=in", "action=allow",
		"program=" + exePath,
		"enable=yes", "profile=private",
	}
	// 1) Némán, ha van már emelt jog.
	cmd := exec.Command("netsh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err == nil {
		return nil
	}
	// 2) Emelt szinten, felhasználói jóváhagyással.
	netsh := filepath.Join(os.Getenv("SystemRoot"), "System32", "netsh.exe")
	if _, statErr := os.Stat(netsh); statErr != nil {
		netsh = "netsh.exe"
	}
	if err := Run(netsh, args); err != nil {
		return fmt.Errorf("tűzfal szabály nem készült el: %w", err)
	}
	return nil
}
