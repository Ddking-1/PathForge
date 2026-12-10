// Package config kezeli a hordozható alkalmazás útvonalait és beállításait.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	AppName       = "PathForge"
	Version       = "1.0.8.1"
	DefaultWeb    = 8787
	DefaultRoom   = "lan"
	MaxNameLength = 24
)

// Paths a futtatási környezet összes fontos mappáját tartalmazza.
type Paths struct {
	ExeDir    string `json:"exe_dir"`
	DataDir   string `json:"data_dir"`
	Config    string `json:"config"`
	Identity  string `json:"identity"`
	LogFile   string `json:"log_file"`
	GamesDir  string `json:"games_dir"`
	Downloads string `json:"downloads"`
	SavesRoot string `json:"saves_root"`
	CacheDir  string `json:"cache_dir"`
	CacheFile string `json:"cache_file"`
	TempDir   string `json:"temp_dir"`
}

// Config a felhasználói beállítások, melyek a program mappáján kívül tárolódnak.
type Config struct {
	Username      string            `json:"username"`
	WebPort       int               `json:"web_port"`
	TCPPort       int               `json:"tcp_port"`
	QUICPort      int               `json:"quic_port"`
	Room          string            `json:"room"`
	GameAdminSelf bool              `json:"game_admin_self"`
	KnownPeers    map[string]string `json:"known_peers"`
	GameAdmins    map[string]bool   `json:"game_admins"`
	Blocked       map[string]int64  `json:"blocked_until"`
	DHTEnabled    bool              `json:"dht_enabled"`
	STUNEnabled   bool              `json:"stun_enabled"`
	CreatedAt     int64             `json:"created_at"`
}

var nameRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._\-]{0,23}$`)

// ValidateName ellenőrzi a jelszó nélküli felhasználónevet.
func ValidateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("a felhasználónév nem lehet üres")
	}
	if len([]rune(name)) > MaxNameLength {
		return "", fmt.Errorf("a felhasználónév legfeljebb %d karakter lehet", MaxNameLength)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("a felhasználónév vezérlőkaraktert tartalmaz")
		}
	}
	if !nameRe.MatchString(name) {
		return "", errors.New("csak betű, szám, szóköz, pont, kötőjel és aláhúzás használható")
	}
	return name, nil
}

// ResolvePaths kiszámítja a portable program összes útvonalát.
// A forrás- és játékmappa az exe mellett marad, a személyes adatok a profilban.
func ResolvePaths(exeDir, dataOverride string) (Paths, error) {
	if exeDir == "" {
		exe, err := os.Executable()
		if err != nil {
			return Paths{}, err
		}
		exeDir = filepath.Dir(exe)
		if strings.Contains(strings.ToLower(exe), "go-build") {
			if wd, err := os.Getwd(); err == nil {
				exeDir = wd
			}
		}
	}
	exeDir, err := filepath.Abs(exeDir)
	if err != nil {
		return Paths{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return Paths{}, errors.New("nem sikerült meghatározni a felhasználói profilt")
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		local = filepath.Join(home, "AppData", "Local")
	}
	dataDir := dataOverride
	if dataDir == "" {
		dataDir = filepath.Join(local, AppName)
	}
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return Paths{}, err
	}
	cacheDir := filepath.Join(home, "Saved Games", AppName+"_Cache")
	// A játékok alapból az exe melletti games/ mappában vannak. Ha az létezik,
	// azt használjuk (akkor is, ha csak olvasható). Ha nem létezik és nem is
	// hozható létre az exe mellett (pl. Program Files), a felhasználói
	// profilba esünk vissza, hogy ne legyen szükség admin jogra.
	gamesDir := filepath.Join(exeDir, "games")
	if _, statErr := os.Stat(gamesDir); statErr != nil {
		if !dirUsable(gamesDir) {
			gamesDir = filepath.Join(dataDir, "games")
		}
	}
	p := Paths{
		ExeDir:    exeDir,
		DataDir:   dataDir,
		Config:    filepath.Join(dataDir, "config.json"),
		Identity:  filepath.Join(dataDir, "identity.json"),
		LogFile:   filepath.Join(dataDir, "pathforge.log"),
		GamesDir:  gamesDir,
		Downloads: filepath.Join(home, "Downloads", AppName),
		SavesRoot: filepath.Join(home, "Saved Games", AppName+"_Saves"),
		CacheDir:  cacheDir,
		CacheFile: filepath.Join(cacheDir, "routes.json"),
		TempDir:   filepath.Join(dataDir, "tmp"),
	}
	for _, dir := range []string{p.DataDir, p.GamesDir, p.Downloads, p.SavesRoot, p.CacheDir, p.TempDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Paths{}, fmt.Errorf("mappa létrehozása (%s): %w", dir, err)
		}
	}
	return p, nil
}

// dirUsable igaz, ha a mappa létezik, vagy létrehozható és írható.
func dirUsable(dir string) bool {
	if st, err := os.Stat(dir); err == nil {
		if !st.IsDir() {
			return false
		}
		f, err := os.CreateTemp(dir, ".pf-write-*")
		if err != nil {
			return false
		}
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		return true
	}
	parent := filepath.Dir(dir)
	f, err := os.CreateTemp(parent, ".pf-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// Default visszaadja az új telepítés alapértelmezéseit.
func Default() *Config {
	return &Config{
		WebPort:     DefaultWeb,
		Room:        DefaultRoom,
		KnownPeers:  map[string]string{},
		GameAdmins:  map[string]bool{},
		Blocked:     map[string]int64{},
		DHTEnabled:  true,
		STUNEnabled: true,
		CreatedAt:   time.Now().Unix(),
	}
}

// Load beolvassa a konfigurációt, hiányzó fájl esetén alapértelmezést ad.
func Load(path string) (*Config, error) {
	cfg := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, cfg); err != nil {
		return nil, fmt.Errorf("érvénytelen config.json: %w", err)
	}
	cfg.normalize()
	return cfg, nil
}

func (c *Config) normalize() {
	if c.Room == "" {
		c.Room = DefaultRoom
	}
	if c.WebPort < 1 || c.WebPort > 65535 {
		c.WebPort = DefaultWeb
	}
	if c.KnownPeers == nil {
		c.KnownPeers = map[string]string{}
	}
	if c.GameAdmins == nil {
		c.GameAdmins = map[string]bool{}
	}
	if c.Blocked == nil {
		c.Blocked = map[string]int64{}
	}
	if c.CreatedAt == 0 {
		c.CreatedAt = time.Now().Unix()
	}
}

var saveMu sync.Mutex

// Save atomikusan kiírja a konfigurációt.
func Save(path string, cfg *Config) error {
	if cfg == nil {
		return errors.New("nil konfiguráció")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
