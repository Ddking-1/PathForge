// Command pathforge a PathForge hordozható LAN mesh alkalmazás belépési pontja.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"runtime/debug"

	"pathforge/internal/app"
	"pathforge/internal/config"
	"pathforge/internal/elevate"
	"pathforge/internal/firewall"
	"pathforge/internal/games"
	"pathforge/internal/web"
)

func main() {
	var (
		name      = flag.String("name", "", "felhasználónév (jelszó nélkül)")
		webPort   = flag.Int("web-port", 0, "webes felület portja (alapértelmezés: 8787)")
		tcpPort   = flag.Int("tcp-port", 0, "peer TCP port (0 = automatikus)")
		dataDir   = flag.String("data", "", "adatmappa felülírása (teszthez)")
		noBrowser = flag.Bool("no-browser", false, "ne nyissa meg a böngészőt")
		exitAfter = flag.Int("exit-after", 0, "automatikus leállás másodpercek múlva (teszthez)")
		version   = flag.Bool("version", false, "verzió kiírása")
		fixFW     = flag.Bool("fix-firewall", false, "tűzfal szabály hozzáadása (egyszeri, UAC-t kérhet)")
		listen    = flag.String("listen", "auto", "hálózati fogadás: auto|on|off")
		// -run-game: belső mód, amivel a PathForge egy játékot saját, látható
		// terminálablakban indít (játékonként külön konzol + élő log).
		runGame  = flag.Bool("run-game", false, "belső: játék indítása saját konzolban")
		gLog     = flag.String("log", "", "belső: logfájl")
		gDir     = flag.String("dir", "", "belső: munkakönyvtár")
		gTitle   = flag.String("title", "", "belső: ablakcím")
		gExe     = flag.String("exe", "", "belső: futtatandó játék")
		gRoute   = flag.String("route", "", "belső: hálózati útvonal")
		gNoStdin = flag.Bool("no-stdin", false, "belső: ne csatoljon stdin-t")
	)
	flag.Parse()

	if *runGame {
		if *gExe == "" {
			fmt.Fprintln(os.Stderr, "PathForge: hiányzó -exe")
			os.Exit(2)
		}
		os.Exit(games.RunConsole(*gExe, *gDir, *gLog, *gTitle, *gRoute, *gNoStdin, flag.Args()))
	}

	if *version {
		fmt.Printf("PathForge %s (%s/%s)\n", config.Version, runtime.GOOS, runtime.GOARCH)
		return
	}

	if *fixFW {
		exe, err := os.Executable()
		if err != nil {
			fatal(err)
		}
		if err := elevate.FixFirewall(exe); err != nil {
			fmt.Println("Tűzfal:", err)
			os.Exit(1)
		}
		fmt.Println("Tűzfal szabály hozzáadva.")
		return
	}

	exeDir := executableDir()
	a, err := app.New(app.Options{
		ExeDir: exeDir, DataDir: *dataDir, Name: *name,
		WebPort: *webPort, TCPPort: *tcpPort,
	})
	if err != nil {
		fatal(err)
	}

	// Összeomlás-napló: a Go runtime pánik/fatális hiba kimenetét ide írja,
	// így a néma leállásoknak is marad nyoma a következő indítás után.
	if f, err := os.OpenFile(filepath.Join(a.Paths.DataDir, "pathforge-crash.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	}
	a.LogNote("PathForge elindult (pid=%d, verzió=%s)", os.Getpid(), config.Version)

	if err := app.InitGameAssets(a.Paths.GamesDir); err != nil {
		a.Publish("toast", "games", "A games mappa előkészítése részben sikertelen: "+err.Error())
	}

	// A program soha nem kér rendszergazdai jogot. Ha a Windows tűzfal nem
	// engedte a bejövő forgalmat, tűzfal-barát (UDP + lyukasztás) módban indul:
	// nem nyit TCP portot, így a rendszer sem kér engedélyt, a kapcsolat mégis
	// létrejön a kimenő UDP csomagokkal.
	self, _ := os.Executable()
	fw := firewall.Inspect(self)
	mode := strings.ToLower(strings.TrimSpace(*listen))
	switch mode {
	case "off":
		a.SetMode(app.NetOff, "A hálózati mód ki van kapcsolva (-listen=off).", string(fw))
	case "on":
		a.SetMode(app.NetFull, "", string(fw))
	default:
		switch fw {
		case firewall.Allowed, firewall.Disabled:
			a.SetMode(app.NetFull, "", string(fw))
		case firewall.Blocked:
			a.SetMode(app.NetUDP, "A Windows tűzfal tiltja a bejövő TCP forgalmat, ezért tűzfal-barát módban fut: UDP lyukasztással kapcsolódik, admin nélkül.", string(fw))
		default:
			a.SetMode(app.NetUDP, "A Windows tűzfal még nem engedélyezte a bejövő forgalmat, ezért tűzfal-barát módban fut: UDP lyukasztással kapcsolódik, admin nélkül.", string(fw))
		}
	}

	if err := a.StartNetwork(); err != nil {
		fatal(fmt.Errorf("hálózat indítása: %w", err))
	}

	srv, err := web.New(a, a.Cfg.WebPort)
	if err != nil {
		fatal(fmt.Errorf("webes felület: %w", err))
	}
	srv.Start()
	url := fmt.Sprintf("http://127.0.0.1:%d/", srv.Port())
	fmt.Println(url)
	a.Publish("state", "ready", url)

	if !*noBrowser {
		openBrowser(url)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	var timeout <-chan time.Time
	if *exitAfter > 0 {
		timeout = time.After(time.Duration(*exitAfter) * time.Second)
	}
	select {
	case <-stop:
	case <-timeout:
	}

	a.LogNote("PathForge leáll (pid=%d)", os.Getpid())
	srv.Close()
	a.Close()
}

func executableDir() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if !strings.Contains(strings.ToLower(exe), "go-build") {
			return dir
		}
	}
	wd, err := os.Getwd()
	if err == nil {
		return wd
	}
	return "."
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	} else {
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func fatal(err error) {
	dir := executableDir()
	logPath := filepath.Join(dir, "pathforge-startup-error.log")
	_ = os.WriteFile(logPath, []byte(time.Now().Format(time.RFC3339)+" "+err.Error()+"\n"), 0o600)
	fmt.Fprintln(os.Stderr, "PathForge hiba:", err)
	os.Exit(1)
}
