package games

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"math/big"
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
	// FlexiblePort igaz, ha a szerver tetszőleges porton hajlandó figyelni
	// (a PathFind adaptív portválasztásához).
	FlexiblePort bool `json:"flexible_port"`
}

// Catalog a teljes, beépített játéklistát adja vissza.
func Catalog() []Profile {
	return []Profile{
		{
			Key: "supertuxkart", Name: "SuperTuxKart", Genre: "Gokart / verseny", Folder: "SuperTuxKart",
			ExtractAs: "SuperTuxKart", Download: "https://github.com/supertuxkart/stk-code/releases",
			Repo: "supertuxkart/stk-code", AssetMatch: "(?i)(windows|win64|win).*\\.zip$",
			Note: "LAN szerver a 2759/UDP porton. A players.xml előre készül (név, szín), így nem kér profilkészítést.",
			Exe:  []string{"supertuxkart.exe", "SuperTuxKart.exe", "bin/supertuxkart.exe"},
			Port: 2759, Protocol: "udp", ConfigKind: "stk", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			FlexiblePort: true,
			HostArgs:     []string{"--server-config={SERVER_CONFIG}", "--lan-server=PathForge - {NAME}", "--port={PORT}", "--no-graphics"},
			JoinArgs:     []string{"--connect-now=127.0.0.1:{PORT}"},
		},
		{
			Key: "teeworlds", Name: "Teeworlds", Genre: "2D lövölde", Folder: "Teeworlds",
			ExtractAs: "Teeworlds", Download: "https://github.com/teeworlds/teeworlds/releases",
			Repo: "teeworlds/teeworlds", AssetMatch: "(?i)win.*\\.zip$",
			Note:   "Dedikált szerver a 8303/UDP porton, automatikus csatlakozással.",
			Exe:    []string{"teeworlds.exe"},
			Server: []string{"teeworlds_srv.exe"},
			Port:   8303, Protocol: "udp", ConfigKind: "teeworlds", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			FlexiblePort: true,
			HostArgs:     []string{"-f", "server.cfg"},
			JoinArgs:     []string{"connect 127.0.0.1:{PORT}"},
		},
		{
			Key: "hedgewars", Name: "Hedgewars", Genre: "Worms-szerű stratégia", Folder: "Hedgewars",
			ExtractAs: "Hedgewars", Download: "https://www.hedgewars.org/download.html",
			Note:   "Dedikált szerver (hedgewars-server) a 46631/TCP porton; a kliens a 127.0.0.1 címre csatlakozik.",
			Exe:    []string{"hedgewars.exe", "Hedgewars.exe"},
			Server: []string{"hedgewars-server.exe", "Hedgewars-server.exe"},
			Port:   46631, Protocol: "tcp", ConfigKind: "hedgewars", Dedicated: true, AutoConnect: true, NoAccount: true,
			FlexiblePort: true,
			HostArgs:     []string{"-p", "{PORT}", "--dedicated=True"},
			// A Hedgewars 1.0.0 a --connect helyett kapcsolat-stringet vár, és
			// csak akkor lép be automatikusan, ha az a legelső argumentum. A
			// --config-dir a felhasználói adatokat a mentésmappába izolálja.
			JoinArgs: []string{"hwplay://127.0.0.1:{PORT}", "--config-dir={CONFIG_DIR}"},
		},
		{
			Key: "openra", Name: "OpenRA", Genre: "Klasszikus RTS", Folder: "OpenRA",
			ExtractAs: "OpenRA", Download: "https://github.com/OpenRA/OpenRA/releases",
			Repo: "OpenRA/OpenRA", AssetMatch: "(?i)openra.*(win|windows|x64).*\\.zip$",
			Note:   "OpenRA.Server a 1234/TCP porton; a kliens Launch.Connect kapcsolóval csatlakozik.",
			Exe:    []string{"OpenRA.exe"},
			Server: []string{"OpenRA.Server.exe"},
			Port:   1234, Protocol: "tcp", ConfigKind: "openra", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			FlexiblePort: true,
			// A kliens launcher szóköznél elvágja az értéket, ezért ott a
			// beágyazott idézőjel kell; az OpenRA.Server viszont szó szerint
			// veszi az argumentumot, ezért ott idézőjel nélkül kell átadni.
			HostArgs: []string{"Game.Mod=ra", "Engine.SupportDir={OPENRA_SUPPORT}", "Server.ListenPort={PORT}", "Server.Name=PathForge - {NAME}", "Server.AdvertiseOnline=False", "Server.Discovery=False"},
			JoinArgs: []string{"Game.Mod=ra", "Engine.SupportDir=\"{OPENRA_SUPPORT}\"", "Launch.Connect=127.0.0.1:{PORT}"},
		},
		{
			Key: "luanti", Name: "Luanti (Minetest)", Genre: "Sandbox építős", Folder: "Luanti",
			ExtractAs: "Luanti", Download: "https://github.com/luanti-org/luanti/releases",
			Repo: "luanti-org/luanti", AssetMatch: "(?i)win64.*\\.zip$",
			Note: "Saját világ a mentésmappában, 30000/UDP port, automatikus kliens-csatlakozás.",
			Exe:  []string{"luanti.exe", "minetest.exe", "bin/luanti.exe", "bin/minetest.exe"},
			Port: 30000, Protocol: "udp", ConfigKind: "luanti", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			FlexiblePort: true,
			HostArgs:     []string{"--server", "--config", "{CONFIG}", "--world", "{WORLD}", "--gameid", "minetest_game", "--port", "{PORT}"},
			JoinArgs:     []string{"--config", "{CONFIG}", "--address", "127.0.0.1", "--port", "{PORT}", "--name", "{NAME}", "--go"},
		},
		{
			Key: "wesnoth", Name: "Battle for Wesnoth", Genre: "Körökre osztott stratégia", Folder: "BattleForWesnoth",
			ExtractAs: "BattleForWesnoth", Download: "https://github.com/wesnoth/wesnoth/releases",
			Repo: "wesnoth/wesnoth", AssetMatch: "(?i)(win|windows).*\\.(zip|exe)$",
			Note:   "Többjátékos szerver a 15000/TCP porton; a felhasználónév és a szín automatikus.",
			Exe:    []string{"wesnoth.exe", "Battle for Wesnoth.exe"},
			Server: []string{"wesnothd.exe"},
			Port:   15000, Protocol: "tcp", ConfigKind: "wesnoth", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			FlexiblePort: true,
			HostArgs: []string{"-c", "{SERVER_CONFIG}", "--port", "{PORT}", "--keepalive"},
			// A Wesnoth 1.18 a --server=HOST:PORT kapcsolót használja (a --connect nem létezik).
			JoinArgs: []string{"--multiplayer", "--server=127.0.0.1:{PORT}", "--username={NAME}"},
		},
		{
			Key: "armagetron", Name: "Armagetron Advanced", Genre: "3D Tron", Folder: "Armagetron",
			ExtractAs: "Armagetron", Download: "https://www.armagetronad.org/downloads.php",
			Note:   "Dedikált szerver a 4534/UDP porton; a kliens előre beállított profillal indul (LAN vagy Szerver könyvjelző menüből csatlakozik). Név, amerikai angol nyelv és random szín előre beállítva.",
			Exe:    []string{"armagetronad.exe", "Armagetronad.exe"},
			Server: []string{"armagetronad_dedicated.exe", "armagetronad-dedicated.exe"},
			Port:   4534, Protocol: "udp", ConfigKind: "armagetron", Dedicated: true, AutoConnect: true, NoAccount: true,
			HostArgs: []string{"--configdir", "{SAVE}"},
			JoinArgs: []string{"-w"},
		},
		{
			Key: "openttd", Name: "OpenTTD", Genre: "Közlekedési szimulátor", Folder: "OpenTTD",
			ExtractAs: "OpenTTD", Download: "https://github.com/OpenTTD/OpenTTD/releases",
			Repo: "OpenTTD/OpenTTD", AssetMatch: "(?i)windows.*\\.zip$",
			Note:   "Valódi dedikált szerver (-D) a 3979-es porton, előre generált pályával; a kliens -n kapcsolóval csatlakozik. Az OpenGFX/OpenSFX/OpenMSX alapcsomagok beépítve, offline is indul.",
			Exe:    []string{"openttd.exe", "OpenTTD.exe"},
			Server: []string{"openttd.exe", "OpenTTD.exe"},
			Port:   3979, Protocol: "both", ConfigKind: "openttd", Dedicated: true, AutoConnect: true, NoAccount: true, AutoInstall: true,
			FlexiblePort: true,
			HostArgs:     []string{"-D", "-c", "{CONFIG}", "-G", "{SEED}", "-X"},
			JoinArgs:     []string{"-c", "{CONFIG}", "-n", "127.0.0.1:{PORT}"},
		},
		{
			Key: "warzone2100", Name: "Warzone 2100", Genre: "3D RTS", Folder: "Warzone2100",
			ExtractAs: "Warzone2100", Download: "https://github.com/Warzone2100/warzone2100/releases",
			Repo: "Warzone2100/warzone2100", AssetMatch: "(?i)(win64|windows).*portable.*\\.zip$",
			Note: "A --host és --join kapcsolókkal a 2100-as porton; portmapping nélkül (nincs admin/UPnP), a helyi kliens 127.0.0.1-re csatlakozik.",
			Exe:  []string{"warzone2100.exe", "Warzone2100.exe"},
			Port: 2100, Protocol: "both", ConfigKind: "warzone", AutoConnect: true, NoAccount: true, AutoInstall: true,
			FlexiblePort: true,
			HostArgs:     []string{"--host", "--gameport={PORT}", "--portmapping=0", "--configdir={SAVE}\\config", "--window"},
			JoinArgs:     []string{"--join=127.0.0.1:{PORT}", "--configdir={SAVE}\\config", "--window"},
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
	out := make([]Detected, 0, len(Catalog()))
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
		// Dedikált szerverhez a kliens exe-t is használhatjuk (pl. OpenTTD -D).
		if d.ServerExe == "" && p.Dedicated && d.Exe != "" {
			for _, s := range p.Server {
				if strings.EqualFold(filepath.Base(d.Exe), s) {
					d.ServerExe = d.Exe
					break
				}
			}
		}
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
			baseName := d.Name()
			for _, want := range names {
				if !strings.EqualFold(baseName, filepath.Base(want)) {
					continue
				}
				if strings.Contains(want, "/") {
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
	// A játékos klienst soha nem rejtjük el.
	Hidden  bool
	Title   string
	LogPath string
	// Connect a kliens által ténylegesen használt cím (127.0.0.1:port).
	Connect string
	// Route a jelenleg használt hálózati út (Direkt LAN / Adaptív port / PathFind Tunnel).
	Route string
	// NoStdin igaz, ha a játék nem vár konzol-bemenetet (pl. SuperTuxKart
	// szerver mód); ilyenkor nem csatolunk stdin-t, hogy ne spam-elje a logot.
	NoStdin bool
	// Color a generált játékos-/csapatszín (hex, pl. #12ab34).
	Color string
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

// ServerNamePrefix a játékokban megjelenő szervernév állandó előtagja.
const ServerNamePrefix = "PathForge - "

// ServerName a játékon belüli szervernév egységes formátuma:
// "PathForge - <Név>". Üres név esetén "PathForge - Jatekos".
// Ha a játék karakterkorlátja rövidebb (maxLen > 0), az előtagot megtartva
// csonkolunk, hogy a név mindenképp tartalmazza a PathForge megjelölést.
func ServerName(name string, maxLen int) string {
	name = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\"", "").Replace(name))
	if name == "" {
		name = "Jatekos"
	}
	s := ServerNamePrefix + name
	if maxLen > 0 {
		r := []rune(s)
		if len(r) > maxLen {
			s = strings.TrimRight(string(r[:maxLen]), " ")
		}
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

// randomColor véletlenszerű, élénk de sötét szöveggel is olvasható színt ad.
func randomColor() string {
	palette := []string{
		"#e6194b", "#3cb44b", "#4363d8", "#f58231", "#911eb4",
		"#42d4f4", "#f032e6", "#bfef45", "#fabed4", "#469990",
		"#dcbeff", "#9a6324", "#800000", "#aaffc3", "#808000",
		"#000075", "#a9a9a9", "#ffe119", "#ff4500", "#00ced1",
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(palette))))
	if err != nil {
		return palette[0]
	}
	return palette[n.Int64()]
}

func hexToInt(h string) int {
	h = strings.TrimPrefix(h, "#")
	v, err := strconv.ParseInt(h, 16, 64)
	if err != nil {
		return 0xff0000
	}
	return int(v)
}

// openraColor a PathForge véletlen színéhez legközelebbi hivatalos Red Alert
// színpresetet adja vissza. Az OpenRA csak ezeket a preseteket fogadja el
// (a tetszőleges hex értékeket a szín-validátor elutasíthatja).
func openraColor(hex string) string {
	presets := []string{
		"391D1D", "98331F", "F57606", "F50606", "DDB8FF", "ACF218", "06F739", "F2BC18",
		"200738", "280DF6", "79F2AA", "34BA93", "F861A4", "C718F2", "79CEF2", "2F86F2",
	}
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		return presets[0]
	}
	v, err := strconv.ParseInt(hex, 16, 64)
	if err != nil {
		return presets[0]
	}
	r, g, b := int(v>>16)&0xff, int(v>>8)&0xff, int(v)&0xff
	best, bestDist := presets[0], -1
	for _, p := range presets {
		pv, _ := strconv.ParseInt(p, 16, 64)
		pr, pg, pb := int(pv>>16)&0xff, int(pv>>8)&0xff, int(pv)&0xff
		dr, dg, db := r-pr, g-pg, b-pb
		dist := dr*dr + dg*dg + db*db
		if bestDist < 0 || dist < bestDist {
			best, bestDist = p, dist
		}
	}
	return best
}

// randomSeed egy véletlenszerű pályamag (OpenTTD-hez).
func randomSeed() int {
	n, err := rand.Int(rand.Reader, big.NewInt(2000000000))
	if err != nil {
		return 424242
	}
	return int(n.Int64()) + 1
}

// Prepare előkészíti a mentésmappát, a konfigurációkat és a parancssort.
func Prepare(d Detected, opt PrepareOptions) (*Prepared, error) {
	if !d.Found || d.Exe == "" {
		return nil, fmt.Errorf("a %s nincs telepítve a games/%s mappába", d.Profile.Name, d.Profile.Folder)
	}
	if opt.Port <= 0 {
		opt.Port = d.Profile.Port
	}
	name := strings.TrimSpace(opt.Username)
	if name == "" {
		name = "Jatekos"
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
	hidden := false
	if opt.Host && d.Profile.Dedicated && d.ServerExe != "" {
		exe = d.ServerExe
		hidden = true
	}
	// Biztonsági háló: a játék csak a saját, relatív games/ mappából indítható.
	if d.Root != "" && !isSubDir(d.Root, exe) {
		return nil, fmt.Errorf("a %s futtatható fájlja a games mappán kívül esik: %s", d.Profile.Name, exe)
	}
	color := randomColor()
	p := &Prepared{Profile: d.Profile, Exe: exe, Dir: filepath.Dir(exe), SaveDir: save, Env: env, Hidden: hidden, Color: color}
	if hidden || opt.Host {
		p.Title = fmt.Sprintf("%s - %s (szerver)", name, d.Profile.Name)
		p.LogPath = filepath.Join(save, "PathForge_server.log")
	} else {
		p.Title = fmt.Sprintf("%s - %s", name, d.Profile.Name)
		p.LogPath = filepath.Join(save, "PathForge_game.log")
	}
	files, err := writeConfigs(d.Profile, save, name, opt.Port, opt.Host, exe, color)
	if err != nil {
		return nil, err
	}
	p.Files = files
	vars := map[string]string{
		"NAME": name, "PORT": strconv.Itoa(opt.Port), "IP": "127.0.0.1",
		"SAVE": save, "CONFIG": configFileFor(save, d.Profile.ConfigKind),
		"CONFIG_DIR":     filepath.Join(save, "hedgewars"),
		"OPENRA_SUPPORT": filepath.Join(save, "openra"),
		"WORLD":          worldDirFor(save, d.Profile.ConfigKind),
		"SERVER_CONFIG": serverConfigFor(save, d.Profile),
		"GAME_DIR":      p.Dir,
		"COLOR":         strings.TrimPrefix(color, "#"),
		"SEED":          strconv.Itoa(randomSeed()),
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
	// STK szerver módja nem vár konzol-bemenetet.
	if d.Profile.ConfigKind == "stk" && opt.Host {
		p.NoStdin = true
	}
	if opt.Host && d.Profile.ConfigKind == "stk" {
		// SuperTuxKart szerver mód nem vár konzol-bemenetet.
		p.NoStdin = true
	}
	p.Args = args
	p.Connect = fmt.Sprintf("127.0.0.1:%d", opt.Port)
	return p, nil
}

func appDataOf(save string) string { return filepath.Join(save, "AppData", "Roaming") }

func configFileFor(save, kind string) string {
	switch kind {
	case "luanti":
		return filepath.Join(appDataOf(save), "minetest.conf")
	case "openttd":
		return filepath.Join(save, "openttd.cfg")
	case "armagetron":
		return filepath.Join(save, "user.cfg")
	case "hedgewars":
		return filepath.Join(save, "hedgewars", "settings.ini")
	case "openra":
		return filepath.Join(save, "openra", "settings.yaml")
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
		return filepath.Join(save, "supertuxkart", "server_config.xml")
	case "teeworlds":
		return filepath.Join(appDataOf(save), "Teeworlds", "server.cfg")
	case "openttd":
		return filepath.Join(save, "openttd.cfg")
	case "armagetron":
		return filepath.Join(save, "settings_custom.cfg")
	case "wesnoth":
		return filepath.Join(save, "wesnothd.cfg")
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

func writeConfigs(p Profile, save, name string, port int, host bool, exe, color string) ([]string, error) {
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
		players := stkPlayersXML(name, color)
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
			if err := write(serverConfigFor(save, p), stkServerXML(name, port, color)); err != nil {
				return files, err
			}
		}
	case "teeworlds":
		settings := fmt.Sprintf("player_name \"%s\"\ncl_show_welcome 0\nplayer_color_body %d\nplayer_color_feet %d\n",
			strings.ReplaceAll(name, "\"", ""), hexToInt(color)%1000000, (hexToInt(color)/7)%1000000)
		for _, f := range []string{"settings_ddnet.cfg", "settings.cfg"} {
			if err := write(filepath.Join(appDataOf(save), "Teeworlds", f), settings); err != nil {
				return files, err
			}
		}
		// A settings07.cfg a kliens saját beállításfájlja. Ablakos módot írunk
		// elő: a monitorral pontosan egyező (fullscreen vagy borderless)
		// ablak Windows direct-flip módba kerülhet, amiben a Teeworlds 0.7.5
		// SDL 2.0.8-cal nem jelenít meg képkockát és nem is küld csomagot,
		// ezért a szerver inaktivitás miatt kirúgja a klienst.
		video := "gfx_fullscreen 0\ngfx_borderless 0\ngfx_vsync 0\ngfx_screen_width 0\ngfx_screen_height 0\n"
		if err := write(filepath.Join(appDataOf(save), "Teeworlds", "settings07.cfg"), settings+video); err != nil {
			return files, err
		}
		if host {
			cfg := fmt.Sprintf("sv_name \"%s\"\nsv_port %d\nsv_register 0\nsv_map dm1\nsv_max_clients 8\nsv_rcon_password %s\n",
				ServerName(name, 64), port, randomPass())
			if err := write(serverConfigFor(save, p), cfg); err != nil {
				return files, err
			}
		}
	case "luanti":
		cfg := fmt.Sprintf("name = %s\nport = %d\nbind_address = 0.0.0.0\nserver_name = %s\nserver_announce = false\nmotd = %s\nmax_users = 12\ncreative_mode = true\nenable_damage = false\n",
			name, port, ServerName(name, 64), ServerName(name, 0))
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
		cfg := openttdConfig(name, port, host, color)
		if err := write(configFileFor(save, "openttd"), cfg); err != nil {
			return files, err
		}
	case "armagetron":
		cfg := armagetronUserCfg(name, color, port)
		if err := write(configFileFor(save, "armagetron"), cfg); err != nil {
			return files, err
		}
		if err := write(armagetronVarUserCfg(save), cfg); err != nil {
			return files, err
		}
		if host {
			if err := write(serverConfigFor(save, p), armagetronServerCfg(name, port)); err != nil {
				return files, err
			}
		}
	case "warzone":
		// A Warzone a [General] szekcióból olvassa a kulcsokat. A gameName a
		// hosztolt többjátékos-szoba neve (a LAN/lobby listában ez látszik),
		// a lobbyserver helyi, nem elérhető címre állítva pedig elkerüli az
		// internetes lobby HOST_NOT_ACCESSIBLE hibáját, miközben a helyi/LAN
		// hosztolás zavartalanul működik tovább.
		cfg := fmt.Sprintf("[General]\nplayerName=%s\ncolour=%s\ngameName=%s\nlobbyserver=http://127.0.0.1:9/lobby\n",
			name, strings.TrimPrefix(color, "#"), ServerName(name, 128))
		if err := write(filepath.Join(save, "config", "config"), cfg); err != nil {
			return files, err
		}
	case "openra":
		// Az OpenRA a SupportDir alatt tárolja a profilját; a PathForge ezt a
		// mentésmappába irányítja (Engine.SupportDir), így a név, a szín és a
		// beállítások játékonként izoláltak. Az IntroductionPromptVersion és a
		// SystemInformationVersionPrompt kikapcsolja az első indítási ablakokat.
		safe := strings.NewReplacer("\r", " ", "\n", " ").Replace(name)
		cfg := fmt.Sprintf("Player:\n\tName: %s\n\tColor: %s\nGame:\n\tIntroductionPromptVersion: 9999\n\tFetchNews: false\nDebug:\n\tSystemInformationVersionPrompt: 9999\n",
			safe, openraColor(strings.TrimPrefix(color, "#")))
		if err := write(configFileFor(save, "openra"), cfg); err != nil {
			return files, err
		}
	case "hedgewars":
		// A launcher a --config-dir alatt keresi a settings.ini-t; a [net] nick
		// kulcs állítja be a játékosnevet (a régi "nickname" kulcsot nem ismeri).
		// A frontend/lastroomname előtölti a "Szoba létrehozása" párbeszédet,
		// így a hosztolt szoba neve PathForge - <Név> lesz (max. 40 karakter).
		safe := strings.NewReplacer("\r", " ", "\n", " ").Replace(name)
		room := strings.NewReplacer("\r", " ", "\n", " ").Replace(ServerName(name, 40))
		cfg := fmt.Sprintf("[frontend]\nfirstLaunch=false\nlastroomname=%s\n\n[misc]\nlocale=en_US\n\n[net]\nnick=%s\n", room, safe)
		if err := write(configFileFor(save, "hedgewars"), cfg); err != nil {
			return files, err
		}
	case "wesnoth":
		// A wesnothd -c <fájl> konfigurációjában a motd jelenik meg a
		// csatlakozó klienseknél; ezzel a szerver PathForge - <Név> néven
		// azonosítja magát a többjátékos lobbyban.
		motd := strings.NewReplacer("\"", "'", "\r", " ", "\n", " ").Replace(ServerName(name, 0))
		cfg := fmt.Sprintf("motd=\"%s\"\n", motd)
		if err := write(serverConfigFor(save, p), cfg); err != nil {
			return files, err
		}
	}
	info := fmt.Sprintf("PathForge LAN\nJáték: %s\nFelhasználó: %s\nSzín: %s\nMentésmappa: %s\nIndítás: %s\n", p.Name, name, color, save, exe)
	_ = write(filepath.Join(save, "PathForge_jatek_info.txt"), info)
	return files, nil
}

// openttdConfig a teljes, offline is működő OpenTTD konfiguráció.
func openttdConfig(name string, port int, host bool, color string) string {
	// Az OpenTTD 16 cégszínt ismer (0..15); a véletlen színből stabil
	// leképezéssel választunk, hogy mindig érvényes legyen.
	colour := 0
	for _, r := range color {
		colour = (colour*31 + int(r)) % 16
	}
	return fmt.Sprintf(`[misc]
fullscreen = false
language = english_US
autosave = monthly
[sound]
music_volume = 0
[graphics]
fullscreen = false
resolution = 1280,720
[network]
client_name = %s
server_name = %s
server_port = %d
server_advertise = false
lan_internet = 1
server_password =
company_password =
reload_cfg = false
[game]
difficulty = 1
company_colour = %d
`, name, ServerName(name, 0), port, colour)
}

func armagetronVarUserCfg(save string) string {
	return filepath.Join(appDataOf(save), "Armagetron", "var", "user.cfg")
}

func armagetronUserCfg(name, color string, port int) string {
	safe := strings.NewReplacer("\"", "", "\r", " ", "\n", " ").Replace(name)
	return fmt.Sprintf(`# PathForge - előre beállított kliens konfiguráció
FIRST_USE 0
PLAYER_1 %s
PLAYER_RANDOM_COLOR 1
LANGUAGE_FIRST American English
LANGUAGE_SECOND Hungarian
AUTO_TEAM 1
BOOKMARK_0_NAME "%s"
BOOKMARK_0_ADDRESS 127.0.0.1
BOOKMARK_0_PORT %d
`, safe, ServerName(name, 0), port)
}

func armagetronServerCfg(name string, port int) string {
	safe := strings.NewReplacer("\"", "", "\r", " ", "\n", " ").Replace(ServerName(name, 63))
	return fmt.Sprintf(`# PathForge - dedikált szerver
SERVER_NAME "%s"
SERVER_PORT %d
MAX_CLIENTS 12
MIN_PLAYERS 0
BACKWARD_COMPATIBILITY 1
TALK_TO_MASTER 0
`, safe, port)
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
		for _, v := range []string{"config-0.10", "config-0.11", "config-1.4", "config-1.5"} {
			dirs = append(dirs, filepath.Join(base, v))
		}
	}
	return dirs
}

func stkPlayersXML(name, color string) string {
	safe := html.EscapeString(name)
	uid := 1
	for _, r := range name {
		uid = uid*31 + int(r)
		if uid < 0 {
			uid = -uid
		}
	}
	uid = uid%2000000000 + 1
	// Kart-szín sáv: 0..4 (a SuperTuxKart ennyit ismer a default-kart-color mezőben)
	kartColor := 0
	for i, c := range name {
		kartColor += int(c) * (i + 1)
	}
	if kartColor < 0 {
		kartColor = -kartColor
	}
	kartColor = kartColor % 5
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
	fmt.Fprintf(&b, "  <player name=\"%s\" guest=\"false\" use-frequency=\"3\" unique-id=\"%d\" is-default=\"true\" default-kart-color=\"%d\">\n", safe, uid, kartColor)
	b.WriteString("    <story-mode first-time=\"false\">\n")
	for _, t := range tracks {
		fmt.Fprintf(&b, "      <%s solved=\"won\" best_while_slower=\"false\"/>\n", t)
	}
	b.WriteString("    </story-mode>\n    <achievements online=\"false\"/>\n  </player>\n</players>\n")
	b.WriteString("<!-- kart szín: " + color + " -->\n")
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
  <language value="hu"/>
</config>
`, html.EscapeString(name))
}

func stkServerXML(name string, port int, color string) string {
	srv := html.EscapeString(ServerName(name, 0))
	return fmt.Sprintf(`<?xml version="1.0"?>
<server-config version="6">
  <server-name value="%s"/>
  <server-port value="%d"/>
  <server-mode value="3"/>
  <server-difficulty value="0"/>
  <gp-track-count value="3"/>
  <soccer-goal-target value="false"/>
  <wan-server value="false"/>
  <enable-console value="true"/>
  <server-max-players value="8"/>
  <private-server-password value=""/>
  <motd value="%s"/>
  <ai-handling value="false"/>
  <ai-anywhere value="false"/>
</server-config>
<!-- szín: %s -->
`, srv, port, srv, html.EscapeString(color))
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
