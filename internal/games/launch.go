package games

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// Start elindítja az előkészített játékot.
//
// A játékot mindig egy saját, látható konzolablakon keresztül indítjuk
// (PathForge.exe -run-game ...): így játékonként külön, olvasható terminál
// ablaka lesz a szervernek és a kliensnek is, miközben a kimenet ugyanabba a
// logfájlba is bekerül, amit a webes felület élőben meg tud jeleníteni.
func Start(p *Prepared) (*Process, error) {
	logPath := p.LogPath
	if logPath == "" {
		name := "PathForge_game.log"
		if p.Hidden {
			name = "PathForge_server.log"
		}
		logPath = filepath.Join(p.SaveDir, name)
	}
	title := p.Title
	if title == "" {
		title = "PathForge - " + p.Profile.Name
	}
	if p.Hidden {
		title += " (szerver)"
	}

	var cmd *exec.Cmd
	if self, err := os.Executable(); err == nil && !strings.Contains(strings.ToLower(self), "go-build") {
		args := []string{
			"-run-game",
			"-log", logPath,
			"-dir", p.Dir,
			"-title", title,
			"-exe", p.Exe,
			"-route", p.Route,
		}
		if p.NoStdin {
			args = append(args, "-no-stdin")
		}
		args = append(args, "--")
		args = append(args, p.Args...)
		cmd = exec.Command(self, args...)
	} else {
		cmd = exec.Command(p.Exe, p.Args...)
	}
	cmd.Dir = p.Dir
	cmd.Env = p.Env
	if p.Hidden {
		// A dedikált szerver is kap saját, látható terminált: a felhasználó
		// lássa, mit csinál. A "Hidden" csak azt jelöli, hogy nem játékos kliens.
		consoleWindow(cmd)
	} else {
		consoleWindow(cmd)
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Process{
		Cmd: cmd, Exe: p.Exe, Args: p.Args, Dir: p.Dir,
		SaveDir: p.SaveDir, LogPath: logPath,
	}, nil
}

func (p *Process) Wait() error {
	if p == nil || p.Cmd == nil {
		return fmt.Errorf("nincs folyamat")
	}
	return p.Cmd.Wait()
}

func (p *Process) PID() int {
	if p == nil || p.Cmd == nil || p.Cmd.Process == nil {
		return 0
	}
	return p.Cmd.Process.Pid
}

// ManualHint a letöltés kézi folytatásához.
func ManualHint(p Profile) string {
	return fmt.Sprintf("Nyisd meg: %s és töltsd le a hordozható Windows .zip-et a games\\%s mappába.", p.Download, p.Folder)
}
