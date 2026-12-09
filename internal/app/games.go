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
	Download_   *DownloadJob `json:"download_job,omitempty"`
}

func (g *RunningGame) View() RunningGameView {
	g.mu.Lock()
	defer g.mu.Unlock()
	join := ""
	if g.LocalPort > 0 {
		join = fmt.Sprintf("127.0.0.1:%d", g.LocalPort)
	}
	return RunningGameView{
		Key: g.Key, Name: g.Name, State: g.State, Port: g.Port,
		Protocol: g.Protocol, PID: g.Proc.PID(), HostID: g.HostID,
		HostName: g.HostName, LocalPort: g.LocalPort, JoinAddr: join,
		StartedAt: g.StartedAt.Unix(), SaveDir: g.SaveDir, Exe: g.Exe,
		Args: append([]string(nil), g.Args...),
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
	hosted := map[string]bool{}
	joined := map[string]bool{}
	for _, r := range a.running {
		if r.State == "hosting" {
			hosted[r.Key] = true
		} else {
			joined[r.Key] = true
		}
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
			Download_: jobs[d.Profile.Key],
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

func (a *App) canLaunch(admin bool) bool {
	return admin || a.LocalGameAdmin()
}

// StartHost elindítja a kiválasztott játékot a helyi gépen.
// A szobában látható hosztoláshoz Game Admin jog kell, a saját (solo) indításhoz nem.
func (a *App) StartHost(key string, admin, announce bool) (RunningGameView, error) {
	if announce && !a.canLaunch(admin) {
		return RunningGameView{}, errors.New("a szobában való hosztoláshoz Game Admin jog szükséges – indítsd \"Saját játék\" módban, vagy kérj jogot az admin panelen")
	}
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
	prep, err := games.Prepare(d, games.PrepareOptions{
		Username: name, SavesRoot: a.Paths.SavesRoot, Port: d.Profile.Port, Host: announce, Solo: !announce,
	})
	if err != nil {
		return RunningGameView{}, err
	}
	proc, err := games.Start(prep)
	if err != nil {
		return RunningGameView{}, fmt.Errorf("indítási hiba: %w", err)
	}
	// Dedikált szerver mellé a hoszt saját kliense is elindul, hogy ő is tudjon
	// játszani. A kliens a 127.0.0.1-re csatlakozik, így nem kell tűzfal-engedély.
	var extra *gamesProcess
	if announce && prep.Hidden {
		if cp, err := games.Prepare(d, games.PrepareOptions{
			Username: name, SavesRoot: a.Paths.SavesRoot, Port: d.Profile.Port, Host: false,
		}); err == nil {
			if cl, err := games.Start(cp); err == nil {
				extra = cl
			} else {
				a.logf("a hoszt kliense nem indult el: %v", err)
			}
		}
	}
	state := "hosting"
	if !announce {
		state = "solo"
	}
	rg := &RunningGame{
		Key: key, Name: d.Profile.Name, State: state, Port: prep.Profile.Port,
		Protocol: prep.Profile.Protocol, HostID: a.Ident.ID, HostName: name,
		Proc: proc, Extra: extra, StartedAt: time.Now(), SaveDir: prep.SaveDir,
		Exe: prep.Exe, Args: prep.Args,
	}
	a.mu.Lock()
	a.running[key] = rg
	a.mu.Unlock()
	a.active.Store(d.Profile.Name)
	a.logf("játék elindult: %s (port %d, %s, %s)", d.Profile.Name, prep.Profile.Port, state, prep.SaveDir)
	if announce {
		a.broadcastGame(rg.Info("hosting"))
	}
	a.Publish("games", "host", rg.View())
	go a.watchGame(rg)
	return rg.View(), nil
}

// JoinGame egy távoli hoszt játékához csatlakozik helyi alagúton keresztül.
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
	tun, err := a.StartClientTunnel(sess, remote.Port, d.Profile.Protocol)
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

// InitGameAssets létrehozza a README-ket és a tartalék letöltő szkriptet.
func InitGameAssets(gamesDir string) error {
	if err := os.MkdirAll(gamesDir, 0o755); err != nil {
		return err
	}
	for _, p := range games.Catalog() {
		dir := filepath.Join(gamesDir, p.Folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		readme := filepath.Join(dir, "README_IDE_MASOLD.txt")
		if _, err := os.Stat(readme); err == nil {
			continue
		}
		content := readmeText(p)
		if err := os.WriteFile(readme, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return writeDownloadScript(gamesDir)
}

func readmeText(p games.Profile) string {
	return fmt.Sprintf(`%s – PathForge LAN játék
=====================================

Ide másold a játék HORDOZHATÓ Windows változatát:
  games\%s\

Futtatható fájl, amit a launcher keres:
  %s

Letöltési oldal:
  %s

Fontos:
  * A PathForge a játékot saját mentésmappából indítja:
    %%USERPROFILE%%\Saved Games\PathForge_Saves\%s
  * A tutorialok és a profilkészítés előre be vannak állítva.
  * A játék beépített letöltője a WebUI-ban is elérhető
    ("Automata letöltés" gomb).

%s
`, p.Name, p.Folder, strings.Join(p.Exe, " / "), p.Download, p.ExtractAs, p.Note)
}

func writeDownloadScript(gamesDir string) error {
	var b strings.Builder
	b.WriteString(`# PathForge - fallback game downloader (PowerShell 5.1)
# Usage: powershell -ExecutionPolicy Bypass -File .\download_all_games.ps1
# Downloads the portable Windows .zip of each game into games\<Game>\.
$ErrorActionPreference = "Continue"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 } catch {}

function Save-Zip($url, $out) {
  Write-Host "Downloading: $url" -ForegroundColor Cyan
  try { Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $out -Headers @{ "User-Agent" = "PathForge/1.0" } }
  catch { Write-Warning $_.Exception.Message; return $false }
  return (Test-Path $out)
}

function Expand-Game($zip, $dest) {
  if (-not (Test-Path $zip)) { return }
  New-Item -ItemType Directory -Force -Path $dest | Out-Null
  $tmp = Join-Path $dest "_extract"
  Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
  New-Item -ItemType Directory -Force -Path $tmp | Out-Null
  try { Expand-Archive -Path $zip -DestinationPath $tmp -Force } catch { Write-Warning $_.Exception.Message; return }
  $items = @(Get-ChildItem -Path $tmp -Force)
  if ($items.Count -eq 1 -and $items[0].PSIsContainer) {
    Get-ChildItem -Path $items[0].FullName -Force | Move-Item -Destination $dest -Force
  } else {
    Get-ChildItem -Path $tmp -Force | Move-Item -Destination $dest -Force
  }
  Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
  Remove-Item $zip -Force -ErrorAction SilentlyContinue
  Write-Host "Installed: $dest" -ForegroundColor Green
}

function Install-GitHub($repo, $pattern, $folder, $key) {
  $dest = Join-Path $here $folder
  Write-Host "GitHub release: $repo" -ForegroundColor Cyan
  try {
    $rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$repo/releases/latest" -Headers @{ "User-Agent" = "PathForge/1.0"; "Accept" = "application/vnd.github+json" }
  } catch { Write-Warning "API error: $($_.Exception.Message)"; return }
  $asset = $rel.assets | Where-Object { $_.name -match "(?i)^.*\.zip$" -and $_.name -match $pattern } | Select-Object -First 1
  if (-not $asset) { $asset = $rel.assets | Where-Object { $_.name -match "(?i)^.*(win|windows).*\.zip$" } | Select-Object -First 1 }
  if (-not $asset) { Write-Warning "No Windows zip asset found for $repo - download manually."; return }
  $zip = Join-Path $here "$key.zip"
  if (Save-Zip $asset.browser_download_url $zip) { Expand-Game $zip $dest }
}
`)
	for _, p := range games.Catalog() {
		fmt.Fprintf(&b, "\n# %s\n", p.Name)
		switch {
		case p.Repo != "":
			fmt.Fprintf(&b, "Install-GitHub \"%s\" \"%s\" \"%s\" \"%s\"\n", p.Repo, p.AssetMatch, p.Folder, p.Key)
		case p.DirectURL != "":
			fmt.Fprintf(&b, "$z = Join-Path $here \"%s.zip\"\n", p.Key)
			fmt.Fprintf(&b, "if (Save-Zip \"%s\" $z) { Expand-Game $z (Join-Path $here \"%s\") }\n", p.DirectURL, p.Folder)
		default:
			fmt.Fprintf(&b, "Write-Host \"Manual download: %s\" -ForegroundColor Yellow\n", p.Download)
		}
	}
	b.WriteString("\nWrite-Host \"Done. Check the games folder, then start PathForge.\" -ForegroundColor Green\n")
	return os.WriteFile(filepath.Join(gamesDir, "download_all_games.ps1"), []byte(b.String()), 0o644)
}
