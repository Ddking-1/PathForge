package games

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

type Process struct {
	Cmd     *exec.Cmd
	Exe     string
	Args    []string
	Dir     string
	SaveDir string
	LogPath string
	logFile *os.File
}

// Start elindítja az előkészített játékot rejtett konzolablakkal.
func Start(p *Prepared) (*Process, error) {
	logPath := filepath.Join(p.SaveDir, "PathForge_game.log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		lf = nil
	}
	cmd := exec.Command(p.Exe, p.Args...)
	cmd.Dir = p.Dir
	cmd.Env = p.Env
	if lf != nil {
		cmd.Stdout = lf
		cmd.Stderr = lf
	}
	if p.Hidden {
		hideWindow(cmd)
	}
	if err := cmd.Start(); err != nil {
		if lf != nil {
			lf.Close()
		}
		return nil, err
	}
	return &Process{Cmd: cmd, Exe: p.Exe, Args: p.Args, Dir: p.Dir, SaveDir: p.SaveDir, LogPath: logPath, logFile: lf}, nil
}

func (p *Process) Wait() error {
	err := p.Cmd.Wait()
	if p.logFile != nil {
		p.logFile.Close()
		p.logFile = nil
	}
	return err
}

func (p *Process) PID() int {
	if p.Cmd == nil || p.Cmd.Process == nil {
		return 0
	}
	return p.Cmd.Process.Pid
}

// ManualHint a letöltés kézi folytatásához.
func ManualHint(p Profile) string {
	return fmt.Sprintf("Nyisd meg: %s és töltsd le a hordozható Windows .zip-et a games\\%s mappába.", p.Download, p.Folder)
}
