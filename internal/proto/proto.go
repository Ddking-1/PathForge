// Package proto a PathForge vezérlő- és felderítési üzeneteit definiálja.
package proto

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"pathforge/internal/identity"
)

const (
	Magic        = "PFDISC1"
	ProtoVersion = 2
)

// Announcement a LAN-on periodikusan küldött, aláírt peer-reklám.
type Announcement struct {
	V         int      `json:"v"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Hostname  string   `json:"hostname"`
	OS        string   `json:"os"`
	OSVersion string   `json:"os_version"`
	Room      string   `json:"room"`
	IPs       []string `json:"ips"`
	TCPPort   int      `json:"tcp_port"`
	UDPPort   int      `json:"udp_port"`
	QUICPort  int      `json:"quic_port"`
	WebPort   int      `json:"web_port"`
	PublicIP  string   `json:"public_ip,omitempty"`
	PublicUDP int      `json:"public_udp,omitempty"`
	Game      string   `json:"game,omitempty"`
	GameAdmin bool     `json:"game_admin"`
	Pub       string   `json:"pub"`
	XPub      string   `json:"x_pub"`
	Methods   []string `json:"methods,omitempty"`
	Nonce     string   `json:"nonce"`
	TS        int64    `json:"ts"`
	Sig       string   `json:"sig"`
}

func (a *Announcement) canonical() ([]byte, error) {
	type unsigned Announcement
	u := *a
	u.Sig = ""
	return json.Marshal((*unsigned)(&u))
}

// Sign aláírja a reklámot a helyi identitással.
func (a *Announcement) Sign(id *identity.Identity) error {
	if a.Nonce == "" {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		a.Nonce = hex.EncodeToString(b[:])
	}
	if a.TS == 0 {
		a.TS = time.Now().Unix()
	}
	a.ID = id.ID
	a.Pub = id.PubB64
	b, err := a.canonical()
	if err != nil {
		return err
	}
	a.Sig = hex.EncodeToString(id.Sign(b))
	return nil
}

// Verify ellenőrzi az aláírást, az azonosítót és az időbélyeget.
func (a *Announcement) Verify(now time.Time) error {
	if a.V != ProtoVersion {
		return errors.New("nem támogatott protokollverzió")
	}
	if len(a.Sig) > 256 {
		return errors.New("túl hosszú aláírás")
	}
	sig, err := hex.DecodeString(a.Sig)
	if err != nil {
		return errors.New("érvénytelen aláírás")
	}
	b, err := a.canonical()
	if err != nil {
		return err
	}
	gotID, err := identity.VerifyPub(a.Pub, b, sig)
	if err != nil {
		return err
	}
	if gotID != a.ID {
		return errors.New("az azonosító nem egyezik a kulccsal")
	}
	ts := time.Unix(a.TS, 0)
	if a.TS == 0 || ts.After(now.Add(10*time.Minute)) || ts.Before(now.Add(-30*time.Minute)) {
		return errors.New("lejárt vagy érvénytelen időbélyeg")
	}
	return nil
}

// Hello a muxolt vezérlőcsatorna első üzenete.
type Hello struct {
	V         int    `json:"v"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Hostname  string `json:"hostname"`
	OS        string `json:"os"`
	Version   string `json:"version"`
	SessionID string `json:"session_id"`
	Nonce     string `json:"nonce"`
	Pub       string `json:"pub"`
	Sig       string `json:"sig"`
}

// HelloMessage előkészíti a helyi hello üzenetet.
func HelloMessage(id *identity.Identity, name, hostname, osName, version string) (*Hello, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	sid, err := randomHex(12)
	if err != nil {
		return nil, err
	}
	return &Hello{
		V: ProtoVersion, ID: id.ID, Name: name, Hostname: hostname,
		OS: osName, Version: version, SessionID: sid,
		Nonce: hex.EncodeToString(nonce[:]), Pub: id.PubB64,
	}, nil
}

// IdentityBytes az aláírandó hello-tartalom.
func (h *Hello) IdentityBytes() []byte {
	return []byte("pathforge-hello-v1|" + h.ID + "|" + h.SessionID + "|" + h.Nonce + "|" + h.Name)
}

// Sign aláírja a hello-t.
func (h *Hello) Sign(id *identity.Identity) {
	h.Sig = hex.EncodeToString(id.Sign(h.IdentityBytes()))
}

// Verify ellenőrzi a hello identitását.
func (h *Hello) Verify() error {
	if h.V != ProtoVersion || h.ID == "" || h.SessionID == "" || h.Nonce == "" {
		return errors.New("érvénytelen hello")
	}
	sig, err := hex.DecodeString(h.Sig)
	if err != nil {
		return errors.New("érvénytelen hello-aláírás")
	}
	got, err := identity.VerifyPub(h.Pub, h.IdentityBytes(), sig)
	if err != nil {
		return err
	}
	if got != h.ID {
		return errors.New("hello azonosító-eltérés")
	}
	return nil
}

// Telemetry a kapcsolat állapotáról szóló rendszeres jelentés.
type Telemetry struct {
	ID         string   `json:"id,omitempty"`
	Name       string   `json:"name,omitempty"`
	Hostname   string   `json:"hostname,omitempty"`
	OS         string   `json:"os,omitempty"`
	OSVersion  string   `json:"os_version,omitempty"`
	IPs        []string `json:"ips,omitempty"`
	PublicIP   string   `json:"public_ip,omitempty"`
	ConnType   string   `json:"conn_type,omitempty"`
	ConnPort   int      `json:"conn_port,omitempty"`
	Game       string   `json:"game,omitempty"`
	GameAdmin  bool     `json:"game_admin"`
	Methods    []string `json:"methods,omitempty"`
	OpenPorts  []int    `json:"open_ports,omitempty"`
	UptimeSec  int64    `json:"uptime_sec"`
	SentBytes  int64    `json:"sent_bytes"`
	RecvBytes  int64    `json:"recv_bytes"`
	GameHosted string   `json:"game_hosted,omitempty"`
	RelayFor   []string `json:"relay_for,omitempty"`
}

type Ping struct {
	TS   int64 `json:"ts"`
	Pong bool  `json:"pong"`
}

type ChatMessage struct {
	ID     string `json:"id"`
	FromID string `json:"from_id"`
	From   string `json:"from"`
	Text   string `json:"text"`
	TS     int64  `json:"ts"`
	Hop    int    `json:"hop"`
}

type RoleUpdate struct {
	GameAdmin bool `json:"game_admin"`
}

type Kick struct {
	Reason string `json:"reason"`
}

type GameInfo struct {
	ID         string `json:"id"`
	GameKey    string `json:"game_key"`
	Name       string `json:"name"`
	HostID     string `json:"host_id"`
	HostName   string `json:"host_name"`
	Port       int    `json:"port"`
	Protocol   string `json:"protocol"`
	State      string `json:"state"`
	LocalPort  int    `json:"local_port,omitempty"`
	JoinAddr   string `json:"join_addr,omitempty"`
	StartedAt  int64  `json:"started_at"`
	StopReason string `json:"stop_reason,omitempty"`
	// Route: a használt hálózati út (Direkt LAN / Adaptív port / PathFind tunnel).
	Route string `json:"route,omitempty"`
	// Connect: a cím, amire a kliensnek csatlakoznia kell (127.0.0.1:port).
	Connect string `json:"connect,omitempty"`
}

type FileNotice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	From string `json:"from"`
}

// Route egy ismert vagy kipróbált elérési út.
type Route struct {
	PeerID   string  `json:"peer_id"`
	Name     string  `json:"name"`
	Protocol string  `json:"protocol"`
	Addr     string  `json:"addr"`
	Port     int     `json:"port"`
	RTTms    int64   `json:"rtt_ms"`
	Success  bool    `json:"success"`
	Via      string  `json:"via,omitempty"`
	LastSeen int64   `json:"last_seen"`
	Failures int     `json:"failures"`
	Score    float64 `json:"score"`
}

// PeerCard a mesh gossipban megosztott peer-leírás.
type PeerCard struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	IPs      []string `json:"ips"`
	TCPPort  int      `json:"tcp_port"`
	QUICPort int      `json:"quic_port"`
	PublicIP string   `json:"public_ip,omitempty"`
	Relay    string   `json:"relay,omitempty"`
	LastSeen int64    `json:"last_seen"`
}

type Gossip struct {
	Peers []PeerCard `json:"peers"`
}

type RelayRequest struct {
	TargetID string `json:"target_id"`
	Addr     string `json:"addr"`
	Port     int    `json:"port"`
	Proto    string `json:"proto"`
}

// Envelope a vezérlőcsatorna egyetlen JSON-sorba csomagolt üzenete.
type Envelope struct {
	Type      string       `json:"type"`
	TS        int64        `json:"ts,omitempty"`
	Hello     *Hello       `json:"hello,omitempty"`
	Telemetry *Telemetry   `json:"telemetry,omitempty"`
	Ping      *Ping        `json:"ping,omitempty"`
	Chat      *ChatMessage `json:"chat,omitempty"`
	Role      *RoleUpdate  `json:"role,omitempty"`
	Kick      *Kick        `json:"kick,omitempty"`
	Game      *GameInfo    `json:"game,omitempty"`
	File      *FileNotice  `json:"file,omitempty"`
	Gossip    *Gossip      `json:"gossip,omitempty"`
}

// StreamHeader a muxolt adatcsatornák első JSON-sora.
type StreamHeader struct {
	Type     string        `json:"type"`
	Port     int           `json:"port,omitempty"`
	ID       string        `json:"id,omitempty"`
	Name     string        `json:"name,omitempty"`
	Size     int64         `json:"size,omitempty"`
	From     string        `json:"from,omitempty"`
	TargetID string        `json:"target_id,omitempty"`
	Addr     string        `json:"addr,omitempty"`
	Proto    string        `json:"proto,omitempty"`
	Relay    *RelayRequest `json:"relay,omitempty"`
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
