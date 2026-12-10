// Package app összefogja a PathForge hálózati, játék- és webes rétegeit.
package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pathforge/internal/config"
	"pathforge/internal/discovery"
	"pathforge/internal/identity"
	"pathforge/internal/netx"
	"pathforge/internal/proto"
)

// adminKeySHA256 a privát admin kulcs SHA-256 lenyomata (hex).
// A plaintext kulcs nem szerepel a forrásban.
const adminKeySHA256 = "1e0876cbdf9f745a067ecf4dabb48d6887ed557df19ca93c3af4aa7c0876dc32"

type Options struct {
	ExeDir  string
	DataDir string
	Name    string
	WebPort int
	TCPPort int
}

type Peer struct {
	ID        string
	Name      string
	Hostname  string
	OS        string
	OSVersion string
	IPs       []string
	PublicIP  string
	TCPPort   int
	QUICPort  int
	WebPort   int
	Game      string
	GameAdmin bool
	Addr      string
	// SrcAddr a peer hirdetésének valódi forrása (IP:port). Ezen a porton a
	// peer már kifelé küldött, ezért ide visszalyukasztva a tűzfal/NAT
	// beengedi a választ - akkor is, ha a hirdetett port elérhetetlen.
	SrcAddr    string
	LastSeen   time.Time
	FirstSeen  time.Time
	OpenPorts  []int
	Methods    []string
	Dialing    bool
	LastDial   time.Time
	HasSession bool
	RTTms      int64
	Via        string
	RelayFor   []string
	Telemetry  proto.Telemetry
	Hints      int
}

type Session struct {
	app       *App
	conn      *netx.Conn
	ctrl      netx.Stream
	enc       *json.Encoder
	writeMu   sync.Mutex
	closeOnce sync.Once
	done      chan struct{}

	ID        string
	SessionID string
	Hello     *proto.Hello
	Remote    proto.Telemetry
	PingMs    atomic.Int64
	LastRecv  atomic.Int64
	SentBytes atomic.Int64
	RecvBytes atomic.Int64
	GameAdmin atomic.Bool
	connected time.Time
}

type FileRecord struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Path      string `json:"path"`
	From      string `json:"from"`
	FromID    string `json:"from_id"`
	TS        int64  `json:"ts"`
	Direction string `json:"direction"`
	Status    string `json:"status"`
	Progress  int    `json:"progress"`
	Error     string `json:"error,omitempty"`
}

type LogLine struct {
	TS   int64  `json:"ts"`
	Text string `json:"text"`
}

type Event struct {
	Type  string      `json:"type"`
	Event string      `json:"event,omitempty"`
	Data  interface{} `json:"data,omitempty"`
	TS    int64       `json:"ts"`
}

type DownloadJob struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Percent int    `json:"percent"`
	Error   string `json:"error,omitempty"`
	Path    string `json:"path,omitempty"`
	Started int64  `json:"started"`
}

type RunningGame struct {
	mu        sync.Mutex
	Key       string
	Name      string
	State     string
	Port      int
	LocalPort int
	Protocol  string
	HostID    string
	HostName  string
	Proc      *gamesProcess
	Extra     *gamesProcess
	Tunnel    *Tunnel
	StartedAt time.Time
	SaveDir   string
	Exe       string
	Args      []string
	// Route a jelenleg használt hálózati út leírása (Direkt LAN / PathFind tunnel).
	Route     string
	RouteNote string
	Connect   string
	LogPath   string
	ServerLog bool
	Dedicated bool
	// FirewallOK: a bejövő forgalom engedélyezett-e.
	FirewallOK bool
	stopped    bool
}

type App struct {
	Paths config.Paths
	Cfg   *config.Config
	Ident *identity.Identity
	Ctx   context.Context
	Stop  context.CancelFunc
	Start time.Time

	Hostname  string
	OSName    string
	OSVersion string
	IPs       []string

	log     *slog.Logger
	logFile *os.File

	mu          sync.RWMutex
	sessions    map[string]*Session
	nearby      map[string]*Peer
	chat        []proto.ChatMessage
	seenChat    map[string]int64
	files       []FileRecord
	running     map[string]*RunningGame
	remoteGames map[string]proto.GameInfo
	adminTokens map[string]time.Time
	attempts    map[string][]int64
	publicIP    string
	publicUDP   int
	stunStatus  string
	subs        map[chan Event]struct{}
	logBuf      []LogLine
	hints       []discovery.Hint
	routes      []proto.Route
	relayFor    map[string]bool
	downloads   map[string]*DownloadJob

	localGameAdmin bool
	tcpPort        int
	quicPort       int
	discState      discovery.Status
	discovery      *discovery.Discovery

	tunnels  map[string]*Tunnel
	seq      atomic.Uint64
	bytesTx  atomic.Int64
	bytesRx  atomic.Int64
	active   atomic.Value
	burstEnd atomic.Bool

	netMu      sync.Mutex
	listenOn   bool
	listenNote string
	fwStatus   string
	netStarted bool
	netMode    string
	quicLn     *netx.QuicListener
}

// New inicializálja az alkalmazást, de még nem indít hálózatot.
func New(opt Options) (*App, error) {
	paths, err := config.ResolvePaths(opt.ExeDir, opt.DataDir)
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(paths.Config)
	if err != nil {
		return nil, err
	}
	if opt.Name != "" {
		name, err := config.ValidateName(opt.Name)
		if err != nil {
			return nil, err
		}
		cfg.Username = name
	}
	if opt.WebPort > 0 {
		cfg.WebPort = opt.WebPort
	}
	if opt.TCPPort > 0 {
		cfg.TCPPort = opt.TCPPort
	}
	ident, err := identity.LoadOrCreate(paths.Identity)
	if err != nil {
		return nil, err
	}
	if err := config.Save(paths.Config, cfg); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(paths.LogFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewTextHandler(lf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{
		Paths: paths, Cfg: cfg, Ident: ident, Ctx: ctx, Stop: cancel,
		Start: time.Now(), Hostname: hostname(), OSName: "windows", OSVersion: osVersion(),
		IPs: localIPs(), log: logger, logFile: lf,
		sessions: map[string]*Session{}, nearby: map[string]*Peer{},
		seenChat: map[string]int64{}, files: []FileRecord{},
		running: map[string]*RunningGame{}, remoteGames: map[string]proto.GameInfo{},
		adminTokens: map[string]time.Time{}, attempts: map[string][]int64{},
		subs: map[chan Event]struct{}{}, tunnels: map[string]*Tunnel{},
		relayFor: map[string]bool{}, downloads: map[string]*DownloadJob{},
		localGameAdmin: cfg.GameAdminSelf,
	}
	a.active.Store("")
	a.loadRoutes()
	return a, nil
}

// LogNote külső (main) üzenetet ír a naplóba, hogy az indulás/leállás is
// nyomot hagyjon a pathforge.log fájlban.
func (a *App) LogNote(format string, args ...interface{}) {
	a.logf(format, args...)
}

func (a *App) logf(format string, args ...interface{}) {
	text := fmt.Sprintf(format, args...)
	a.log.Info(text)
	line := LogLine{TS: time.Now().Unix(), Text: text}
	a.mu.Lock()
	a.logBuf = append(a.logBuf, line)
	if len(a.logBuf) > 300 {
		a.logBuf = a.logBuf[len(a.logBuf)-300:]
	}
	a.mu.Unlock()
	a.Publish("log", "log", line)
}

func (a *App) Publish(kind, event string, data interface{}) {
	ev := Event{Type: kind, Event: event, Data: data, TS: time.Now().Unix()}
	a.mu.RLock()
	subs := make([]chan Event, 0, len(a.subs))
	for ch := range a.subs {
		subs = append(subs, ch)
	}
	a.mu.RUnlock()
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (a *App) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 256)
	a.mu.Lock()
	a.subs[ch] = struct{}{}
	a.mu.Unlock()
	unsub := func() {
		a.mu.Lock()
		if _, ok := a.subs[ch]; ok {
			delete(a.subs, ch)
			close(ch)
		}
		a.mu.Unlock()
	}
	return ch, unsub
}

func (a *App) setPublic(ip string, udpPort int, status string) {
	a.mu.Lock()
	a.publicIP = ip
	if udpPort > 0 {
		a.publicUDP = udpPort
	}
	a.stunStatus = status
	a.mu.Unlock()
	a.Publish("state", "network", nil)
}

func (a *App) saveConfig() {
	if err := config.Save(a.Paths.Config, a.SnapshotConfig()); err != nil {
		a.logf("config mentési hiba: %v", err)
	}
}

func (a *App) SnapshotConfig() *config.Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	c := *a.Cfg
	c.KnownPeers = map[string]string{}
	for k, v := range a.Cfg.KnownPeers {
		c.KnownPeers[k] = v
	}
	c.GameAdmins = map[string]bool{}
	for k, v := range a.Cfg.GameAdmins {
		c.GameAdmins[k] = v
	}
	c.Blocked = map[string]int64{}
	for k, v := range a.Cfg.Blocked {
		c.Blocked[k] = v
	}
	return &c
}

func (a *App) IsAdmin(token string) bool {
	if token == "" {
		return false
	}
	a.mu.RLock()
	exp, ok := a.adminTokens[token]
	a.mu.RUnlock()
	return ok && time.Now().Before(exp)
}

func (a *App) LocalGameAdmin() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.localGameAdmin || a.Cfg.GameAdminSelf
}

func (a *App) AdminKeyOK(key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	sum := sha256.Sum256([]byte(key))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(adminKeySHA256)) == 1
}

func (a *App) Close() {
	a.Stop()
	a.mu.Lock()
	sessions := make([]*Session, 0, len(a.sessions))
	for _, s := range a.sessions {
		sessions = append(sessions, s)
	}
	tunnels := make([]*Tunnel, 0, len(a.tunnels))
	for _, t := range a.tunnels {
		tunnels = append(tunnels, t)
	}
	running := make([]*RunningGame, 0, len(a.running))
	for _, g := range a.running {
		running = append(running, g)
	}
	d := a.discovery
	a.discovery = nil
	a.mu.Unlock()
	for _, s := range sessions {
		s.Close("leállítás")
	}
	for _, t := range tunnels {
		t.Close()
	}
	for _, g := range running {
		g.Stop()
	}
	if d != nil {
		d.Close()
	}
	a.saveRoutes()
	a.logFile.Close()
}

func (a *App) nextID() string {
	return fmt.Sprintf("%x-%x", time.Now().UnixNano(), a.seq.Add(1))
}

// ---------- helyi információk ----------

func hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "ismeretlen-gep"
	}
	return h
}

func localIPs() []string {
	var out []string
	seen := map[string]bool{}
	ifaces, err := netInterfaces()
	if err != nil {
		return []string{"127.0.0.1"}
	}
	for _, iface := range ifaces {
		if iface.Flags&netFlagUp == 0 || iface.Flags&netFlagLoopback != 0 {
			continue
		}
		for _, ip := range iface.IPv4 {
			if !seen[ip] {
				seen[ip] = true
				out = append(out, ip)
			}
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		out = append(out, "127.0.0.1")
	}
	return out
}

func (a *App) methods() []string {
	a.mu.RLock()
	st := a.discState
	a.mu.RUnlock()
	m := []string{"TCP/TLS"}
	if st.Broadcast || st.Multicast || st.IPv6 {
		m = append(m, "UDP broadcast")
	}
	if st.IPv6 {
		m = append(m, "IPv6 multicast")
	}
	if st.MDNS {
		m = append(m, "mDNS")
	}
	if st.Registry {
		m = append(m, "local registry")
	}
	if st.Passive {
		m = append(m, "passive DNS/netstat")
	}
	if st.STUN {
		m = append(m, "STUN")
	}
	if st.QUIC {
		m = append(m, "QUIC/443")
	}
	if st.HolePunch {
		m = append(m, "UDP hole punch")
	}
	return m
}

func (a *App) runningGameName() string {
	if v, ok := a.active.Load().(string); ok {
		return v
	}
	return ""
}

func (a *App) effectiveName() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.Cfg.Username == "" {
		return "Nevtelen"
	}
	return a.Cfg.Username
}

func (a *App) nameOrErr() (string, error) {
	a.mu.RLock()
	name := a.Cfg.Username
	a.mu.RUnlock()
	if name == "" {
		return "", errNoName
	}
	return name, nil
}

func (a *App) gameAdminFor(id string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Cfg.GameAdmins[id]
}

func (a *App) setSelfGameAdmin(v bool) {
	a.mu.Lock()
	a.localGameAdmin = v
	a.Cfg.GameAdminSelf = v
	a.mu.Unlock()
	a.saveConfig()
	a.Publish("state", "role", nil)
}

// Announcement a hálózatra küldött, friss és aláírt reklám.
func (a *App) Announcement() *proto.Announcement {
	a.mu.RLock()
	name := a.Cfg.Username
	room := a.Cfg.Room
	game := a.runningGameName()
	admin := a.localGameAdmin || a.Cfg.GameAdminSelf
	pub := a.publicIP
	pubUDP := a.publicUDP
	tcpPort := a.tcpPort
	quicPort := a.quicPort
	webPort := a.Cfg.WebPort
	a.mu.RUnlock()
	ann := &proto.Announcement{
		V: proto.ProtoVersion, Name: name, Hostname: a.Hostname,
		OS: a.OSName, OSVersion: a.OSVersion, Room: room, IPs: a.IPs,
		TCPPort: tcpPort, QUICPort: quicPort, WebPort: webPort,
		PublicIP: pub, PublicUDP: pubUDP, Game: game, GameAdmin: admin,
		Methods: a.methods(),
	}
	if err := ann.Sign(a.Ident); err != nil {
		a.logf("reklám aláírási hiba: %v", err)
		return nil
	}
	return ann
}

func (a *App) telemetry() proto.Telemetry {
	a.mu.RLock()
	name := a.Cfg.Username
	admin := a.localGameAdmin || a.Cfg.GameAdminSelf
	game := a.runningGameName()
	public := a.publicIP
	tcpPort := a.tcpPort
	relays := make([]string, 0, len(a.relayFor))
	for id, on := range a.relayFor {
		if on {
			relays = append(relays, id)
		}
	}
	a.mu.RUnlock()
	return proto.Telemetry{
		ID: a.Ident.ID, Name: name, Hostname: a.Hostname, OS: a.OSName,
		OSVersion: a.OSVersion, IPs: a.IPs, PublicIP: public,
		Game: game, GameAdmin: admin, Methods: a.methods(),
		UptimeSec: int64(time.Since(a.Start).Seconds()),
		SentBytes: a.bytesTx.Load(), RecvBytes: a.bytesRx.Load(),
		ConnPort: tcpPort, RelayFor: relays,
	}
}

// SetUsername beállítja és menti a jelszó nélküli felhasználónevet.
func (a *App) SetUsername(name string) error {
	n, err := config.ValidateName(name)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.Cfg.Username = n
	a.mu.Unlock()
	a.saveConfig()
	a.logf("felhasználónév beállítva: %s", n)
	a.Publish("state", "name", n)
	return nil
}

func cleanRemoteName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Nevtelen"
	}
	var b strings.Builder
	for _, r := range name {
		if r < 32 {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= 80 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "Nevtelen"
	}
	return out
}

func defaultName() string {
	u := os.Getenv("USERNAME")
	if u == "" {
		u = "Jatekos"
	}
	if n, err := config.ValidateName(u); err == nil {
		return n
	}
	return "Jatekos"
}

var errNoName = fmt.Errorf("elobb add meg a felhasznalonevet")

var _ = runtime.Version
