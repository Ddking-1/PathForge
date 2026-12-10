package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pathforge/internal/games"
	"pathforge/internal/proto"
)

type gamesProcess = games.Process

type GameView struct {
	Key         string       `json:"key"`
	Name        string       `json:"name"`
	Genre       string       `json:"genre"`
	Folder      string       `json:"folder"`
	ExtractAs   string       `json:"extract_as"`
	Download    string       `json:"download"`
	Note        string       `json:"note"`
	Exe         string       `json:"exe"`
	Dir         string       `json:"dir"`
	Port        int          `json:"port"`
	Protocol    string       `json:"protocol"`
	Detected    bool         `json:"detected"`
	Dedicated   bool         `json:"dedicated"`
	AutoConnect bool         `json:"auto_connect"`
	NoAccount   bool         `json:"no_account"`
	AutoInstall bool         `json:"auto_install"`
	Hosting     bool         `json:"hosting"`
	Joined      bool         `json:"joined"`
	HostArgs    []string     `json:"host_args"`
	JoinArgs    []string     `json:"join_args"`
	// ServerName a játékon belüli szervernév (PathForge - <Név>), amit a
	// hosztoló játék listájában/lobbyjában a csatlakozó játékosok látnak.
	ServerName string       `json:"server_name"`
	Download_  *DownloadJob `json:"download_job,omitempty"`
	// Route a jelenleg használt hálózati út (direkt LAN / adaptív port / PathFind tunnel).
	Route     string `json:"route,omitempty"`
	RouteNote string `json:"route_note,omitempty"`
	// ServerLog elérhető-e élő szerver-log ehhez a játékhoz.
	ServerLog bool `json:"server_log"`
	// FirewallOK: a bejövő forgalom engedélyezett-e (ha nem, egyszeri tűzfal-engedély kellhet).
	FirewallOK bool `json:"firewall_ok"`
}

func (g *RunningGame) View() RunningGameView {
	g.mu.Lock()
	defer g.mu.Unlock()
	join := ""
	if g.LocalPort > 0 {
		join = fmt.Sprintf("127.0.0.1:%d", g.LocalPort)
	}
	extraPID := 0
	if g.Extra != nil {
		extraPID = g.Extra.PID()
	}
	return RunningGameView{
		Key: g.Key, Name: g.Name, State: g.State, Port: g.Port,
		Protocol: g.Protocol, PID: g.Proc.PID(), HostID: g.HostID,
		HostName: g.HostName, LocalPort: g.LocalPort, JoinAddr: join,
		StartedAt: g.StartedAt.Unix(), SaveDir: g.SaveDir, Exe: g.Exe,
		Args:  append([]string(nil), g.Args...),
		Route: g.Route, RouteNote: g.RouteNote, Connect: g.Connect,
		ServerPID: extraPID, ServerLog: g.ServerLog, LogPath: g.LogPath,
		Dedicated:  g.Dedicated,
		FirewallOK: g.FirewallOK,
	}
}

func (g *RunningGame) Info(state string) proto.GameInfo {
	g.mu.Lock()
	defer g.mu.Unlock()
	return proto.GameInfo{
		ID: g.Key + "-" + g.HostID, GameKey: g.Key, Name: g.Name,
		HostID: g.HostID, HostName: g.HostName, Port: g.Port,
		Protocol: g.Protocol, State: state, LocalPort: g.LocalPort,
		JoinAddr: fmt.Sprintf("127.0.0.1:%d", g.Port), StartedAt: g.StartedAt.Unix(),
		Route: g.Route, Connect: g.Connect,
	}
}

func (g *RunningGame) Stop() {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	g.stopped = true
	pid := g.Proc.PID()
	tun := g.Tunnel
	extra := g.Extra
	g.mu.Unlock()
	if tun != nil {
		tun.Close()
	}
	if extra != nil && extra.PID() > 0 {
		killTree(extra.PID(), extra)
	}
	if pid > 0 {
		killTree(pid, g.Proc)
	}
}

// killTree leállítja a folyamatot és a gyermekeit; ha nem megy, közvetlenül öl.
func killTree(pid int, p *gamesProcess) {
	cmd := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
	hideWindow(cmd)
	if err := cmd.Run(); err != nil && p != nil && p.Cmd != nil && p.Cmd.Process != nil {
		_ = p.Cmd.Process.Kill()
	}
}

func (g *RunningGame) isStopped() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stopped
}

// GameViews a beépített katalógust és a helyi állapotot egyesíti.
func (a *App) GameViews() []GameView {
	det := games.Detect(a.Paths.GamesDir)
	a.mu.RLock()
	localName := games.ServerName(a.Cfg.Username, 0)
	hosted := map[string]bool{}
	joined := map[string]bool{}
	routes := map[string]string{}
	routeNotes := map[string]string{}
	fwOK := map[string]bool{}
	for _, r := range a.running {
		if r.State == "hosting" {
			hosted[r.Key] = true
		} else {
			joined[r.Key] = true
		}
		routes[r.Key] = r.Route
		routeNotes[r.Key] = r.RouteNote
		fwOK[r.Key] = r.FirewallOK
	}
	jobs := make(map[string]*DownloadJob, len(a.downloads))
	for k, v := range a.downloads {
		cp := *v
		jobs[k] = &cp
	}
	a.mu.RUnlock()
	out := make([]GameView, 0, len(det))
	for _, d := range det {
		out = append(out, GameView{
			Key: d.Profile.Key, Name: d.Profile.Name, Genre: d.Profile.Genre,
			Folder: d.Profile.Folder, ExtractAs: d.Profile.ExtractAs,
			Download: d.Profile.Download, Note: d.Profile.Note,
			Exe: d.Exe, Dir: d.Dir, Port: d.Profile.Port, Protocol: d.Profile.Protocol,
			Detected: d.Found, Dedicated: d.Profile.Dedicated,
			AutoConnect: d.Profile.AutoConnect, NoAccount: d.Profile.NoAccount,
			AutoInstall: d.Profile.AutoInstall, Hosting: hosted[d.Profile.Key],
			Joined:    joined[d.Profile.Key],
			HostArgs:  append([]string(nil), d.Profile.HostArgs...),
			JoinArgs:  append([]string(nil), d.Profile.JoinArgs...),
			ServerName: localName,
			Download_: jobs[d.Profile.Key],
			Route:     routes[d.Profile.Key], RouteNote: routeNotes[d.Profile.Key],
			ServerLog:  hosted[d.Profile.Key],
			FirewallOK: fwOK[d.Profile.Key],
		})
	}
	return out
}

func (a *App) detectGame(key string) (games.Detected, error) {
	for _, d := range games.Detect(a.Paths.GamesDir) {
		if d.Profile.Key == key {
			if !d.Found {
				return d, fmt.Errorf("a %s nincs a games/%s mappában (használd az Automata Letöltést)", d.Profile.Name, d.Profile.Folder)
			}
			return d, nil
		}
	}
	return games.Detected{}, errors.New("ismeretlen játék")
}

// canLaunch: a saját gépen való hosztoláshoz nem kell admin/Game Admin.
func (a *App) canLaunch(admin bool) bool {
	return true
}

// freePort a kért porton próbál figyelni; ha foglalt, egy szabad portot ad.
func freePort(protoKind string, want int) int {
	for i := 0; i < 40; i++ {
		p := want + i
		if p > 65535 {
			break
		}
		if portFree(protoKind, p) {
			return p
		}
	}
	return want
}

func portFree(protoKind string, port int) bool {
	if protoKind == "udp" {
		c, err := netListenUDP(port)
		if err != nil {
			return false
		}
		_ = c.Close()
		return true
	}
	c, err := netListenTCP(port)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// StartHost elindítja a kiválasztott játékot a helyi gépen.
// Admin/Game Admin nélkül is működik: a host mindig a saját gépén hosztol.
func (a *App) StartHost(key string, admin, announce bool) (RunningGameView, error) {
	name, err := a.nameOrErr()
	if err != nil {
		return RunningGameView{}, err
	}
	d, err := a.detectGame(key)
	if err != nil {
		return RunningGameView{}, err
	}
	a.mu.RLock()
	if r := a.running[key]; r != nil {
		a.mu.RUnlock()
		return RunningGameView{}, fmt.Errorf("a %s már fut ezen a gépen", d.Profile.Name)
	}
	a.mu.RUnlock()

	port := d.Profile.Port
	adapted := false
	if d.Profile.FlexiblePort {
		port = freePort(d.Profile.Protocol, port)
		adapted = port != d.Profile.Port
	}
	prep, err := games.Prepare(d, games.PrepareOptions{
		Username: name, SavesRoot: a.Paths.SavesRoot, Port: port, Host: true,
	})
	if err != nil {
		return RunningGameView{}, err
	}
	route := "Direkt LAN"
	note := fmt.Sprintf("A szerver a %d-es porton figyel; a helyi kliens 127.0.0.1:%d-re csatlakozik (nincs Hairpin NAT hiba).", port, port)
	if adapted {
		// PathFind: a játék saját portja foglalt/blokkolt volt, ezért a
		// PathForge egy szabad, engedélyezett portra hangolta a szervert és a klienst.
		route = "Adaptív port"
		note = fmt.Sprintf("A(z) %d-es port foglalt/blokkolt volt, ezért a PathFind %d-re hangolta a szervert és a klienst (127.0.0.1:%d).", d.Profile.Port, port, port)
	}
	if a.NetModeNow() != NetFull {
		// Nincs közvetlen bejövő TCP: a forgalom a PathFind mux alagúton megy.
		route = "PathFind Tunnel"
		if adapted {
			note = fmt.Sprintf("A(z) %d-es port foglalt/blokkolt volt, ezért a PathFind %d-re hangolta a szervert és a klienst, majd a saját titkosított alagútján viszi át a forgalmat (kliens: 127.0.0.1:%d).", d.Profile.Port, port, port)
		} else {
			note = fmt.Sprintf("A közvetlen bejövő kapcsolat nem elérhető, ezért a PathFind Tunnel viszi át a forgalmat (szerver: %d, kliens: 127.0.0.1:%d).", port, port)
		}
	}
	// Az útvonal a játék saját termináljában is látszik.
	prep.Route = route
	proc, err := games.Start(prep)
	if err != nil {
		return RunningGameView{}, fmt.Errorf("indítási hiba: %w", err)
	}
	// A hoszt saját kliense is elindul a dedikált szerver mellé, és mindig a
	// 127.0.0.1-re csatlakozik: így nem ütközik a Hairpin NAT / külső IP hibába.
	var extra *gamesProcess
	if d.Profile.Dedicated {
		if cp, err := games.Prepare(d, games.PrepareOptions{
			Username: name, SavesRoot: a.Paths.SavesRoot, Port: port, Host: false,
		}); err == nil {
			cp.Title = fmt.Sprintf("%s - %s (kliens)", name, d.Profile.Name)
			cp.LogPath = filepath.Join(cp.SaveDir, "PathForge_client.log")
			cp.Route = route
			if cl, err := games.Start(cp); err == nil {
				extra = cl
			} else {
				a.logf("a hoszt kliense nem indult el: %v", err)
			}
		}
	}
	state := "hosting"
	rg := &RunningGame{
		Key: key, Name: d.Profile.Name, State: state, Port: port,
		Protocol: prep.Profile.Protocol, HostID: a.Ident.ID, HostName: name,
		Proc: proc, Extra: extra, StartedAt: time.Now(), SaveDir: prep.SaveDir,
		Exe: prep.Exe, Args: prep.Args, Route: route, RouteNote: note,
		Connect: fmt.Sprintf("127.0.0.1:%d", port), LogPath: prep.LogPath,
		Dedicated: prep.Hidden, ServerLog: true, FirewallOK: a.NetModeNow() == NetFull,
	}
	a.mu.Lock()
	a.running[key] = rg
	a.mu.Unlock()
	a.active.Store(d.Profile.Name)
	a.logf("játék elindult: %s (port %d, %s, %s) – %s", d.Profile.Name, port, state, prep.SaveDir, route)
	if announce {
		a.broadcastGame(rg.Info("hosting"))
	}
	a.Publish("games", "host", rg.View())
	go a.watchGame(rg)
	return rg.View(), nil
}

// JoinGame egy távoli hoszt játékához csatlakozik; ha a játék portja blokkolt,
// a PathForge tunnel viszi át a forgalmat a megtalált működő útvonalon.
func (a *App) JoinGame(hostID string, admin bool) (RunningGameView, error) {
	name, err := a.nameOrErr()
	if err != nil {
		return RunningGameView{}, err
	}
	a.mu.RLock()
	remote, ok := a.remoteGames[hostID]
	sess := a.sessions[hostID]
	a.mu.RUnlock()
	if !ok || remote.State != "hosting" {
		return RunningGameView{}, errors.New("a távoli játék már nem elérhető")
	}
	if sess == nil {
		return RunningGameView{}, errors.New("nincs élő kapcsolat a hoszttal")
	}
	d, err := a.detectGame(remote.GameKey)
	if err != nil {
		return RunningGameView{}, err
	}
	a.mu.RLock()
	if r := a.running[remote.GameKey]; r != nil {
		a.mu.RUnlock()
		return RunningGameView{}, fmt.Errorf("a %s már fut ezen a gépen", d.Profile.Name)
	}
	a.mu.RUnlock()
	// A tunnel a játék saját portját nyitja meg a loopbacken, hogy a játék
	// változtatás nélkül, "helyi szerverként" csatlakozhasson.
	tun, err := a.StartClientTunnelPref(sess, remote.Port, d.Profile.Protocol, d.Profile.Port)
	if err != nil {
		return RunningGameView{}, err
	}
	prep, err := games.Prepare(d, games.PrepareOptions{
		Username: name, SavesRoot: a.Paths.SavesRoot, Port: tun.LocalPort, Host: false,
	})
	if err != nil {
		tun.Close()
		return RunningGameView{}, err
	}
	prep.Route = "PathFind Tunnel"
	proc, err := games.Start(prep)
	if err != nil {
		tun.Close()
		return RunningGameView{}, fmt.Errorf("kliens indítási hiba: %w", err)
	}
	rg := &RunningGame{
		Key: remote.GameKey, Name: d.Profile.Name, State: "joined", Port: remote.Port,
		LocalPort: tun.LocalPort, Protocol: d.Profile.Protocol, HostID: hostID,
		HostName: remote.HostName, Proc: proc, Tunnel: tun, StartedAt: time.Now(),
		SaveDir: prep.SaveDir, Exe: prep.Exe, Args: prep.Args,
		Route:      "PathFind Tunnel",
		RouteNote:  fmt.Sprintf("A játék a 127.0.0.1:%d helyi loopback porton csatlakozik; a PathForge Tunnel a talált működő útvonalon továbbítja a(z) %s:%d felé.", tun.LocalPort, remote.HostName, remote.Port),
		Connect:    fmt.Sprintf("127.0.0.1:%d", tun.LocalPort),
		LogPath:    prep.LogPath,
		ServerLog:  false,
		FirewallOK: true,
	}
	a.mu.Lock()
	a.running[remote.GameKey] = rg
	a.mu.Unlock()
	a.active.Store(d.Profile.Name)
	a.logf("csatlakozás a %s játékhoz (%s), helyi port: %d", d.Profile.Name, remote.HostName, tun.LocalPort)
	a.Publish("games", "join", rg.View())
	go a.watchGame(rg)
	return rg.View(), nil
}

func (a *App) watchGame(rg *RunningGame) {
	err := rg.Proc.Wait()
	if rg.isStopped() {
		return
	}
	a.mu.Lock()
	if cur := a.running[rg.Key]; cur == rg {
		delete(a.running, rg.Key)
	}
	a.mu.Unlock()
	a.active.Store("")
	if rg.Tunnel != nil {
		rg.Tunnel.Close()
	}
	reason := "a játékfolyamat kilépett"
	if err != nil {
		reason += ": " + err.Error()
	}
	a.logf("%s leállt (%s)", rg.Name, reason)
	if rg.State == "hosting" {
		info := rg.Info("stopped")
		info.StopReason = reason
		a.broadcastGame(info)
	}
	a.Publish("games", "stop", rg.Key)
}

// StopGame leállítja a helyi hosztolt vagy csatlakozott játékot.
func (a *App) StopGame(key string, admin bool) error {
	a.mu.RLock()
	rg := a.running[key]
	a.mu.RUnlock()
	if rg == nil {
		return errors.New("ez a játék nem fut")
	}
	rg.Stop()
	a.mu.Lock()
	if a.running[key] == rg {
		delete(a.running, key)
	}
	a.mu.Unlock()
	a.active.Store("")
	if rg.State == "hosting" {
		info := rg.Info("stopped")
		info.StopReason = "a hoszt leállította"
		a.broadcastGame(info)
	}
	a.logf("%s leállítva", rg.Name)
	a.Publish("games", "stop", key)
	return nil
}

// GameLog a játék élő kimenetének utolsó sorait adja vissza.
func (a *App) GameLog(key string, maxBytes int) (string, error) {
	a.mu.RLock()
	rg := a.running[key]
	a.mu.RUnlock()
	path := ""
	if rg != nil {
		path = rg.LogPath
		if rg.ServerLog {
			srv := filepath.Join(rg.SaveDir, "PathForge_server.log")
			if st, err := os.Stat(srv); err == nil && st.Size() > 0 {
				path = srv
			}
		}
	} else {
		// Leállított játék: a mentésmappából is megmutatjuk az utolsó logot.
		if det, err := a.detectGame(key); err == nil {
			save := games.SaveDir(a.Paths.SavesRoot, det.Profile.ExtractAs)
			for _, cand := range []string{"PathForge_server.log", "PathForge_game.log"} {
				p := filepath.Join(save, cand)
				if st, err := os.Stat(p); err == nil && st.Size() > 0 {
					path = p
					break
				}
			}
		}
	}
	if path == "" {
		return "", errors.New("ehhez a játékhoz még nincs log")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if maxBytes <= 0 {
		maxBytes = 24000
	}
	st, err := f.Stat()
	if err == nil && st.Size() > int64(maxBytes) {
		_, _ = f.Seek(st.Size()-int64(maxBytes), 0)
	}
	buf := make([]byte, maxBytes)
	n, _ := f.Read(buf)
	return string(buf[:n]), nil
}

// GameRoute a játékhoz tartozó hálózati út rövid leírása (a felülethez).
func (a *App) GameRoute(key string) string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if rg := a.running[key]; rg != nil {
		return rg.Route
	}
	return ""
}

// context bevonása a fordfthoz (a futtatott játékok hosszú életűek).
var _ = context.Background

func (a *App) broadcastGame(info proto.GameInfo) {
	a.broadcast(proto.Envelope{Type: "game", Game: &info})
}

// SetGameAdmin beállítja egy peer Game Admin jogát és értesíti.
func (a *App) SetGameAdmin(peerID string, enabled bool) error {
	if peerID == "" {
		return errors.New("hiányzó peer azonosító")
	}
	a.mu.Lock()
	a.Cfg.GameAdmins[peerID] = enabled
	sess := a.sessions[peerID]
	a.mu.Unlock()
	a.saveConfig()
	if sess != nil {
		_ = sess.send(proto.Envelope{Type: "role", Role: &proto.RoleUpdate{GameAdmin: enabled}})
	}
	name := a.PeerName(peerID)
	if len(peerID) >= 8 {
		name += " (" + peerID[:8] + ")"
	}
	a.logf("Game Admin jog %s: %v", name, enabled)
	a.Publish("state", "gameadmin", peerID)
	return nil
}

func (a *App) JoinableGame(hostID string) (proto.GameInfo, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	g, ok := a.remoteGames[hostID]
	return g, ok
}

func (a *App) PeerName(id string) string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if p := a.nearby[id]; p != nil && p.Name != "" {
		return p.Name
	}
	return id
}

func (a *App) removeRemoteGames(hostID string) {
	a.mu.Lock()
	if _, ok := a.remoteGames[hostID]; ok {
		delete(a.remoteGames, hostID)
	}
	a.mu.Unlock()
	a.Publish("games", "remote", proto.GameInfo{HostID: hostID, State: "stopped"})
}

// ---------- automata játék-letöltő ----------

// StartDownload elindítja a játék háttér-letöltését és kicsomagolását.
func (a *App) StartDownload(key string) (DownloadJob, error) {
	profile, ok := games.ByKey(key)
	if !ok {
		return DownloadJob{}, errors.New("ismeretlen játék")
	}
	a.mu.Lock()
	if j := a.downloads[key]; j != nil && (j.State == "downloading" || j.State == "extracting") {
		cp := *j
		a.mu.Unlock()
		return cp, nil
	}
	job := &DownloadJob{Key: key, Name: profile.Name, State: "downloading", Started: time.Now().Unix()}
	a.downloads[key] = job
	a.mu.Unlock()
	a.logf("játék letöltés indult: %s", profile.Name)
	a.Publish("download", "start", job)
	go func() {
		ctx, cancel := context.WithTimeout(a.Ctx, 30*time.Minute)
		defer cancel()
		dest, err := games.Install(ctx, profile, a.Paths.GamesDir, func(done, total int64) {
			a.mu.Lock()
			j := a.downloads[key]
			if j != nil {
				j.Done = done
				j.Total = total
				if total > 0 {
					j.Percent = int(done * 100 / total)
					if j.Percent > 99 && done < total {
						j.Percent = 99
					}
				}
				j.State = "downloading"
			}
			a.mu.Unlock()
			a.Publish("download", "progress", key)
		})
		a.mu.Lock()
		j := a.downloads[key]
		if j == nil {
			j = &DownloadJob{Key: key, Name: profile.Name, Started: time.Now().Unix()}
			a.downloads[key] = j
		}
		if err != nil {
			j.State = "error"
			j.Error = err.Error()
			j.Percent = 0
		} else {
			j.State = "done"
			j.Percent = 100
			j.Path = dest
		}
		cp := *j
		a.mu.Unlock()
		if err != nil {
			a.logf("játék letöltési hiba (%s): %v", profile.Name, err)
		} else {
			a.logf("játék telepítve: %s -> %s", profile.Name, dest)
		}
		a.Publish("download", "done", cp)
		a.Publish("state", "games", nil)
	}()
	return *job, nil
}

// InitGameAssets gondoskodik a games mappáról.
func InitGameAssets(gamesDir string) error {
	return os.MkdirAll(gamesDir, 0o755)
}

// readmeText már nem használt, de a fordító kedvéért megtartott segédfüggvény.
func readmeText(p games.Profile) string {
	return fmt.Sprintf("%s – PathForge LAN játék\n\nIde másold a játék HORDOZHATÓ Windows változatát:\n  games\\%s\\\n\nLetöltési oldal:\n  %s\n",
		p.Name, p.Folder, p.Download)
}

var _ = strings.TrimSpace
