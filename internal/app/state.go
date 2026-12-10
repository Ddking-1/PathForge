package app

import (
	"sort"
	"time"

	"pathforge/internal/config"
	"pathforge/internal/discovery"
	"pathforge/internal/firewall"
	"pathforge/internal/proto"
)

// RunningGameView a helyi játék megjelenítési modellje.
type RunningGameView struct {
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	State     string   `json:"state"`
	Port      int      `json:"port"`
	LocalPort int      `json:"local_port"`
	Protocol  string   `json:"protocol"`
	PID       int      `json:"pid"`
	HostID    string   `json:"host_id"`
	HostName  string   `json:"host_name"`
	JoinAddr  string   `json:"join_addr"`
	StartedAt int64    `json:"started_at"`
	SaveDir   string   `json:"save_dir"`
	Exe       string   `json:"exe"`
	Args      []string `json:"args"`
	// Route: a jelenleg használt hálózati út (Direkt LAN / Adaptív port / PathFind tunnel).
	Route     string `json:"route,omitempty"`
	RouteNote string `json:"route_note,omitempty"`
	Connect   string `json:"connect,omitempty"`
	ServerPID int    `json:"server_pid,omitempty"`
	ServerLog bool   `json:"server_log"`
	LogPath   string `json:"log_path,omitempty"`
	Dedicated bool   `json:"dedicated"`
	// FirewallOK: a bejövő forgalom engedélyezett-e (ha nem, a LAN-játékosok
	// első indításkor egyszeri Windows tűzfal-engedélyt láthatnak).
	FirewallOK bool `json:"firewall_ok"`
}

// PeerView az admin és a főoldal számára megjelenített telemetria.
type PeerView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Hostname  string   `json:"hostname"`
	OS        string   `json:"os"`
	OSVersion string   `json:"os_version"`
	IPs       []string `json:"ips"`
	PublicIP  string   `json:"public_ip"`
	Addr      string   `json:"addr"`
	// SrcAddr a peer valódi (külső) forrás-címe, amelyre a NAT-áttörő
	// lyukasztás irányul. Akkor hasznos, ha a hirdetett cím elavult.
	SrcAddr   string   `json:"src_addr"`
	TCPPort   int      `json:"tcp_port"`
	QUICPort  int      `json:"quic_port"`
	WebPort   int      `json:"web_port"`
	Game      string   `json:"game"`
	GameAdmin bool     `json:"game_admin"`
	RTTms     int64    `json:"rtt_ms"`
	Connected bool     `json:"connected"`
	ConnType  string   `json:"conn_type"`
	Methods   []string `json:"methods"`
	OpenPorts []int    `json:"open_ports"`
	Via       string   `json:"via"`
	RelayFor  []string `json:"relay_for"`
	SentBytes int64    `json:"sent_bytes"`
	RecvBytes int64    `json:"recv_bytes"`
	UptimeSec int64    `json:"uptime_sec"`
	LastSeen  int64    `json:"last_seen"`
	FirstSeen int64    `json:"first_seen"`
}

// HintView egy felderítési vagy kézi tipp.
type HintView struct {
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	Name   string `json:"name"`
	Source string `json:"source"`
	TS     int64  `json:"ts"`
}

// BlockedView egy ideiglenesen kitiltott peer.
type BlockedView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Until   int64  `json:"until"`
	Seconds int64  `json:"seconds"`
}

// StateView a webes felület teljes állapotképe.
type StateView struct {
	Version      string              `json:"version"`
	Name         string              `json:"name"`
	Hostname     string              `json:"hostname"`
	OS           string              `json:"os"`
	OSVersion    string              `json:"os_version"`
	IPs          []string            `json:"ips"`
	PublicIP     string              `json:"public_ip"`
	PublicUDP    int                 `json:"public_udp"`
	STUNStatus   string              `json:"stun_status"`
	TCPPort      int                 `json:"tcp_port"`
	QUICPort     int                 `json:"quic_port"`
	WebPort      int                 `json:"web_port"`
	Room         string              `json:"room"`
	UptimeSec    int64               `json:"uptime_sec"`
	GameAdmin    bool                `json:"game_admin"`
	IsAdmin      bool                `json:"is_admin"`
	AdminTTL     int64               `json:"admin_ttl"`
	Methods      []string            `json:"methods"`
	Discovery    discovery.Status    `json:"discovery"`
	Peers        []PeerView          `json:"peers"`
	Chat         []proto.ChatMessage `json:"chat"`
	Games        []GameView          `json:"games"`
	Running      []RunningGameView   `json:"running"`
	Remotes      []proto.GameInfo    `json:"remote_games"`
	Files        []FileRecord        `json:"files"`
	Downloads    []DownloadJob       `json:"downloads"`
	Hints        []HintView          `json:"hints"`
	Routes       []proto.Route       `json:"routes"`
	Blocked      []BlockedView       `json:"blocked,omitempty"`
	DownloadsDir string              `json:"downloads_dir"`
	SavesDir     string              `json:"saves_dir"`
	GamesDir     string              `json:"games_dir"`
	Logs         []LogLine           `json:"logs"`
	Warning      string              `json:"warning"`
	ListenOn     bool                `json:"listen_on"`
	ListenNote   string              `json:"listen_note"`
	NetMode      string              `json:"net_mode"`
	UDPOnly      bool                `json:"udp_only"`
	Firewall     string              `json:"firewall"`
	FirewallText string              `json:"firewall_text"`
}

// Snapshot összeállítja a webes állapotképet az adott admin tokennel.
func (a *App) Snapshot(token string) StateView {
	a.mu.RLock()
	name := a.Cfg.Username
	room := a.Cfg.Room
	webPort := a.Cfg.WebPort
	publicIP := a.publicIP
	publicUDP := a.publicUDP
	stunStatus := a.stunStatus
	tcpPort := a.tcpPort
	quicPort := a.quicPort
	disc := a.discState
	localAdmin := a.localGameAdmin || a.Cfg.GameAdminSelf
	chat := append([]proto.ChatMessage(nil), a.chat...)
	if len(chat) > 200 {
		chat = chat[len(chat)-200:]
	}
	files := append([]FileRecord(nil), a.files...)
	if len(files) > 40 {
		files = files[len(files)-40:]
	}
	hints := make([]HintView, 0, len(a.hints))
	for _, h := range a.hints {
		hints = append(hints, HintView{IP: h.IP, Port: h.Port, Name: h.Name, Source: h.Source, TS: h.TS})
	}
	routes := append([]proto.Route(nil), a.routes...)
	relayFor := map[string]bool{}
	for id, on := range a.relayFor {
		relayFor[id] = on
	}
	logs := append([]LogLine(nil), a.logBuf...)
	if len(logs) > 120 {
		logs = logs[len(logs)-120:]
	}
	var peerViews []PeerView
	for _, p := range a.nearby {
		pv := PeerView{
			ID: p.ID, Name: p.Name, Hostname: p.Hostname, OS: p.OS, OSVersion: p.OSVersion,
			IPs: append([]string(nil), p.IPs...), PublicIP: p.PublicIP, Addr: p.Addr,
			SrcAddr: p.SrcAddr,
			TCPPort: p.TCPPort, QUICPort: p.QUICPort, WebPort: p.WebPort,
			Game: p.Game, GameAdmin: p.GameAdmin || a.Cfg.GameAdmins[p.ID],
			RTTms: p.RTTms, Connected: a.sessions[p.ID] != nil,
			Methods: append([]string(nil), p.Methods...), OpenPorts: append([]int(nil), p.OpenPorts...),
			Via: p.Via, RelayFor: append([]string(nil), p.RelayFor...),
			SentBytes: p.Telemetry.SentBytes, RecvBytes: p.Telemetry.RecvBytes,
			UptimeSec: p.Telemetry.UptimeSec,
			LastSeen:  p.LastSeen.Unix(), FirstSeen: p.FirstSeen.Unix(),
		}
		if p.LastSeen.IsZero() {
			pv.LastSeen = 0
		}
		if s := a.sessions[p.ID]; s != nil {
			pv.ConnType = s.conn.Kind
		} else if relayFor[p.ID] {
			pv.ConnType = "relay (aktív)"
		}
		peerViews = append(peerViews, pv)
	}
	sort.Slice(peerViews, func(i, j int) bool {
		if peerViews[i].Connected != peerViews[j].Connected {
			return peerViews[i].Connected
		}
		return peerViews[i].Name < peerViews[j].Name
	})
	var running []RunningGameView
	for _, g := range a.running {
		running = append(running, g.View())
	}
	sort.Slice(running, func(i, j int) bool { return running[i].Key < running[j].Key })
	var remotes []proto.GameInfo
	for _, g := range a.remoteGames {
		remotes = append(remotes, g)
	}
	sort.Slice(remotes, func(i, j int) bool { return remotes[i].Name < remotes[j].Name })
	var downloads []DownloadJob
	for _, j := range a.downloads {
		downloads = append(downloads, *j)
	}
	sort.Slice(downloads, func(i, j int) bool { return downloads[i].Name < downloads[j].Name })
	blocked := make([]BlockedView, 0, len(a.Cfg.Blocked))
	now := time.Now()
	for id, until := range a.Cfg.Blocked {
		if until <= now.Unix() {
			continue
		}
		blocked = append(blocked, BlockedView{ID: id, Name: a.PeerNameLocked(id), Until: until, Seconds: until - now.Unix()})
	}
	sort.Slice(blocked, func(i, j int) bool { return blocked[i].Until < blocked[j].Until })
	isAdmin := false
	ttl := int64(0)
	if exp, ok := a.adminTokens[token]; ok && now.Before(exp) {
		isAdmin = true
		ttl = int64(exp.Sub(now).Seconds())
	}
	a.mu.RUnlock()

	sort.Slice(routes, func(i, j int) bool { return routes[i].Score > routes[j].Score })
	if len(routes) > 40 {
		routes = routes[:40]
	}
	listenMode, listenNote, fw := a.ListenInfo()
	listenOn := listenMode != NetOff
	sv := StateView{
		Version: config.Version, Name: name, Hostname: a.Hostname, OS: a.OSName, OSVersion: a.OSVersion,
		IPs: append([]string(nil), a.IPs...), PublicIP: publicIP, PublicUDP: publicUDP, STUNStatus: stunStatus,
		TCPPort: tcpPort, QUICPort: quicPort, WebPort: webPort, Room: room,
		UptimeSec: int64(time.Since(a.Start).Seconds()), GameAdmin: localAdmin, IsAdmin: isAdmin,
		AdminTTL: ttl, Methods: a.methods(), Discovery: disc, Peers: peerViews, Chat: chat,
		Games: a.GameViews(), Running: running, Remotes: remotes, Files: files, Downloads: downloads,
		Hints: hints, Routes: routes, Blocked: blocked,
		DownloadsDir: a.Paths.Downloads, SavesDir: a.Paths.SavesRoot, GamesDir: a.Paths.GamesDir,
		Logs:         logs,
		Warning:      "AI-val készült szoftver – LAN-on, saját felelősségre használd.",
		ListenOn:     listenOn,
		ListenNote:   listenNote,
		NetMode:      listenMode,
		UDPOnly:      listenMode == NetUDP,
		Firewall:     fw,
		FirewallText: firewall.Describe(firewall.Status(fw)),
	}
	// A nil slice a JSON-ban null lenne, a felület viszont .length-et olvas rajta.
	if sv.IPs == nil {
		sv.IPs = []string{}
	}
	if sv.Methods == nil {
		sv.Methods = []string{}
	}
	if sv.Peers == nil {
		sv.Peers = []PeerView{}
	}
	if sv.Chat == nil {
		sv.Chat = []proto.ChatMessage{}
	}
	if sv.Games == nil {
		sv.Games = []GameView{}
	}
	if sv.Running == nil {
		sv.Running = []RunningGameView{}
	}
	if sv.Remotes == nil {
		sv.Remotes = []proto.GameInfo{}
	}
	if sv.Files == nil {
		sv.Files = []FileRecord{}
	}
	if sv.Downloads == nil {
		sv.Downloads = []DownloadJob{}
	}
	if sv.Hints == nil {
		sv.Hints = []HintView{}
	}
	if sv.Routes == nil {
		sv.Routes = []proto.Route{}
	}
	if sv.Blocked == nil {
		sv.Blocked = []BlockedView{}
	}
	if sv.Logs == nil {
		sv.Logs = []LogLine{}
	}
	return sv
}

// PeerNameLocked a már megszerzett zár mellett olvasható névfeloldás.
func (a *App) PeerNameLocked(id string) string {
	if p := a.nearby[id]; p != nil && p.Name != "" {
		return p.Name
	}
	return id
}
