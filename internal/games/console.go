package games

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"
)

// heldStdin tárolja a "soha nem lezáruló" stdin-pipe-ok író végét, hogy a
// szemétgyűjtő ne zárja be őket (különben a játék EOF-ot kapna).
var heldStdin []*os.File

// RunConsole a PathForge.exe -run-game módja: egy játékot indít saját,
// látható konzolablakban. A kimenet egyszerre látszik a terminálban és
// bekerül a logfájlba, amit a webes felület élőben megjelenít.
func RunConsole(exe, dir, logPath, title, route string, noStdin bool, args []string) int {
	if title != "" {
		setConsoleTitle(title)
	}
	logPath = strings.TrimSpace(logPath)
	var sink io.Writer = os.Stdout
	var lf *os.File
	if logPath != "" {
		_ = os.MkdirAll(dirOf(logPath), 0o755)
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err == nil {
			lf = f
			sink = io.MultiWriter(os.Stdout, f)
		}
	}
	defer func() {
		if lf != nil {
			_ = lf.Close()
		}
	}()

	fmt.Fprintf(sink, "=== PathForge játékterminál ===\r\n")
	fmt.Fprintf(sink, "Játék:   %s\r\n", exe)
	fmt.Fprintf(sink, "Mappa:   %s\r\n", dir)
	if route != "" {
		fmt.Fprintf(sink, "Útvonal: %s\r\n", route)
	}
	if len(args) > 0 {
		fmt.Fprintf(sink, "Kapcsolók: %s\r\n", strings.Join(args, " "))
	}
	fmt.Fprintf(sink, "Log:     %s\r\n", logPath)
	fmt.Fprintf(sink, "Indítás: %s\r\n\r\n", time.Now().Format("2006-01-02 15:04:05"))

	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	cmd.Stdout = sink
	cmd.Stderr = sink
	if noStdin {
		// A játék nem vár konzol-bemenetet (pl. SuperTuxKart szerver mód).
		// Ha EOF-ot kapna, végtelen "Unknown command:" ciklusba kerülne, ezért
		// egy soha nem lezáruló pipe-ot adunk neki: a beolvasás örökre blokkol.
		if r, w, err := os.Pipe(); err == nil {
			cmd.Stdin = r
			heldStdin = append(heldStdin, w)
			defer func() { _ = r.Close() }()
		}
	} else {
		cmd.Stdin = os.Stdin
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(sink, "\r\nHIBA: a játék nem indítható: %v\r\n", err)
		fmt.Fprintf(sink, "Az ablak 20 másodperc múlva bezárul.\r\n")
		time.Sleep(20 * time.Second)
		return 1
	}

	// A PathForge leállításakor (Ctrl+C / ablak bezárása) a gyermeket is leállítjuk.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	go func() {
		<-stop
		_ = cmd.Process.Kill()
	}()

	err := cmd.Wait()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	fmt.Fprintf(sink, "\r\n=== A játék kilépett (kód: %d) %s ===\r\n", code, time.Now().Format("15:04:05"))
	fmt.Fprintf(sink, "Az ablak 10 másodperc múlva bezárul.\r\n")
	time.Sleep(10 * time.Second)
	return code
}

func dirOf(p string) string {
	i := strings.LastIndexAny(p, "\\/")
	if i < 0 {
		return "."
	}
	if i == 0 {
		return p[:1]
	}
	return p[:i]
}
