// Package games a támogatott LAN játékok profiljait, letöltését, mentés-átirányítását és indítását kezeli.
package games

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Profile struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Genre       string   `json:"genre"`
	Folder      string   `json:"folder"`
	ExtractAs   string   `json:"extract_as"`
	Download    string   `json:"download"`
	Repo        string   `json:"repo,omitempty"`
	AssetMatch  string   `json:"asset_match,omitempty"`
	DirectURL   string   `json:"direct_url,omitempty"`
	Note        string   `json:"note"`
	Exe         []string `json:"-"`
	Server      []string `json:"-"`
	Port        int      `json:"port"`
	Protocol    string   `json:"protocol"`
	HostArgs    []string `json:"host_args"`
	JoinArgs    []string `json:"join_args"`
	SaveArgs    []string `json:"save_args"`
	ConfigKind  string   `json:"config_kind"`
	Dedicated   bool     `json:"dedicated"`
	AutoConnect bool     `json:"auto_connect"`
	NoAccount   bool     `json:"no_account"`
	AutoInstall bool     `json:"auto_install"`
}

// Catalog a teljes, beépített játéklistát adja vissza.
func Catalog() []Profile {
	return []Profile{
		{
			Key: "supertuxkart", Name: "SuperTuxKart", Genre: "Gokart / verseny", Folder: "SuperTuxKart",
			ExtractAs: "SuperTuxKart", Download: "https://github.com/supertuxkart/stk-code/releases",
			Repo: "supertuxkart/stk-code", AssetMatch: "(?i)(windows|win64|win).*\\.zip$",
			Note: "LAN szerver a 2759/UDP porton. A players.xml előre készül, így nem kér profilkészítést.",
			Exe:  []string{"supertuxkart.exe", "SuperTuxKart.exe", "bin/supertuxkart.exe"},
			Port: 2759, Protocol: "udp", ConfigKind: "stk", AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"--server-config={SERVER_CONFIG}", "--lan-server={NAME}"},
			JoinArgs: []string{"--connect-now=127.0.0.1:{PORT}"},
		},
		{
			Key: "teeworlds", Name: "Teeworlds", Genre: "2D lövölde", Folder: "Teeworlds",
			ExtractAs: "Teeworlds", Download: "https://github.com/teeworlds/teeworlds/releases",
			Repo: "teeworlds/teeworlds", AssetMatch: "(?i)win.*\\.zip$",
			Note:   "Dedikált szerver a 8303/UDP porton, automatikus csatlakozással.",
			Exe:    []string{"teeworlds.exe", "teeworlds_srv.exe"},
			Server: []string{"teeworlds_srv.exe"},
			Port:   8303, Protocol: "udp", ConfigKind: "teeworlds", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"-f", "{SERVER_CONFIG}"},
			JoinArgs: []string{"connect 127.0.0.1:{PORT}"},
		},
		{
			Key: "xonotic", Name: "Xonotic", Genre: "Aréna FPS", Folder: "Xonotic",
			ExtractAs: "Xonotic", Download: "https://xonotic.org/download/",
			DirectURL: "https://dl.xonotic.org/xonotic-0.8.6.zip",
			Note:      "Dedikált Xonotic szerver a 26000/UDP porton; a kliens a 127.0.0.1 címre csatlakozik.",
			Exe:       []string{"xonotic.exe", "xonotic-sdl.exe", "xonotic-wgl.exe"},
			Server:    []string{"xonotic-dedicated.exe", "xonotic.exe"},
			Port:      26000, Protocol: "udp", ConfigKind: "xonotic", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"-userdir", "{SAVE}", "-sessionid", "pathforge", "+serverconfig", "server.cfg", "+port", "{PORT}", "+net_address", "0.0.0.0", "+maxplayers", "12", "+sv_public", "0"},
			JoinArgs: []string{"-userdir", "{SAVE}", "-sessionid", "pathforge", "+name", "{NAME}", "+connect", "127.0.0.1:{PORT}"},
		},
		{
			Key: "hedgewars", Name: "Hedgewars", Genre: "Worms-szerű stratégia", Folder: "Hedgewars",
			ExtractAs: "Hedgewars", Download: "https://www.hedgewars.org/download.html",
			Note: "A 46631/TCP porton hosztol; a kliens a 127.0.0.1 címre csatlakozik.",
			Exe:  []string{"hedgewars.exe", "Hedgewars.exe"},
			Port: 46631, Protocol: "tcp", ConfigKind: "generic", AutoConnect: true, NoAccount: true,
			HostArgs: []string{"--port", "{PORT}"},
			JoinArgs: []string{"--connect", "127.0.0.1:{PORT}"},
		},
		{
			Key: "openra", Name: "OpenRA", Genre: "Klasszikus RTS", Folder: "OpenRA",
			ExtractAs: "OpenRA", Download: "https://github.com/OpenRA/OpenRA/releases",
			Repo: "OpenRA/OpenRA", AssetMatch: "(?i)openra.*(win|windows|x64).*\\.zip$",
			Note:   "OpenRA.Server a 1234/TCP porton; a kliens Launch.Connect kapcsolóval csatlakozik.",
			Exe:    []string{"OpenRA.exe", "bin/OpenRA.exe"},
			Server: []string{"OpenRA.Server.exe", "bin/OpenRA.Server.exe"},
			Port:   1234, Protocol: "tcp", ConfigKind: "openra", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"Game.Mod=ra", "Server.ListenPort={PORT}", "Server.Name={NAME} PathForge", "Server.AdvertiseOnline=False", "Server.Discovery=False"},
			JoinArgs: []string{"Game.Mod=ra", "Launch.Connect=127.0.0.1:{PORT}"},
		},
		{
			Key: "luanti", Name: "Luanti (Minetest)", Genre: "Sandbox építős", Folder: "Luanti",
			ExtractAs: "Luanti", Download: "https://github.com/luanti-org/luanti/releases",
			Repo: "luanti-org/luanti", AssetMatch: "(?i)win64.*\\.zip$",
			Note: "Saját világ a mentésmappában, 30000/UDP port, automatikus kliens-csatlakozás.",
			Exe:  []string{"luanti.exe", "minetest.exe", "bin/luanti.exe", "bin/minetest.exe"},
			Port: 30000, Protocol: "udp", ConfigKind: "luanti", AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"--server", "--config", "{CONFIG}", "--world", "{WORLD}", "--gameid", "minetest_game", "--port", "{PORT}"},
			JoinArgs: []string{"--config", "{CONFIG}", "--address", "127.0.0.1", "--port", "{PORT}", "--name", "{NAME}", "--go"},
		},
		{
			Key: "zerok", Name: "Zero-K", Genre: "Sci-fi RTS", Folder: "Zero-K",
			ExtractAs: "Zero-K", Download: "https://zero-k.info/",
			Note: "A Zero-K saját lobbyval működik (fiók szükséges a hivatalos lobbyhoz). A launcher a játékot indítja, LAN csatlakozás a 8452-es porton.",
			Exe:  []string{"Zero-K.exe", "zero-k.exe"},
			Port: 8452, Protocol: "both", ConfigKind: "generic", AutoConnect: false, NoAccount: false,
			HostArgs: []string{}, JoinArgs: []string{},
		},
		{
			Key: "wesnoth", Name: "Battle for Wesnoth", Genre: "Körökre osztott stratégia", Folder: "BattleForWesnoth",
			ExtractAs: "BattleForWesnoth", Download: "https://github.com/wesnoth/wesnoth/releases",
			Repo: "wesnoth/wesnoth", AssetMatch: "(?i)(win|windows).*\\.(zip|exe)$",
			Note:   "Többjátékos szerver a 15000/TCP porton; a felhasználónév automatikus.",
			Exe:    []string{"wesnoth.exe", "Battle for Wesnoth.exe"},
			Server: []string{"wesnothd.exe"},
			Port:   15000, Protocol: "tcp", ConfigKind: "wesnoth", AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"--multiplayer", "--server", "--port", "{PORT}", "--username", "{NAME}"},
			JoinArgs: []string{"--multiplayer", "--connect", "127.0.0.1:{PORT}", "--username", "{NAME}"},
			SaveArgs: []string{"--userdata-dir", "{SAVE}", "--config-dir", "{SAVE}\\config"},
		},
		{
			Key: "armagetron", Name: "Armagetron Advanced", Genre: "3D Tron", Folder: "Armagetron",
			ExtractAs: "Armagetron", Download: "https://www.armagetronad.org/downloads.php",
			Note:   "A 4534/UDP porton érhető el; a kliens a --connect kapcsolóval indul.",
			Exe:    []string{"armagetronad.exe", "Armagetronad.exe"},
			Server: []string{"armagetronad-dedicated.exe"},
			Port:   4534, Protocol: "udp", ConfigKind: "armagetron", AutoConnect: true, NoAccount: true,
			HostArgs: []string{}, JoinArgs: []string{"--connect", "127.0.0.1"},
			SaveArgs: []string{"--configdir", "{SAVE}"},
		},
		{
			Key: "openttd", Name: "OpenTTD", Genre: "Közlekedési szimulátor", Folder: "OpenTTD",
			ExtractAs: "OpenTTD", Download: "https://github.com/OpenTTD/OpenTTD/releases",
			Repo: "OpenTTD/OpenTTD", AssetMatch: "(?i)windows.*\\.zip$",
			Note: "A 3979-es porton; a hoszt a játékban indít szervert, a kliens -n kapcsolóval csatlakozik.",
			Exe:  []string{"openttd.exe", "OpenTTD.exe"},
			Port: 3979, Protocol: "both", ConfigKind: "openttd", AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"-c", "{CONFIG}"},
			JoinArgs: []string{"-c", "{CONFIG}", "-n", "127.0.0.1:{PORT}"},
		},
		{
			Key: "warzone2100", Name: "Warzone 2100", Genre: "3D RTS", Folder: "Warzone2100",
			ExtractAs: "Warzone2100", Download: "https://github.com/Warzone2100/warzone2100/releases",
			Repo: "Warzone2100/warzone2100", AssetMatch: "(?i)(win64|windows).*portable.*\\.zip$",
			Note: "A --host és --join kapcsolókkal a 2100-as porton; a konfiguráció a mentésmappába kerül.",
			Exe:  []string{"warzone2100.exe", "Warzone2100.exe"},
			Port: 2100, Protocol: "both", ConfigKind: "warzone", AutoConnect: true, NoAccount: true, AutoInstall: true,
			HostArgs: []string{"--host", "--configdir", "{SAVE}\\config"},
			JoinArgs: []string{"--join", "127.0.0.1:{PORT}", "--configdir", "{SAVE}\\config"},
		},
	}
}

func ByKey(key string) (Profile, bool) {
	for _, p := range Catalog() {
		if p.Key == key {
			return p, true
		}
	}
	return Profile{}, false
}

type Detected struct {
	Profile   Profile
	Root      string
	Exe       string
	ServerExe string
	Dir       string
	Found     bool
}

// Detect megkeresi a games/ mappában a profilhoz tartozó futtatható fájlokat.
func Detect(gamesDir string) []Detected {
	out := make([]Detected, 0, 11)
	for _, p := range Catalog() {
		d := Detected{Profile: p, Root: gamesDir, Dir: filepath.Join(gamesDir, p.Folder)}
		if exe := findExe(gamesDir, p.Folder, p.Exe); exe != "" {
			d.Exe = exe
			d.Dir = filepath.Dir(exe)
			if !isSubDir(gamesDir, d.Dir) {
				d.Dir = filepath.Join(gamesDir, p.Folder)
			}
			d.Found = true
		}
		d.ServerExe = findExe(gamesDir, p.Folder, p.Server)
		out = append(out, d)
	}
	return out
}

func isSubDir(root, child string) bool {
	r, err1 := filepath.Abs(root)
	c, err2 := filepath.Abs(child)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(r, c)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func findExe(gamesDir, folder string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	root := filepath.Join(gamesDir, folder)
	bases := []string{root}
	if _, err := os.Stat(root); err != nil {
		bases = []string{gamesDir}
	}
	for _, base := range bases {
		var found string
		_ = filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
			if err != nil || found != "" {
				return nil
			}
			if d.IsDir() {
				rel, _ := filepath.Rel(gamesDir, path)
				if strings.Count(rel, string(filepath.Separator)) >= 4 {
					return filepath.SkipDir
				}
				return nil
			}
			baseName := strings.ToLower(d.Name())
			for _, want := range names {
				if baseName != strings.ToLower(filepath.Base(want)) {
					continue
				}
				if strings.Contains(strings.ToLower(want), "/") {
					rel, _ := filepath.Rel(gamesDir, path)
					if !strings.HasSuffix(strings.ToLower(filepath.ToSlash(rel)), strings.ToLower(filepath.ToSlash(want))) {
						continue
					}
				}
				found = path
				return filepath.SkipAll
			}
			return nil
		})
		if found != "" {
			return found
		}
	}
	return ""
}

type PrepareOptions struct {
	Username  string
	SavesRoot string
	Port      int
	Host      bool
	// Solo: helyben induló játék, nem csatlakozunk sehova (nincs connect arg).
	Solo bool
}

type Prepared struct {
	Profile Profile
	Exe     string
	Dir     string
	SaveDir string
	Args    []string
	Env     []string
	Files   []string
	// Hidden igaz, ha háttérben futó kiszolgálót indítunk (dedikált szerver).
	// Játékos klienst soha nem rejtünk el, mert akkor „nem indul el” látszatot kelt.
	Hidden bool
}

// SaveDir a játék személyes mentésmappája a Saved Games alatt.
func SaveDir(root, gameName string) string {
	return filepath.Join(root, sanitizeFolder(gameName))
}

func sanitizeFolder(s string) string {
	s = strings.TrimSpace(s)
	repl := strings.NewReplacer("<", "_", ">", "_", ":", "_", "\"", "_", "/", "_", "\\", "_", "|", "_", "?", "_", "*", "_")
	s = repl.Replace(s)
	s = strings.Trim(s, ". ")
	if s == "" {
		s = "Game"
	}
	return s
}

func expand(tmpl []string, vars map[string]string) []string {
	out := make([]string, 0, len(tmpl))
	for _, a := range tmpl {
		for k, v := range vars {
			a = strings.ReplaceAll(a, "{"+k+"}", v)
		}
		out = append(out, a)
	}
	return out
}

// Prepare előkészíti a mentésmappát, a konfigurációkat és a parancssort.
func Prepare(d Detected, opt PrepareOptions) (*Prepared, error) {
	if !d.Found || d.Exe == "" {
		return nil, fmt.Errorf("a %s nincs telepítve a games/%s mappába", d.Profile.Name, d.Profile.Folder)
	}
	if opt.Port <= 0 {
		opt.Port = d.Profile.Port
	}
	save := SaveDir(opt.SavesRoot, d.Profile.ExtractAs)
	for _, dir := range []string{save, filepath.Join(save, "config")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	env, err := RedirectedEnv(save)
	if err != nil {
		return nil, err
	}
	exe := d.Exe
	if opt.Host && d.Profile.Dedicated && d.ServerExe != "" {
		exe = d.ServerExe
	}
	// Biztonsági háló: a játék csak a saját, relatív games/ mappából indítható.
	if d.Root != "" && !isSubDir(d.Root, exe) {
		return nil, fmt.Errorf("a %s futtatható fájlja a games mappán kívül esik: %s", d.Profile.Name, exe)
	}
	p := &Prepared{Profile: d.Profile, Exe: exe, Dir: filepath.Dir(exe), SaveDir: save, Env: env}
	p.Hidden = opt.Host && d.Profile.Dedicated && d.ServerExe != "" && strings.EqualFold(exe, d.ServerExe)
	files, err := writeConfigs(d.Profile, save, opt.Username, opt.Port, opt.Host, exe)
	if err != nil {
		return nil, err
	}
	p.Files = files
	vars := map[string]string{
		"NAME": opt.Username, "PORT": strconv.Itoa(opt.Port), "IP": "127.0.0.1",
		"SAVE": save, "CONFIG": configFileFor(save, d.Profile.ConfigKind),
		"WORLD":         worldDirFor(save, d.Profile.ConfigKind),
		"SERVER_CONFIG": serverConfigFor(save, d.Profile),
		"GAME_DIR":      p.Dir,
	}
	tmpl := d.Profile.JoinArgs
	if opt.Host {
		tmpl = d.Profile.HostArgs
	}
	if opt.Solo {
		tmpl = nil
	}
	args := expand(tmpl, vars)
	args = append(args, expand(d.Profile.SaveArgs, vars)...)
	if opt.Host && d.Profile.Key == "xonotic" && !strings.Contains(strings.ToLower(filepath.Base(exe)), "dedicated") {
		args = append([]string{"-dedicated"}, args...)
	}
	p.Args = args
	return p, nil
}

func appDataOf(save string) string { return filepath.Join(save, "AppData", "Roaming") }

func configFileFor(save, kind string) string {
	switch kind {
	case "luanti":
		return filepath.Join(appDataOf(save), "minetest.conf")
	case "openttd":
		return filepath.Join(appDataOf(save), "openttd.cfg")
	default:
		return filepath.Join(appDataOf(save), "pathforge.cfg")
	}
}

func worldDirFor(save, kind string) string {
	if kind == "luanti" {
		return filepath.Join(appDataOf(save), "worlds", "pathforge")
	}
	return filepath.Join(appDataOf(save), "world")
}

func serverConfigFor(save string, p Profile) string {
	switch p.ConfigKind {
	case "stk":
		return filepath.Join(appDataOf(save), "supertuxkart", "server_config.xml")
	case "teeworlds":
		return filepath.Join(appDataOf(save), "Teeworlds", "server.cfg")
	case "xonotic":
		return filepath.Join(appDataOf(save), "xonotic", "data", "server.cfg")
	default:
		return filepath.Join(appDataOf(save), "server.cfg")
	}
}

func randomPass() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func writeConfigs(p Profile, save, name string, port int, host bool, exe string) ([]string, error) {
	var files []string
	write := func(path, content string) error {
		if err := writeFile(path, content); err != nil {
			return err
		}
		files = append(files, path)
		return nil
	}
	switch p.ConfigKind {
	case "stk":
		players := stkPlayersXML(name)
		base := filepath.Join(appDataOf(save), "supertuxkart")
		dirs := stkConfigDirs(base)
		for _, dir := range dirs {
			if err := write(filepath.Join(dir, "players.xml"), players); err != nil {
				return files, err
			}
			if err := write(filepath.Join(dir, "config.xml"), stkUserConfig(name)); err != nil {
				return files, err
			}
		}
		if host {
			if err := write(serverConfigFor(save, p), stkServerXML(name, port)); err != nil {
				return files, err
			}
		}
	case "teeworlds":
		settings := fmt.Sprintf("player_name \"%s\"\ncl_show_welcome 0\ncl_auto_demo 0\n", strings.ReplaceAll(name, "\"", ""))
		for _, f := range []string{"settings_ddnet.cfg", "settings.cfg"} {
			if err := write(filepath.Join(appDataOf(save), "Teeworlds", f), settings); err != nil {
				return files, err
			}
		}
		if host {
			cfg := fmt.Sprintf("sv_name \"%s PathForge\"\nsv_port %d\nsv_register 0\nsv_map dm1\nsv_max_clients 8\nsv_rcon_password %s\n", name, port, randomPass())
			if err := write(serverConfigFor(save, p), cfg); err != nil {
				return files, err
			}
		}
	case "xonotic":
		if err := write(filepath.Join(appDataOf(save), "xonotic", "data", "autoexec.cfg"),
			fmt.Sprintf("name \"%s\"\n", strings.ReplaceAll(name, "\"", ""))); err != nil {
			return files, err
		}
		if host {
			cfg := fmt.Sprintf("sv_public 0\nhostname \"%s PathForge\"\nport %d\nnet_address 0.0.0.0\nmaxplayers 12\n", name, port)
			if err := write(serverConfigFor(save, p), cfg); err != nil {
				return files, err
			}
		}
	case "luanti":
		cfg := fmt.Sprintf("name = %s\nport = %d\nbind_address = 0.0.0.0\nserver_name = %s PathForge\nmotd = PathForge LAN szerver\nmax_users = 12\ncreative_mode = true\nenable_damage = false\n", name, port, name)
		if err := write(configFileFor(save, "luanti"), cfg); err != nil {
			return files, err
		}
		world := worldDirFor(save, "luanti")
		if err := os.MkdirAll(world, 0o755); err != nil {
			return files, err
		}
		mt := "gameid = minetest_game\nbackend = sqlite3\nplayer_backend = sqlite3\nauth_backend = sqlite3\nmod_storage_backend = sqlite3\nworld_name = pathforge\n"
		if err := write(filepath.Join(world, "world.mt"), mt); err != nil {
			return files, err
		}
	case "openttd":
		cfg := fmt.Sprintf("[misc]\nfullscreen = false\n[network]\nserver_name = %s PathForge\nserver_port = %d\n", name, port)
		if err := write(configFileFor(save, "openttd"), cfg); err != nil {
			return files, err
		}
	}
	info := fmt.Sprintf("PathForge LAN\nJáték: %s\nFelhasználó: %s\nMentésmappa: %s\nIndítás: %s\n", p.Name, name, save, exe)
	_ = write(filepath.Join(save, "PathForge_jatek_info.txt"), info)
	return files, nil
}

func stkConfigDirs(base string) []string {
	var dirs []string
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "config-") {
			dirs = append(dirs, filepath.Join(base, e.Name()))
		}
	}
	if len(dirs) == 0 {
		for _, v := range []string{"config-0.10", "config-0.11", "config-1.4"} {
			dirs = append(dirs, filepath.Join(base, v))
		}
	}
	return dirs
}

func stkPlayersXML(name string) string {
	safe := html.EscapeString(name)
	uid := 1
	for _, r := range name {
		uid = uid*31 + int(r)
		if uid < 0 {
			uid = -uid
		}
	}
	uid = uid%2000000000 + 1
	tracks := []string{
		"abyss", "candela_city", "cocoa_temple", "cornfield_crossing", "fortmagma",
		"gp1", "gp2", "gp3", "gp4", "granparadiso_island", "green_valley", "hacienda",
		"lighthouse", "mansion", "mines", "minigolf", "olivermath", "sandtrack",
		"scotland", "snowmountain", "snowpeak", "stk_enterprise", "unlock_bonus_kart1",
		"unlock_bonus_kart2", "unlock_supertux", "volcano_island", "xr591", "zengarden",
	}
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\"?>\n<players version=\"1\">\n")
	fmt.Fprintf(&b, "  <current player=\"%s\"/>\n", safe)
	fmt.Fprintf(&b, "  <player name=\"%s\" guest=\"false\" use-frequency=\"3\" unique-id=\"%d\" is-default=\"true\" default-kart-color=\"0\">\n", safe, uid)
	b.WriteString("    <story-mode first-time=\"false\">\n")
	for _, t := range tracks {
		fmt.Fprintf(&b, "      <%s solved=\"won\" best_while_slower=\"false\"/>\n", t)
	}
	b.WriteString("    </story-mode>\n    <achievements online=\"false\"/>\n  </player>\n</players>\n")
	return b.String()
}

func stkUserConfig(name string) string {
	return fmt.Sprintf(`<?xml version="1.0"?>
<config version="6">
  <player name="%s"/>
  <tutorial-done value="true"/>
  <menu-tutorial-done value="true"/>
  <kart-tutorial-done value="true"/>
  <internet-status value="0"/>
</config>
`, html.EscapeString(name))
}

func stkServerXML(name string, port int) string {
	return fmt.Sprintf(`<?xml version="1.0"?>
<server-config version="6">
  <server-name value="%s PathForge"/>
  <server-port value="%d"/>
  <server-mode value="3"/>
  <server-difficulty value="0"/>
  <gp-track-count value="3"/>
  <soccer-goal-target value="false"/>
  <wan-server value="false"/>
  <enable-console value="false"/>
  <server-max-players value="8"/>
  <private-server-password value=""/>
  <motd value="PathForge LAN"/>
  <ai-handling value="false"/>
  <ai-anywhere value="false"/>
</server-config>
`, html.EscapeString(name), port)
}

// RedirectedEnv a játék konfigurációját és mentéseit a semleges mentésmappába irányítja.
func RedirectedEnv(save string) ([]string, error) {
	appData := filepath.Join(save, "AppData", "Roaming")
	localApp := filepath.Join(save, "AppData", "Local")
	for _, d := range []string{appData, localApp, filepath.Join(save, ".config"), filepath.Join(save, ".local", "share")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	override := map[string]string{
		"HOME":            save,
		"APPDATA":         appData,
		"LOCALAPPDATA":    localApp,
		"XDG_CONFIG_HOME": filepath.Join(save, ".config"),
		"XDG_DATA_HOME":   filepath.Join(save, ".local", "share"),
	}
	var env []string
	for _, kv := range os.Environ() {
		k := kv
		if i := strings.Index(kv, "="); i >= 0 {
			k = kv[:i]
		}
		if _, ok := override[strings.ToUpper(k)]; ok {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range override {
		env = append(env, k+"="+v)
	}
	return env, nil
}
