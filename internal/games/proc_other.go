//go:build !windows

package games

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
