// Package discovery több csatornán keresi a LAN-on futó PathForge példányokat.
package discovery

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pathforge/internal/identity"
	"pathforge/internal/proto"
)

const (
	DiscoveryPort = 47777
	MDNSPort      = 5353
	registryTTL   = 20 * time.Second
	MaxPacket     = 32 * 1024
	// punchMagic a lyukasztó (NAT-áttörő) csomag előtagja.
	punchMagic = "PFPUNCH3|"
)

var (
	mdnsGroup = [4]byte{224, 0, 0, 251}
	ssdpGroup = [4]byte{239, 255, 255, 250}
	llmnr4    = [4]byte{224, 0, 0, 252}
	pfGroup   = [4]byte{239, 255, 77, 78}
)

// Status a felderítési csatornák állapota.
type Status struct {
	Running   bool  `json:"running"`
	Broadcast bool  `json:"broadcast"`
	Multicast bool  `json:"multicast4"`
	IPv6      bool  `json:"multicast6"`
	MDNS      bool  `json:"mdns"`
	Registry  bool  `json:"registry"`
	Passive   bool  `json:"passive"`
	STUN      bool  `json:"stun"`
	QUIC      bool  `json:"quic"`
	HolePunch bool  `json:"hole_punch"`
	LastSend  int64 `json:"last_send"`
	LastRecv  int64 `json:"last_recv"`
	PeersSeen int   `json:"peers_seen"`
	// Sweeps a lefutott unicast alhálózat-kopogtatások száma.
	Sweeps int `json:"sweeps"`
	// SweepTargets az utolsó körben megcímzett gazdagépek száma.
	SweepTargets int `json:"sweep_targets"`
	// Rejected a kriptográfiailag érvénytelen (hamisított) hirdetések száma.
	Rejected int `json:"rejected"`
	// RateLimited a forrás-IP szintű korlát miatt eldobott csomagok száma.
	RateLimited int      `json:"rate_limited"`
	Errors      []string `json:"errors,omitempty"`
}

// MDNSPeer az mDNS válaszból kinyert peer.
type MDNSPeer struct {
	ID       string
	Name     string
	IP       string
	TCPPort  int
	QUICPort int
	WebPort  int
}

// Hint egy passzív vagy kézi nyom.
type Hint struct {
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	Name   string `json:"name"`
	Source string `json:"source"`
	TS     int64  `json:"ts"`
}

type Options struct {
	Identity *identity.Identity
	Room     string
	Port     int
	Get      func() *proto.Announcement
	// OnPeer a hálózaton látott példány. A srcIP/srcPort a csomag valódi
	// forrás-címét adja: ezen a porton a peer már kifelé kommunikált, ezért
	// ide visszaküldött csomag a tűzfalon is átjut (állapotkövetés).
	OnPeer func(ann *proto.Announcement, srcIP string, srcPort int, method string)
	// OnPunch a peer lyukasztó csomagja: a feladó valódi (külső) IP-je és
	// forrás-portja, valamint a QUIC portja. Erre a címre visszalyukasztva
	// a NAT/tűzfal beengedi a QUIC kapcsolatot, admin jog nélkül.
	OnPunch func(id, ip string, srcPort, quicPort int)
	OnMDNS  func(p MDNSPeer)
	OnHint  func(h Hint)
	Log     *slog.Logger
}

type Discovery struct {
	opts Options
	mu   sync.Mutex
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	conn4 *net.UDPConn
	conn6 *net.UDPConn
	mdns  *net.UDPConn
	extra []*net.UDPConn

	regDir  string
	regFile string

	status Status
	hints  []Hint

	// sweepExtra a peer-ek alapján felvett további célpontok (más alhálózatok).
	sweepExtra map[string]bool
	// sweepNow azonnali kopogtatást kér (új peer-cím érkezett).
	sweepNow chan struct{}
	// rate a forrás-IP szintű csomagkorlát számlálója.
	rate map[string]*rateBucket
}

// rateBucket egy forrás-IP csomagszámlálója (másodperces ablak).
type rateBucket struct {
	sec int64
	n   int
}

func New(opts Options) *Discovery {
	if opts.Port == 0 {
		opts.Port = DiscoveryPort
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	regDir := filepath.Join(os.TempDir(), "PathForge_LAN", "peers")
	_ = os.MkdirAll(regDir, 0o755)
	return &Discovery{
		opts:       opts,
		regDir:     regDir,
		regFile:    filepath.Join(regDir, opts.Identity.ID+".json"),
		sweepExtra: map[string]bool{},
		rate:       map[string]*rateBucket{},
		sweepNow:   make(chan struct{}, 1),
	}
}

// AddTarget felvesz egy további unicast célpontot a kopogtatáshoz. Az app a
// megismert peer-ek címeit adja át, így a szomszédos alhálózatok is
// bekerülnek a keresésbe anélkül, hogy azokra broadcast menne.
func (d *Discovery) AddTarget(ip string) {
	ip = strings.TrimSpace(ip)
	if ip == "" || net.ParseIP(ip) == nil {
		return
	}
	d.mu.Lock()
	if d.sweepExtra == nil {
		d.sweepExtra = map[string]bool{}
	}
	if len(d.sweepExtra) < 1024 {
		if !d.sweepExtra[ip] {
			d.sweepExtra[ip] = true
			select {
			case d.sweepNow <- struct{}{}:
			default:
			}
		}
	}
	d.mu.Unlock()
}

func (d *Discovery) Status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.status
	s.Errors = append([]string(nil), d.status.Errors...)
	return s
}

func (d *Discovery) Hints() []Hint {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Hint(nil), d.hints...)
}

func (d *Discovery) setStatus(fn func(*Status)) {
	d.mu.Lock()
	fn(&d.status)
	d.mu.Unlock()
}

func (d *Discovery) errln(err error) {
	if err == nil {
		return
	}
	d.mu.Lock()
	d.status.Errors = append(d.status.Errors, err.Error())
	if len(d.status.Errors) > 6 {
		d.status.Errors = d.status.Errors[len(d.status.Errors)-6:]
	}
	d.mu.Unlock()
}

func (d *Discovery) Start(parent context.Context) error {
	d.mu.Lock()
	if d.stop != nil {
		d.mu.Unlock()
		return errors.New("a felderítés már fut")
	}
	ctx, cancel := context.WithCancel(parent)
	d.ctx = ctx
	d.stop = cancel
	d.mu.Unlock()

	if c4, err := listenReuse4(d.opts.Port); err == nil {
		d.mu.Lock()
		d.conn4 = c4
		d.mu.Unlock()
		d.setStatus(func(s *Status) { s.Broadcast = true; s.Multicast = true })
		d.wg.Add(1)
		go d.readLoop(c4, "UDP broadcast")
	} else {
		d.errln(fmt.Errorf("IPv4 felderítő socket: %w", err))
	}
	if c6, err := listenReuse6(d.opts.Port); err == nil {
		d.mu.Lock()
		d.conn6 = c6
		d.mu.Unlock()
		d.setStatus(func(s *Status) { s.IPv6 = true })
		d.wg.Add(1)
		go d.readLoop(c6, "IPv6 multicast")
	}
	if m, err := listenReuse4(MDNSPort); err == nil {
		if err := join4(m, mdnsGroup); err != nil {
			d.errln(err)
		}
		d.mu.Lock()
		d.mdns = m
		d.mu.Unlock()
		d.setStatus(func(s *Status) { s.MDNS = true })
		d.wg.Add(1)
		go d.mdnsLoop(m)
	}
	if c, err := listenReuse4(5355); err == nil {
		_ = join4(c, llmnr4)
		d.addExtra(c)
		d.wg.Add(1)
		go d.sniffLoop(c, "LLMNR")
	}
	if c, err := listenReuse4(1900); err == nil {
		_ = join4(c, ssdpGroup)
		d.addExtra(c)
		d.wg.Add(1)
		go d.sniffLoop(c, "SSDP")
	}
	if c, err := listenReuse4(137); err == nil {
		d.addExtra(c)
		d.wg.Add(1)
		go d.sniffLoop(c, "NBNS")
	}
	d.setStatus(func(s *Status) { s.Running = true; s.Registry = true; s.Passive = true })
	d.wg.Add(1)
	go d.loop()
	d.wg.Add(1)
	go d.sweepLoop()
	d.wg.Add(1)
	go d.passiveScan()
	return nil
}

func (d *Discovery) addExtra(c *net.UDPConn) {
	d.mu.Lock()
	d.extra = append(d.extra, c)
	d.mu.Unlock()
}

func (d *Discovery) logf(f string, args ...interface{}) {
	d.opts.Log.Info(fmt.Sprintf(f, args...))
}

func (d *Discovery) Close() {
	d.mu.Lock()
	cancel := d.stop
	d.stop = nil
	socks := []*net.UDPConn{d.conn4, d.conn6, d.mdns}
	socks = append(socks, d.extra...)
	d.conn4, d.conn6, d.mdns, d.extra = nil, nil, nil, nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	for _, c := range socks {
		if c != nil {
			_ = c.Close()
		}
	}
	d.wg.Wait()
	_ = os.Remove(d.regFile)
	d.setStatus(func(s *Status) {
		s.Running = false
		s.Broadcast = false
		s.Multicast = false
		s.IPv6 = false
		s.MDNS = false
		s.Passive = false
	})
}

func (d *Discovery) Restart(parent context.Context) error {
	d.Close()
	return d.Start(parent)
}

func (d *Discovery) loop() {
	defer d.wg.Done()
	announce := time.NewTicker(3 * time.Second)
	reg := time.NewTicker(2 * time.Second)
	mdnsTick := time.NewTicker(10 * time.Second)
	prune := time.NewTicker(45 * time.Second)
	keep := time.NewTicker(15 * time.Second)
	defer announce.Stop()
	defer reg.Stop()
	defer mdnsTick.Stop()
	defer prune.Stop()
	defer keep.Stop()
	d.announce()
	d.writeRegistry()
	d.sendMDNSResponse()
	d.sendMDNSQuery()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-announce.C:
			d.announce()
		case <-reg.C:
			d.writeRegistry()
			d.readRegistry()
		case <-mdnsTick.C:
			d.sendMDNSQuery()
			d.sendMDNSResponse()
		case <-keep.C:
			d.saveHintIndex()
		case <-prune.C:
			d.pruneRegistry()
		}
	}
}

// sweepLoop a helyi alhálózatok minden címére közvetlen (unicast) hirdetést
// küld. A broadcast a routeren nem megy át, a unicast viszont igen, így a
// másik alhálózaton/VLAN-ban lévő példány is megtalálható. Csak kimenő
// forgalom, ezért a Windows tűzfal nem kér engedélyt hozzá.
func (d *Discovery) sweepLoop() {
	defer d.wg.Done()
	// Az első körök sűrűn (gyors kapcsolat), majd ritkulva, végül 20 mp-enként.
	delays := []time.Duration{0, 1500 * time.Millisecond, 4 * time.Second, 8 * time.Second}
	for _, dl := range delays {
		if dl > 0 {
			select {
			case <-d.ctx.Done():
				return
			case <-time.After(dl):
			}
		}
		d.sweep()
	}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-t.C:
			d.sweep()
		case <-d.sweepNow:
			d.sweep()
		}
	}
}

// sweep egy kör unicast hirdetés a helyi hálózatokra.
// sweep egy kör unicast hirdetés a helyi hálózatokra és a felvett célpontokra.
func (d *Discovery) sweep() {
	ann := d.current()
	if ann == nil {
		return
	}
	payload, err := json.Marshal(ann)
	if err != nil {
		return
	}
	packet := append([]byte(proto.Magic), payload...)
	punch := d.punchPacket(ann)
	d.mu.Lock()
	c4 := d.conn4
	extra := make([]net.IP, 0, len(d.sweepExtra))
	for ip := range d.sweepExtra {
		if v := net.ParseIP(ip); v != nil && v.To4() != nil {
			extra = append(extra, v.To4())
		}
	}
	d.mu.Unlock()
	if c4 == nil {
		return
	}
	// Duplikátumok kiszűrése: ugyanarra a címre ne menjen kétszer a csomag.
	all := append(sweepTargets(), extra...)
	uniq := make([]net.IP, 0, len(all))
	seen := make(map[string]bool, len(all))
	for _, ip := range all {
		s := ip.String()
		if seen[s] {
			continue
		}
		seen[s] = true
		uniq = append(uniq, ip)
	}
	targets := uniq
	for i, ip := range targets {
		_, _ = c4.WriteToUDP(packet, &net.UDPAddr{IP: ip, Port: d.opts.Port})
		if punch != nil {
			_, _ = c4.WriteToUDP(punch, &net.UDPAddr{IP: ip, Port: d.opts.Port})
		}
		// Kis ütemezés: ne egyszerre menjen ki néhány száz csomag.
		if i%32 == 31 {
			select {
			case <-d.ctx.Done():
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}
	d.setStatus(func(s *Status) {
		s.LastSend = time.Now().Unix()
		s.Sweeps++
		s.SweepTargets = len(targets)
	})
}

// sweepTargets a helyi IPv4 alhálózatok gazdagépeit adja vissza (max /24,
// legfeljebb 2 interfész), kihagyva a saját címeket és a hálózati/broadcast
// címet. A cél az, hogy a router mögötti szomszédos alhálózatok is elérhetők
// legyenek broadcast nélkül.
// ours24 a megadott cím /24-es hálózatának első oktettjeit adja vissza.
func ours24(b []byte) []byte {
	return []byte{b[0], b[1], b[2], 0}
}

func sweepTargets() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	self := map[string]bool{}
	var prefixes []*net.IPNet
	for _, iface := range ifaces {
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ip, ipnet, err := net.ParseCIDR(a.String())
			if err != nil || ip.To4() == nil {
				continue
			}
			self[ip.String()] = true
			if iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			prefixes = append(prefixes, ipnet)
		}
	}
	if len(prefixes) > 2 {
		prefixes = prefixes[:2]
	}
	seen := map[string]bool{}
	var out []net.IP
	for _, ipnet := range prefixes {
		base := ipnet.IP.To4()
		if base == nil {
			continue
		}
		ones, bits := ipnet.Mask.Size()
		if bits != 32 {
			continue
		}
		// A saját /24-en belül kopogtatunk. Ha a hálózat szélesebb (pl. /20),
		// akkor is csak a saját /24-et járjuk be, hogy ne menjen több ezer csomag.
		if ones < 24 {
			base = ours24(base)
			ipnet = &net.IPNet{IP: base, Mask: net.CIDRMask(24, 32)}
			ones = 24
		}
		size := 1 << uint(32-ones)
		if size > 512 {
			size = 512
		}
		network := binary.BigEndian.Uint32(base) & binary.BigEndian.Uint32(ipnet.Mask)
		for i := 1; i < size-1; i++ {
			v := network + uint32(i)
			b := make(net.IP, 4)
			binary.BigEndian.PutUint32(b, v)
			s := b.String()
			if self[s] || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, b)
		}
	}
	return out
}

func (d *Discovery) current() *proto.Announcement {
	if d.opts.Get == nil {
		return nil
	}
	return d.opts.Get()
}

func (d *Discovery) announce() {
	ann := d.current()
	if ann == nil {
		return
	}
	payload, err := json.Marshal(ann)
	if err != nil {
		return
	}
	packet := append([]byte(proto.Magic), payload...)
	d.mu.Lock()
	c4, c6 := d.conn4, d.conn6
	d.mu.Unlock()
	if c4 != nil {
		_, _ = c4.WriteToUDP(packet, &net.UDPAddr{IP: net.IPv4bcast, Port: d.opts.Port})
		_, _ = c4.WriteToUDP(packet, &net.UDPAddr{IP: net.IP(pfGroup[:]), Port: d.opts.Port})
		for _, b := range interfaceBroadcasts() {
			_, _ = c4.WriteToUDP(packet, &net.UDPAddr{IP: b, Port: d.opts.Port})
		}
	}
	if c6 != nil {
		for _, zone := range ipv6Zones() {
			_, _ = c6.WriteToUDP(packet, &net.UDPAddr{IP: net.ParseIP("ff02::1"), Port: d.opts.Port, Zone: zone})
		}
	}
	if punch := d.punchPacket(ann); punch != nil {
		if c4 != nil {
			_, _ = c4.WriteToUDP(punch, &net.UDPAddr{IP: net.IPv4bcast, Port: d.opts.Port})
			for _, b := range interfaceBroadcasts() {
				_, _ = c4.WriteToUDP(punch, &net.UDPAddr{IP: b, Port: d.opts.Port})
			}
		}
		if c6 != nil {
			for _, zone := range ipv6Zones() {
				_, _ = c6.WriteToUDP(punch, &net.UDPAddr{IP: net.ParseIP("ff02::1"), Port: d.opts.Port, Zone: zone})
			}
		}
	}
	d.setStatus(func(s *Status) { s.LastSend = time.Now().Unix() })
}

// punchPacket a NAT-áttörő csomag: a saját azonosító és a QUIC port.
// A fogadó ebből megtudja a feladó valódi (külső) címét.
func (d *Discovery) punchPacket(ann *proto.Announcement) []byte {
	if ann == nil {
		return nil
	}
	body, err := json.Marshal(map[string]interface{}{"id": ann.ID, "quic": ann.QUICPort})
	if err != nil {
		return nil
	}
	return append([]byte(punchMagic), body...)
}

func (d *Discovery) readLoop(conn *net.UDPConn, method string) {
	defer d.wg.Done()
	buf := make([]byte, MaxPacket)
	for {
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-d.ctx.Done():
				return
			default:
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		d.setStatus(func(s *Status) { s.LastRecv = time.Now().Unix() })
		d.handlePacket(buf[:n], src, method)
	}
}

// allow forrás-IP szintű csomagkorlát: egy IP-től másodpercenként legfeljebb
// 512 csomagot fogadunk el. Ez megvédi a felderítést egy elárasztásos
// (flood) próbálkozástól, és nem zavarja a normál működést.
func (d *Discovery) allow(src *net.UDPAddr) bool {
	if src == nil {
		return true
	}
	key := src.IP.String()
	now := time.Now().Unix()
	d.mu.Lock()
	if d.rate == nil {
		d.rate = map[string]*rateBucket{}
	}
	b := d.rate[key]
	if b == nil || b.sec != now {
		if len(d.rate) > 512 {
			for k, v := range d.rate {
				if v.sec != now {
					delete(d.rate, k)
				}
			}
		}
		b = &rateBucket{sec: now}
		d.rate[key] = b
	}
	b.n++
	over := b.n > 512
	if over {
		d.status.RateLimited++
	}
	d.mu.Unlock()
	return !over
}

func (d *Discovery) handlePacket(b []byte, src *net.UDPAddr, method string) {
	if len(b) > MaxPacket {
		return
	}
	if !d.allow(src) {
		return
	}
	// Lyukasztó csomag: nem hirdetés, csak a feladó valódi címét tanuljuk meg.
	if bytes.HasPrefix(b, []byte(punchMagic)) {
		var p struct {
			ID   string `json:"id"`
			QUIC int    `json:"quic"`
		}
		if json.Unmarshal(b[len(punchMagic):], &p) != nil {
			return
		}
		if p.ID == "" || p.ID == d.opts.Identity.ID || src == nil {
			return
		}
		if d.opts.OnPunch != nil {
			d.opts.OnPunch(p.ID, src.IP.String(), src.Port, p.QUIC)
		}
		return
	}
	if len(b) < len(proto.Magic)+2 || !bytes.HasPrefix(b, []byte(proto.Magic)) {
		return
	}
	var ann proto.Announcement
	if err := json.Unmarshal(b[len(proto.Magic):], &ann); err != nil {
		return
	}
	if err := ann.Verify(time.Now()); err != nil {
		// Hamisított vagy lejárt hirdetés: nem fogadjuk el, de számoljuk,
		// hogy a jelentésben látszódjon az ilyen próbálkozás.
		d.setStatus(func(s *Status) { s.Rejected++ })
		return
	}
	if ann.ID == d.opts.Identity.ID {
		return
	}
	if d.opts.Room != "" && ann.Room != "" && ann.Room != d.opts.Room {
		return
	}
	ip := ""
	srcPort := 0
	if src != nil {
		ip = src.IP.String()
		srcPort = src.Port
	}
	d.mu.Lock()
	d.status.PeersSeen++
	d.mu.Unlock()
	if d.opts.OnPeer != nil {
		d.opts.OnPeer(&ann, ip, srcPort, method)
	}
}

func ipv6Zones() []string {
	var zones []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ip, _, err := net.ParseCIDR(a.String())
			if err == nil && ip.To4() == nil && ip.IsLinkLocalUnicast() {
				zones = append(zones, iface.Name)
				break
			}
		}
	}
	return zones
}

func interfaceBroadcasts() []net.IP {
	var out []net.IP
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ip, ipnet, err := net.ParseCIDR(a.String())
			if err != nil || ip.To4() == nil {
				continue
			}
			v4 := ip.To4()
			mask := ipnet.Mask
			if len(mask) == 16 {
				mask = mask[12:]
			}
			if len(mask) != 4 {
				continue
			}
			b := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				b[i] = v4[i] | ^mask[i]
			}
			if !b.Equal(net.IPv4bcast) {
				out = append(out, b)
			}
		}
	}
	return out
}

// ---------- helyi registry (loopback tartalék, két példány egy gépen) ----------

type registryEntry struct {
	Ann    *proto.Announcement `json:"ann"`
	Source string              `json:"source"`
	Saved  int64               `json:"saved"`
}

func (d *Discovery) writeRegistry() {
	ann := d.current()
	if ann == nil {
		return
	}
	e := registryEntry{Ann: ann, Source: "127.0.0.1", Saved: time.Now().Unix()}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	tmp := d.regFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, d.regFile)
	}
}

func (d *Discovery) readRegistry() {
	entries, err := os.ReadDir(d.regDir)
	if err != nil {
		return
	}
	now := time.Now()
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") || ent.Name() == filepath.Base(d.regFile) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d.regDir, ent.Name()))
		if err != nil || len(b) > MaxPacket {
			continue
		}
		var e registryEntry
		if json.Unmarshal(b, &e) != nil || e.Ann == nil {
			continue
		}
		if now.Sub(time.Unix(e.Saved, 0)) > registryTTL {
			continue
		}
		if err := e.Ann.Verify(now); err != nil {
			continue
		}
		if e.Ann.ID == d.opts.Identity.ID {
			continue
		}
		if d.opts.Room != "" && e.Ann.Room != "" && e.Ann.Room != d.opts.Room {
			continue
		}
		if d.opts.OnPeer != nil {
			d.opts.OnPeer(e.Ann, "127.0.0.1", 0, "local registry")
		}
	}
}

func (d *Discovery) pruneRegistry() {
	entries, err := os.ReadDir(d.regDir)
	if err != nil {
		return
	}
	cut := time.Now().Add(-time.Hour)
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		if info, err := ent.Info(); err == nil && info.ModTime().Before(cut) {
			_ = os.Remove(filepath.Join(d.regDir, ent.Name()))
		}
	}
}

// ---------- passzív megfigyelés ----------

func (d *Discovery) sniffLoop(conn *net.UDPConn, source string) {
	defer d.wg.Done()
	buf := make([]byte, 9000)
	for {
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-d.ctx.Done():
				return
			default:
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		if src == nil || len(buf[:n]) == 0 {
			continue
		}
		d.handleSniff(buf[:n], src.IP, source)
	}
}

// handleSniff a passzív protokollokból nyer ki hosztnevet és IP-t.
func (d *Discovery) handleSniff(b []byte, ip net.IP, source string) {
	if !isPrivate(ip) {
		return
	}
	name := extractName(b)
	if name == "" && !sourceKnown(source) {
		return
	}
	d.addHint(Hint{IP: ip.String(), Name: name, Source: source, TS: time.Now().Unix()})
}

func sourceKnown(source string) bool {
	return source == "SSDP"
}

func extractName(b []byte) string {
	// LLMNR/NBNS/SSDP: a nyomtatott, pontot tartalmazó hosztnevek érdekesek.
	var cur []byte
	best := ""
	flush := func() {
		if len(cur) >= 2 {
			s := string(cur)
			lower := strings.ToLower(s)
			if strings.ContainsAny(lower, "abcdefghijklmnopqrstuvwxyz") && !strings.Contains(lower, "http") {
				if strings.Contains(lower, ".local") || strings.Contains(lower, ".lan") || !strings.Contains(s, ".") {
					if len(s) < 64 && looksLikeHost(s) {
						best = s
					}
				}
			}
		}
		cur = cur[:0]
	}
	for _, c := range b {
		if c >= 32 && c < 127 {
			cur = append(cur, c)
		} else {
			flush()
		}
	}
	flush()
	return best
}

func looksLikeHost(s string) bool {
	ok := 0
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			ok++
		}
	}
	return ok == len(s)
}

func isPrivate(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return ip.IsLinkLocalUnicast() || ip.IsPrivate()
	}
	if v4[0] == 10 || v4[0] == 127 {
		return true
	}
	if v4[0] == 192 && v4[1] == 168 {
		return true
	}
	if v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31 {
		return true
	}
	if v4[0] == 169 && v4[1] == 254 {
		return true
	}
	return false
}

func (d *Discovery) addHint(h Hint) {
	if h.IP == "" {
		return
	}
	d.mu.Lock()
	for i := range d.hints {
		if d.hints[i].IP == h.IP && d.hints[i].Name == h.Name {
			d.hints[i].TS = h.TS
			d.mu.Unlock()
			return
		}
	}
	d.hints = append(d.hints, h)
	if len(d.hints) > 120 {
		d.hints = d.hints[len(d.hints)-120:]
	}
	d.mu.Unlock()
	if d.opts.OnHint != nil {
		d.opts.OnHint(h)
	}
}

func (d *Discovery) saveHintIndex() {
	d.mu.Lock()
	hints := append([]Hint(nil), d.hints...)
	d.mu.Unlock()
	if len(hints) == 0 {
		return
	}
	b, err := json.MarshalIndent(hints, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(d.regDir, "hints-"+d.opts.Identity.ID+".json"), b, 0o600)
}

// ---------- mDNS ----------

func (d *Discovery) mdnsLoop(conn *net.UDPConn) {
	defer d.wg.Done()
	buf := make([]byte, 9000)
	for {
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-d.ctx.Done():
				return
			default:
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		if pkt := parseMDNS(buf[:n]); pkt != nil {
			if pkt.query {
				if strings.Contains(strings.ToLower(pkt.qname), "_pathforge") {
					d.sendMDNSResponse()
				}
				continue
			}
			if pkt.peer != nil && pkt.peer.ID != d.opts.Identity.ID {
				p := *pkt.peer
				if p.IP == "" && src != nil {
					p.IP = src.IP.String()
				}
				if d.opts.OnMDNS != nil {
					d.opts.OnMDNS(p)
				}
			}
		}
	}
}

func (d *Discovery) sendMDNSQuery() {
	d.mu.Lock()
	m := d.mdns
	d.mu.Unlock()
	if m == nil {
		return
	}
	pkt := dnsHeader(0, 1, 0, 0, 0)
	q := encodeName("_pathforge._tcp.local")
	q = append(q, 0, 12, 0, 1)
	pkt = append(pkt, q...)
	_, _ = m.WriteToUDP(pkt, &net.UDPAddr{IP: net.IP(mdnsGroup[:]), Port: MDNSPort})
}

func (d *Discovery) sendMDNSResponse() {
	d.mu.Lock()
	m := d.mdns
	d.mu.Unlock()
	if m == nil {
		return
	}
	ann := d.current()
	if ann == nil || len(ann.ID) < 8 {
		return
	}
	inst := "PathForge-" + ann.ID[:8] + "._pathforge._tcp.local"
	host := "pathforge-" + ann.ID[:8] + ".local"
	ip := net.ParseIP("127.0.0.1")
	for _, s := range ann.IPs {
		if v := net.ParseIP(s); v != nil && v.To4() != nil && !v.IsLoopback() {
			ip = v
			break
		}
	}
	pkt := dnsHeader(0x8400, 0, 4, 0, 0)
	pkt = appendRR(pkt, "_pathforge._tcp.local", 12, 0x0001, 120, encodeName(inst))
	srv := make([]byte, 6)
	binary.BigEndian.PutUint16(srv[4:], uint16(ann.TCPPort))
	srv = append(srv, encodeName(host)...)
	pkt = appendRR(pkt, inst, 33, 0x8001, 120, srv)
	var txt []byte
	for _, s := range []string{
		"id=" + ann.ID, "name=" + ann.Name,
		fmt.Sprintf("tcp=%d", ann.TCPPort), fmt.Sprintf("udp=%d", ann.QUICPort),
		fmt.Sprintf("web=%d", ann.WebPort), "v=2",
	} {
		if len(s) > 255 {
			s = s[:255]
		}
		txt = append(txt, byte(len(s)))
		txt = append(txt, s...)
	}
	pkt = appendRR(pkt, inst, 16, 0x8001, 120, txt)
	if v4 := ip.To4(); v4 != nil {
		pkt = appendRR(pkt, host, 1, 0x8001, 120, v4)
	}
	_, _ = m.WriteToUDP(pkt, &net.UDPAddr{IP: net.IP(mdnsGroup[:]), Port: MDNSPort})
}

func dnsHeader(flags, qd, an, ns, ar uint16) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint16(b[0:], 0)
	binary.BigEndian.PutUint16(b[2:], flags)
	binary.BigEndian.PutUint16(b[4:], qd)
	binary.BigEndian.PutUint16(b[6:], an)
	binary.BigEndian.PutUint16(b[8:], ns)
	binary.BigEndian.PutUint16(b[10:], ar)
	return b
}

func encodeName(name string) []byte {
	var out []byte
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if len(label) > 63 {
			label = label[:63]
		}
		out = append(out, byte(len(label)))
		out = append(out, label...)
	}
	return append(out, 0)
}

func appendRR(dst []byte, name string, typ, class, ttl uint16, rdata []byte) []byte {
	dst = append(dst, encodeName(name)...)
	var hdr [10]byte
	binary.BigEndian.PutUint16(hdr[0:], typ)
	binary.BigEndian.PutUint16(hdr[2:], class)
	binary.BigEndian.PutUint32(hdr[4:], uint32(ttl))
	binary.BigEndian.PutUint16(hdr[8:], uint16(len(rdata)))
	dst = append(dst, hdr[:]...)
	dst = append(dst, rdata...)
	return dst
}

type mdnsPacket struct {
	query bool
	qname string
	peer  *MDNSPeer
}

func parseMDNS(b []byte) *mdnsPacket {
	if len(b) < 12 {
		return nil
	}
	flags := binary.BigEndian.Uint16(b[2:])
	qd := int(binary.BigEndian.Uint16(b[4:]))
	an := int(binary.BigEndian.Uint16(b[6:]))
	ns := int(binary.BigEndian.Uint16(b[8:]))
	ar := int(binary.BigEndian.Uint16(b[10:]))
	if qd > 64 || an+ns+ar > 512 {
		return nil
	}
	off := 12
	pkt := &mdnsPacket{query: flags&0x8000 == 0}
	for i := 0; i < qd; i++ {
		name, n, ok := readName(b, off)
		if !ok {
			return nil
		}
		off = n
		if off+4 > len(b) {
			return nil
		}
		if i == 0 {
			pkt.qname = name
		}
		off += 4
	}
	if pkt.query {
		return pkt
	}
	peer := &MDNSPeer{}
	txt := map[string]string{}
	var aIP net.IP
	for i := 0; i < an+ns+ar; i++ {
		_, n, ok := readName(b, off)
		if !ok {
			return nil
		}
		off = n
		if off+10 > len(b) {
			return nil
		}
		typ := binary.BigEndian.Uint16(b[off:])
		rdlen := int(binary.BigEndian.Uint16(b[off+8:]))
		off += 10
		if off+rdlen > len(b) {
			return nil
		}
		rdata := b[off : off+rdlen]
		switch typ {
		case 16:
			for p := 0; p < len(rdata); {
				l := int(rdata[p])
				p++
				if p+l > len(rdata) {
					break
				}
				s := string(rdata[p : p+l])
				p += l
				if k, v, ok := strings.Cut(s, "="); ok {
					txt[strings.ToLower(k)] = v
				}
			}
		case 1:
			if len(rdata) == 4 {
				aIP = net.IPv4(rdata[0], rdata[1], rdata[2], rdata[3])
			}
		case 33:
			if len(rdata) >= 6 {
				peer.TCPPort = int(binary.BigEndian.Uint16(rdata[4:]))
			}
		}
		off += rdlen
	}
	if txt["id"] != "" {
		peer.ID = txt["id"]
		peer.Name = txt["name"]
		fmt.Sscanf(txt["tcp"], "%d", &peer.TCPPort)
		fmt.Sscanf(txt["udp"], "%d", &peer.QUICPort)
		fmt.Sscanf(txt["web"], "%d", &peer.WebPort)
		if aIP != nil && !aIP.IsUnspecified() {
			peer.IP = aIP.String()
		}
		pkt.peer = peer
	}
	return pkt
}

func readName(b []byte, off int) (string, int, bool) {
	var labels []string
	next := off
	jumped := false
	for i := 0; i < 128; i++ {
		if off >= len(b) {
			return "", 0, false
		}
		l := int(b[off])
		if l == 0 {
			if !jumped {
				next = off + 1
			}
			return strings.Join(labels, "."), next, true
		}
		if l&0xc0 == 0xc0 {
			if off+1 >= len(b) {
				return "", 0, false
			}
			ptr := int(binary.BigEndian.Uint16(b[off:]) & 0x3fff)
			if !jumped {
				next = off + 2
				jumped = true
			}
			if ptr >= len(b) || ptr == off {
				return "", 0, false
			}
			off = ptr
			continue
		}
		if l > 63 {
			return "", 0, false
		}
		off++
		if off+l > len(b) {
			return "", 0, false
		}
		labels = append(labels, string(b[off:off+l]))
		off += l

	}
	return "", 0, false
}
