//go:build !windows

package discovery

import "os/exec"

func hide(cmd *exec.Cmd) {}
