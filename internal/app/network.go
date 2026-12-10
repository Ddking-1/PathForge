package app

import (
	"context"
	"fmt"
	"net"
	"time"

	"pathforge/internal/discovery"
	"pathforge/internal/netx"
	"pathforge/internal/proto"
	"pathforge/internal/stun"
)

// Hálózati módok. A program soha nem kér rendszergazdai jogot.
const (
	// NetOff: nincs hálózat (se kötés, se felderítés).
	NetOff = "off"
	// NetUDP: tűzfal-barát mód. Csak UDP/QUIC socket, TCP figyelő nélkül.
	// A bejövő forgalmat a kimenő „lyukasztás” nyitja meg, ehhez nem kell admin.
	NetUDP = "udp"
	// NetFull: teljes mód, TCP + QUIC figyelővel (engedélyezett tűzfal mellett).
	NetFull = "full"
)

// SetMode beállítja a hálózati módot és az indoklást.
func (a *App) SetMode(mode, note, fw string) {
	if mode == "" {
		mode = NetFull
	}
	a.netMu.Lock()
	a.netMode = mode
	a.listenOn = mode != NetOff
	a.listenNote = note
	if fw != "" {
		a.fwStatus = fw
	}
	a.netMu.Unlock()
}

// ListenInfo visszaadja a hálózati mód állapotát.
func (a *App) ListenInfo() (mode, note, fw string) {
	a.netMu.Lock()
	defer a.netMu.Unlock()
	if a.netMode == "" {
		a.netMode = NetFull
	}
	return a.netMode, a.listenNote, a.fwStatus
}

// EnableNetwork teljes (TCP+QUIC) módba vált a felület gombjára. Ha a program
// már tűzfal-barát (UDP) módban fut, csak a TCP figyelőt indítja el utólag.
func (a *App) EnableNetwork() error {
	a.netMu.Lock()
	prev := a.netMode
	started := a.netStarted
	a.netMode = NetFull
	a.listenOn = true
	a.listenNote = ""
	a.netMu.Unlock()
	if started && prev == NetUDP {
		return a.startTCP()
	}
	return a.StartNetwork()
}

// StartNetwork elindítja a kiválasztott hálózati módot.
// NetOff esetén azonnal visszatér, és semmilyen portot nem nyit.
func (a *App) StartNetwork() error {
	a.netMu.Lock()
	mode := a.netMode
	if mode == "" {
		mode = NetFull
	}
	if mode == NetOff || a.netStarted {
		a.netMu.Unlock()
		return nil
	}
	a.netMu.Unlock()

	var err error
	if mode == NetUDP {
		err = a.listenUDPOnly()
	} else {
		err = a.listen()
	}
	if err != nil {
		return err
	}
	a.netMu.Lock()
	a.netStarted = true
	a.netMu.Unlock()
	return nil
}

// listenUDPOnly tűzfal-barát mód: csak UDP/QUIC socketet nyit, TCP-t nem.
// Így a Windows nem kér engedélyt a bejövő TCP forgalomra, a kapcsolat pedig
// a két fél kimenő UDP csomagjaival (lyukasztás) jön létre.
func (a *App) listenUDPOnly() error {
	ql, err := a.startQUIC([]int{8443, 0})
	if err != nil {
		return err
	}
	a.logf("tűzfal-barát mód: QUIC fogadás a %d/UDP porton, TCP nélkül", ql.Addr().(*net.UDPAddr).Port)
	a.startDiscovery()
	go a.punchLoop()
	go a.startupBurst()
	go a.reconnectLoop()
	return nil
}

// startQUIC felköt egy QUIC fogadót a megadott portok valamelyikére.
func (a *App) startQUIC(ports []int) (*netx.QuicListener, error) {
	var ql *netx.QuicListener
	var err error
	for _, port := range ports {
		ql, err = netx.ListenQUIC(fmt.Sprintf(":%d", port), a.Ident)
		if err == nil {
			break
		}
	}
	if ql == nil || err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.quicLn = ql
	a.quicPort = ql.Addr().(*net.UDPAddr).Port
	a.discState.QUIC = true
	a.mu.Unlock()
	go a.quicAccept(ql)
	return ql, nil
}

// startDiscovery elindítja az UDP-alapú felderítést (kimenő forgalom, nem kér admint).
func (a *App) startDiscovery() {
	a.mu.RLock()
	already := a.discovery != nil
	room := a.Cfg.Room
	a.mu.RUnlock()
	if already {
		return
	}
	d := discovery.New(discovery.Options{
		Identity: a.Ident, Room: room, Port: discovery.DiscoveryPort,
		Get: a.Announcement, OnPeer: a.onPeer, OnPunch: a.onPunch, OnMDNS: a.onMDNS, OnHint: a.onHint, Log: a.log,
	})
	a.mu.Lock()
	a.discovery = d
	a.mu.Unlock()
	if err := d.Start(a.Ctx); err != nil {
		a.logf("felderítés indítási hiba: %v", err)
	}
	a.refreshDiscStatus()
}

// startTCP megnyitja a TCP/TLS figyelőt (teljes mód).
func (a *App) startTCP() error {
	a.mu.RLock()
	tcpWanted := a.Cfg.TCPPort
	a.mu.RUnlock()
	ln, err := netx.Listen(fmt.Sprintf(":%d", tcpWanted))
	if err != nil && tcpWanted != 0 {
		a.logf("a beállított TCP port (%d) foglalt, automatikus port következik", tcpWanted)
		ln, err = netx.Listen(":0")
	}
	if err != nil {
		return err
	}
	tcpPort := ln.Addr().(*net.TCPAddr).Port
	a.mu.Lock()
	a.tcpPort = tcpPort
	a.mu.Unlock()
	a.logf("TCP/TLS fogadás a %d porton", tcpPort)
	go a.acceptLoop(ln)
	go a.stunLoop()
	go a.startupBurst()
	return nil
}

// listen a tényleges portnyitás és a felderítés indítása (teljes mód).
func (a *App) listen() error {
	if _, err := a.startQUIC([]int{443, 8443, 0}); err != nil {
		a.logf("QUIC fogadó nem indítható: %v", err)
	}
	if err := a.startTCP(); err != nil {
		return err
	}
	a.startDiscovery()
	go a.punchLoop()
	go a.reconnectLoop()
	return nil
}

func (a *App) refreshDiscStatus() {
	a.mu.RLock()
	d := a.discovery
	if p := a.publicIP; p != "" {
		_ = p
	}
	a.mu.RUnlock()
	if d == nil {
		return
	}
	st := d.Status()
	a.mu.Lock()
	a.discState = st
	a.mu.Unlock()
}

func (a *App) acceptLoop(ln net.Listener) {
	defer ln.Close()
	for {
		select {
		case <-a.Ctx.Done():
			return
		default:
		}
		conn, err := netx.AcceptTCP(a.Ctx, ln, a.Ident)
		if err != nil {
			select {
			case <-a.Ctx.Done():
				return
			default:
			}
			time.Sleep(120 * time.Millisecond)
			continue
		}
		go func(c *netx.Conn) {
			ctx, cancel := context.WithTimeout(a.Ctx, 20*time.Second)
			defer cancel()
			if _, err := a.establishSession(ctx, c, true); err != nil {
				a.log.Debug("bejövő kapcsolat elutasítva", "err", err)
			}
		}(conn)
	}
}

// quicAcceptLoop a QUIC/HTTP3 álca fogadóoldala.
func (a *App) quicAccept(ql *netx.QuicListener) {
	qport := ql.Addr().(*net.UDPAddr).Port
	a.logf("QUIC/HTTP3 álca fogadás a %d/UDP porton (ALPN h3)", qport)
	for {
		select {
		case <-a.Ctx.Done():
			return
		default:
		}
		ctx, cancel := context.WithTimeout(a.Ctx, 15*time.Second)
		conn, err := ql.AcceptQUIC(ctx, a.Ident)
		cancel()
		if err != nil {
			select {
			case <-a.Ctx.Done():
				return
			default:
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go func(c *netx.Conn) {
			ctx, cancel := context.WithTimeout(a.Ctx, 20*time.Second)
			defer cancel()
			if _, err := a.establishSession(ctx, c, true); err != nil {
				a.log.Debug("QUIC kapcsolat elutasítva", "err", err)
			}
		}(conn)
	}
}

func (a *App) reconnectLoop() {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.Ctx.Done():
			return
		case <-t.C:
			a.refreshDiscStatus()
			a.mu.RLock()
			var ids []string
			now := time.Now()
			for id, p := range a.nearby {
				if p.HasSession || p.Dialing || id == a.Ident.ID {
					continue
				}
				// Sűrűbb ismétlés, hogy a kapcsolat gyorsan létrejöjjön.
				if now.Sub(p.LastDial) < 2500*time.Millisecond {
					continue
				}
				if until := a.Cfg.Blocked[id]; until > now.Unix() {
					continue
				}
				ids = append(ids, id)
			}
			a.mu.RUnlock()
			for _, id := range ids {
				go a.tryPeer(id, "")
			}
		}
	}
}

// tryPeer Happy Eyeballs stílusú, 25 ms-os lépcsőzésű keresést indít.
func (a *App) tryPeer(id, viaRelay string) {
	a.mu.Lock()
	p := a.nearby[id]
	if p == nil || p.HasSession || p.Dialing || id == a.Ident.ID {
		a.mu.Unlock()
		return
	}
	p.Dialing = true
	p.LastDial = time.Now()
	peer := *p
	relayID := viaRelay
	if relayID == "" {
		relayID = p.Via
	}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if cur := a.nearby[id]; cur != nil {
			cur.Dialing = false
		}
		a.mu.Unlock()
	}()

	type attempt struct {
		name string
		port int
		addr string
		kind string
	}
	var attempts []attempt
	for _, r := range a.routeCandidates(id) {
		attempts = append(attempts, attempt{"cache:" + r.Protocol, r.Port, r.Addr, r.Protocol})
	}
	for _, ip := range peer.IPs {
		if peer.TCPPort > 0 {
			attempts = append(attempts, attempt{"lan-tcp", peer.TCPPort, ip, "tcp"})
		}
	}
	if peer.Addr != "" && peer.TCPPort > 0 {
		attempts = append(attempts, attempt{"seen-tcp", peer.TCPPort, peer.Addr, "tcp"})
	}
	if peer.QUICPort > 0 {
		seen := map[string]bool{}
		add := func(ip string) {
			if ip == "" || seen[ip] {
				return
			}
			seen[ip] = true
			attempts = append(attempts, attempt{"quic", peer.QUICPort, ip, "quic"})
		}
		if peer.PublicIP != "" {
			add(peer.PublicIP)
		}
		for _, ip := range peer.IPs {
			add(ip)
		}
		add(peer.Addr)
	}
	// Saját végpont kiszűrése: elavult registry- vagy útvonal-bejegyzés a
	// 127.0.0.1-re mutathat, ahol a saját figyelőnk válaszol. Az ilyen "peer"
	// valójában saját magunk, a kapcsolódás végtelen újrapróbálkozást okozna.
	a.mu.RLock()
	ownTCP, ownQUIC := a.tcpPort, a.quicPort
	a.mu.RUnlock()
	filtered := attempts[:0]
	for _, at := range attempts {
		loopback := at.addr == "localhost" || (net.ParseIP(at.addr) != nil && net.ParseIP(at.addr).IsLoopback())
		if loopback &&
			((at.kind == "quic" && ownQUIC > 0 && at.port == ownQUIC) ||
				(at.kind != "quic" && ownTCP > 0 && at.port == ownTCP)) {
			continue
		}
		filtered = append(filtered, at)
	}
	attempts = filtered
	if len(attempts) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(a.Ctx, 25*time.Second)
	defer cancel()
	success := make(chan struct{}, 1)
	for i, at := range attempts {
		if i > 0 {
			select {
			case <-time.After(25 * time.Millisecond):
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-success:
			return
		default:
		}
		go func(at attempt) {
			if a.hasSession(id) {
				select {
				case success <- struct{}{}:
				default:
				}
				return
			}
			start := time.Now()
			var conn *netx.Conn
			var err error
			dctx, dcancel := context.WithTimeout(ctx, 8*time.Second)
			defer dcancel()
			addr := net.JoinHostPort(at.addr, itoa(at.port))
			switch at.kind {
			case "quic":
				a.mu.RLock()
				ql := a.quicLn
				a.mu.RUnlock()
				if ql != nil {
					// Ugyanarról a socketről tárcsázunk, amelyen a lyukasztás történt.
					conn, err = ql.Dial(dctx, addr, a.Ident)
				} else {
					conn, err = netx.DialQUIC(dctx, addr, a.Ident)
				}
			default:
				conn, err = netx.DialTCP(dctx, addr, a.Ident)
			}
			if err != nil {
				a.applyRoute(id, peer.Name, at.name, addr, 0, false, "")
				return
			}
			rtt := time.Since(start).Milliseconds()
			if _, err := a.establishSession(dctx, conn, false); err != nil {
				return
			}
			a.applyRoute(id, peer.Name, at.kind, addr, rtt, true, "")
			select {
			case success <- struct{}{}:
			default:
			}
		}(at)
	}

	// Relay tartalék: ha van ismert relay peer, azon keresztül is próbálkozunk.
	if relayID != "" && relayID != id {
		select {
		case <-time.After(25 * time.Millisecond):
		case <-ctx.Done():
			return
		}
		go func() {
			a.mu.RLock()
			relay := a.sessions[relayID]
			addr := peer.Addr
			if addr == "" && len(peer.IPs) > 0 {
				addr = peer.IPs[0]
			}
			a.mu.RUnlock()
			if relay == nil || addr == "" || peer.TCPPort == 0 {
				return
			}
			conn, err := a.dialViaRelay(ctx, relay, id, addr, peer.TCPPort)
			if err != nil {
				return
			}
			if _, err := a.establishSession(ctx, conn, false); err == nil {
				a.applyRoute(id, peer.Name, "relay", addr, 0, true, relayID)
				a.logf("relay kapcsolat létrejött: %s <- %s", peer.Name, relay.Hello.Name)
			}
		}()
	}
	select {
	case <-ctx.Done():
	case <-success:
	case <-time.After(3 * time.Second):
	}
	a.mu.Lock()
	vias := append([]string(nil), peer.IPs...)
	a.mu.Unlock()
	for _, v := range vias {
		go a.probe(v)
	}
}

func (a *App) hasSession(id string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.sessions[id] != nil
}

// startupBurst 25 ms-os lépcsőzéssel indítja a keresőket, és az első sikerig dolgozik.
func (a *App) startupBurst() {
	stages := []func(){
		func() { a.refreshDiscStatus() },
		func() {
			a.mu.RLock()
			d := a.discovery
			a.mu.RUnlock()
			if d != nil {
				d.AnnounceNow()
			}
		},
		func() {
			a.mu.RLock()
			d := a.discovery
			a.mu.RUnlock()
			if d != nil {
				d.QueryMDNS()
			}
		},
		func() {
			a.mu.RLock()
			d := a.discovery
			a.mu.RUnlock()
			if d != nil {
				d.ReadRegistryNow()
			}
		},
		func() { a.retryKnownRoutes() },
	}
	for _, stage := range stages {
		select {
		case <-a.Ctx.Done():
			return
		default:
		}
		stage()
		time.Sleep(25 * time.Millisecond)
	}
	a.logf("Happy Eyeballs kereső indul (25 ms lépcsőzés, %d csatorna)", 7)
}

func (a *App) retryKnownRoutes() {
	a.mu.RLock()
	type target struct {
		id   string
		name string
	}
	seen := map[string]bool{}
	var targets []target
	for _, r := range a.routes {
		if !r.Success || seen[r.PeerID] {
			continue
		}
		seen[r.PeerID] = true
		targets = append(targets, target{r.PeerID, r.Name})
	}
	a.mu.RUnlock()
	for _, t := range targets {
		go a.tryPeer(t.id, "")
	}
}

func (a *App) dialHint(h hint) {
	if h.IP == "" {
		return
	}
	// Prioritásos célzott próba: unicast reklám + azonnali TCP kapcsolat.
	a.sendAnnounceTo(h.IP)
	if h.Port > 0 {
		ctx, cancel := context.WithTimeout(a.Ctx, 6*time.Second)
		defer cancel()
		addr := net.JoinHostPort(h.IP, itoa(h.Port))
		start := time.Now()
		conn, err := netx.DialTCP(ctx, addr, a.Ident)
		if err == nil {
			peerID := conn.PeerID
			rtt := time.Since(start).Milliseconds()
			_, sessErr := a.establishSession(ctx, conn, false)
			a.mu.RLock()
			live := peerID != "" && a.sessions[peerID] != nil
			a.mu.RUnlock()
			if sessErr == nil || live {
				// Ha már élt kapcsolat, a duplikált munkamenetet eldobjuk,
				// de a cím ettől még elérhető – ezt sikeres útvonalként mentjük.
				if peerID == "" {
					peerID = a.peerIDByPort(h.Port)
				}
				a.applyRoute(peerID, h.Name, "manual hint", addr, rtt, true, "")
				if sessErr == nil {
					a.logf("manuális tipp sikeres: %s (%s)", h.Name, addr)
				} else {
					a.logf("manuális tipp elérhető (már élő kapcsolat): %s (%s)", h.Name, addr)
				}
				return
			}
		}
		a.applyRoute(a.peerIDByPort(h.Port), h.Name, "manual hint", addr, 0, false, "")
	}
}

// peerIDByPort megkeresi a már ismert peert a hirdetett TCP port alapján.
func (a *App) peerIDByPort(port int) string {
	if port <= 0 {
		return ""
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for id, p := range a.nearby {
		if p.TCPPort == port {
			return id
		}
	}
	return ""
}

func (a *App) sendAnnounceTo(ip string) {
	ann := a.Announcement()
	if ann == nil {
		return
	}
	a.mu.RLock()
	d := a.discovery
	a.mu.RUnlock()
	if d != nil {
		d.SendTo(ip)
	}
}

func (a *App) probe(ip string) {
	if ip == "" {
		return
	}
	ctx, cancel := context.WithTimeout(a.Ctx, 3*time.Second)
	defer cancel()
	ports := []int{80, 443, 8080, 3389}
	results := make(chan int, len(ports))
	for _, port := range ports {
		go func(p int) {
			d := net.Dialer{Timeout: 400 * time.Millisecond}
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, itoa(p)))
			if err == nil {
				_ = c.Close()
				results <- p
				return
			}
			results <- 0
		}(port)
	}
	var open []int
	for range ports {
		if p := <-results; p > 0 {
			open = append(open, p)
		}
	}
	for _, p := range []int{53, 123} {
		d := net.Dialer{Timeout: 250 * time.Millisecond}
		if c, err := d.DialContext(ctx, "udp", net.JoinHostPort(ip, itoa(p))); err == nil {
			_, _ = c.Write([]byte{0})
			_ = c.Close()
		}
	}
	a.mu.Lock()
	for _, p := range a.nearby {
		for _, pip := range p.IPs {
			if pip == ip {
				p.OpenPorts = open
			}
		}
		if p.Addr == ip {
			p.OpenPorts = open
		}
	}
	a.mu.Unlock()
	a.Publish("peers", "probe", ip)
}

func (a *App) stunLoop() {
	run := func() {
		ctx, cancel := context.WithTimeout(a.Ctx, 9*time.Second)
		defer cancel()
		res, err := stun.Query(ctx, 3*time.Second)
		if err != nil {
			a.mu.Lock()
			a.stunStatus = "STUN nem elérhető"
			a.mu.Unlock()
			a.logf("STUN hiba: %v", err)
			return
		}
		a.setPublic(res.IP, res.Port, "STUN: "+res.Server)
		a.mu.Lock()
		a.discState.STUN = true
		a.mu.Unlock()
		a.logf("publikus cím: %s:%d (%s)", res.IP, res.Port, res.Server)
		go a.punchAll()
	}
	run()
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-a.Ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

func (a *App) restartRoom() error {
	a.mu.Lock()
	sessions := make([]*Session, 0, len(a.sessions))
	for _, s := range a.sessions {
		sessions = append(sessions, s)
	}
	a.nearby = map[string]*Peer{}
	a.mu.Unlock()
	for _, s := range sessions {
		_ = s.send(proto.Envelope{Type: "kick", Kick: &proto.Kick{Reason: "hálózati szoba újraindítva"}})
		s.Close("szoba újraindítva")
	}
	a.mu.RLock()
	d := a.discovery
	a.mu.RUnlock()
	if d != nil {
		_ = d.Restart(a.Ctx)
	}
	a.logf("hálózati szoba újraindítva")
	a.Publish("state", "restart", nil)
	return nil
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
