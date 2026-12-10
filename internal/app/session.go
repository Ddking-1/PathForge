package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"pathforge/internal/config"
	"pathforge/internal/netx"
	"pathforge/internal/proto"
)

// establishSession felépíti a vezérlőcsatornát és regisztrálja a munkamenetet.
func (a *App) establishSession(ctx context.Context, conn *netx.Conn, inbound bool) (*Session, error) {
	var ctrl netx.Stream
	var err error
	if inbound {
		ctrl, err = conn.AcceptControl()
	} else {
		ctrl, err = conn.OpenControl()
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			_ = ctrl.Close()
			_ = conn.Close()
		}
	}()
	_ = ctrl.SetDeadline(time.Now().Add(12 * time.Second))
	localHello, err := proto.HelloMessage(a.Ident, a.effectiveName(), a.Hostname, a.OSName, "PathForge "+config.Version)
	if err != nil {
		return nil, err
	}
	localHello.Sign(a.Ident)
	enc := json.NewEncoder(ctrl)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(localHello); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(ctrl)
	var remoteHello proto.Hello
	if err := dec.Decode(&remoteHello); err != nil {
		return nil, fmt.Errorf("hello fogadása: %w", err)
	}
	if err := remoteHello.Verify(); err != nil {
		return nil, fmt.Errorf("hello ellenőrzés: %w", err)
	}
	if remoteHello.ID != conn.PeerID || remoteHello.Pub != conn.PubB64 {
		return nil, errors.New("a TLS identitás és a hello nem egyezik")
	}
	// Ha a kapcsolat a saját magunkhoz vezet (elavult registry/útvonal-bejegyzés
	// miatt a 127.0.0.1-en a saját figyelőnket értük el), ne hozzunk létre
	// önmagunkkal munkamenetet: az végtelen újrapróbálkozást és naplóáradatot okoz.
	if remoteHello.ID == a.Ident.ID {
		return nil, errors.New("önkapcsolat: a peer a saját példányunk")
	}
	remoteHello.Name = cleanRemoteName(remoteHello.Name)
	_ = ctrl.SetDeadline(time.Time{})

	sessionID := localHello.SessionID
	if inbound {
		sessionID = remoteHello.SessionID
	}

	a.mu.Lock()
	if known, ok := a.Cfg.KnownPeers[remoteHello.ID]; ok && known != remoteHello.Pub {
		a.mu.Unlock()
		return nil, errors.New("a peer identitáskulcsa megváltozott (TOFU)")
	}
	if _, ok := a.Cfg.KnownPeers[remoteHello.ID]; !ok {
		a.Cfg.KnownPeers[remoteHello.ID] = remoteHello.Pub
	}
	if until := a.Cfg.Blocked[remoteHello.ID]; until > time.Now().Unix() {
		a.mu.Unlock()
		return nil, errors.New("a peer ideiglenesen ki van tiltva")
	}
	a.mu.Unlock()

	sess := &Session{
		app: a, conn: conn, ctrl: ctrl, enc: enc,
		done: make(chan struct{}), ID: remoteHello.ID, SessionID: sessionID,
		Hello: &remoteHello, connected: time.Now(),
	}
	sess.LastRecv.Store(time.Now().UnixNano())
	sess.GameAdmin.Store(a.gameAdminFor(remoteHello.ID))

	a.mu.Lock()
	existing := a.sessions[remoteHello.ID]
	if existing != nil {
		if existing.SessionID <= sessionID {
			a.mu.Unlock()
			sess.Close("duplikált kapcsolat")
			return nil, errors.New("már van jobb munkamenet ehhez a peerhez")
		}
		delete(a.sessions, remoteHello.ID)
	}
	a.sessions[remoteHello.ID] = sess
	if p := a.nearby[remoteHello.ID]; p != nil {
		p.HasSession = true
		p.LastSeen = time.Now()
		p.Name = remoteHello.Name
		p.Via = ""
	}
	a.mu.Unlock()
	if existing != nil {
		existing.Close("új kapcsolat váltotta le")
	}
	a.applyRoute(remoteHello.ID, remoteHello.Name, conn.Kind, conn.Addr, 0, true, "")

	a.logf("kapcsolat létrejött: %s (%s, %s)", remoteHello.Name, remoteHello.ID[:8], conn.Kind)
	a.saveConfig()
	a.Publish("state", "peers", nil)
	a.burstEnd.Store(true)
	go a.sessionReadLoop(sess, dec)
	go a.sessionTicker(sess)
	go a.streamAcceptLoop(sess)
	if a.gameAdminFor(remoteHello.ID) {
		_ = sess.send(proto.Envelope{Type: "role", Role: &proto.RoleUpdate{GameAdmin: true}})
	}
	a.sendGameState(sess)
	a.sendGossip(sess)
	success = true
	return sess, nil
}

func (s *Session) send(env proto.Envelope) error {
	if s == nil {
		return errors.New("nil session")
	}
	select {
	case <-s.done:
		return netx.ErrClosed
	default:
	}
	env.TS = time.Now().Unix()
	s.writeMu.Lock()
	err := s.enc.Encode(&env)
	s.writeMu.Unlock()
	if err != nil {
		go s.Close("írási hiba")
		return err
	}
	return nil
}

func (a *App) sessionReadLoop(s *Session, dec *json.Decoder) {
	defer s.Close("olvasási hiba")
	for {
		var env proto.Envelope
		if err := dec.Decode(&env); err != nil {
			return
		}
		s.LastRecv.Store(time.Now().UnixNano())
		switch env.Type {
		case "telemetry":
			if env.Telemetry == nil || env.Telemetry.ID != s.ID {
				continue
			}
			s.Remote = *env.Telemetry
			a.updateFromTelemetry(s)
		case "ping":
			if env.Ping == nil {
				continue
			}
			if env.Ping.Pong {
				rtt := time.Now().UnixMilli() - env.Ping.TS
				if rtt >= 0 && rtt < 60000 {
					s.PingMs.Store(rtt)
				}
				continue
			}
			_ = s.send(proto.Envelope{Type: "ping", Ping: &proto.Ping{TS: env.Ping.TS, Pong: true}})
		case "chat":
			if env.Chat != nil {
				a.handleRemoteChat(s, *env.Chat)
			}
		case "role":
			if env.Role != nil {
				a.setSelfGameAdmin(env.Role.GameAdmin)
				a.logf("a távoli admin beállította a Game Admin jogot: %v", env.Role.GameAdmin)
			}
		case "kick":
			reason := "kirúgva"
			if env.Kick != nil && env.Kick.Reason != "" {
				reason = env.Kick.Reason
			}
			a.mu.Lock()
			a.Cfg.Blocked[s.ID] = time.Now().Add(5 * time.Minute).Unix()
			a.mu.Unlock()
			a.saveConfig()
			a.logf("az admin kirúgott: %s", reason)
			a.Publish("toast", "kick", "Az admin kirúgott a hálózati szobából: "+reason)
			return
		case "game":
			if env.Game != nil {
				a.handleRemoteGame(*env.Game)
			}
		case "gossip":
			if env.Gossip != nil {
				a.mergeGossip(s, env.Gossip)
			}
		}
	}
}

func (a *App) sessionTicker(s *Session) {
	ping := time.NewTicker(4 * time.Second)
	tele := time.NewTicker(5 * time.Second)
	defer ping.Stop()
	defer tele.Stop()
	t := a.telemetry()
	_ = s.send(proto.Envelope{Type: "telemetry", Telemetry: &t})
	for {
		select {
		case <-s.done:
			return
		case <-ping.C:
			last := time.Unix(0, s.LastRecv.Load())
			if time.Since(last) > 90*time.Second {
				s.Close("időtúllépés")
				return
			}
			_ = s.send(proto.Envelope{Type: "ping", Ping: &proto.Ping{TS: time.Now().UnixMilli()}})
		case <-tele.C:
			t := a.telemetry()
			if err := s.send(proto.Envelope{Type: "telemetry", Telemetry: &t}); err != nil {
				return
			}
		}
	}
}

func (a *App) updateFromTelemetry(s *Session) {
	t := s.Remote
	a.mu.Lock()
	p := a.nearby[s.ID]
	if p == nil {
		p = &Peer{ID: s.ID, FirstSeen: time.Now()}
		a.nearby[s.ID] = p
	}
	p.Name = cleanRemoteName(t.Name)
	p.Hostname = t.Hostname
	p.OS = t.OS
	p.OSVersion = t.OSVersion
	p.IPs = append([]string(nil), t.IPs...)
	p.PublicIP = t.PublicIP
	p.Game = t.Game
	p.GameAdmin = t.GameAdmin
	p.Methods = append([]string(nil), t.Methods...)
	p.OpenPorts = append([]int(nil), t.OpenPorts...)
	p.RelayFor = append([]string(nil), t.RelayFor...)
	p.Telemetry = t
	p.HasSession = true
	p.LastSeen = time.Now()
	p.Addr = s.conn.Addr
	p.RTTms = s.PingMs.Load()
	a.mu.Unlock()
	a.Publish("peers", "telemetry", s.ID)
}

func (a *App) handleRemoteChat(s *Session, msg proto.ChatMessage) {
	msg.Text = strings.TrimSpace(msg.Text)
	if msg.ID == "" || msg.Text == "" {
		return
	}
	if len([]rune(msg.Text)) > 4000 {
		msg.Text = string([]rune(msg.Text)[:4000])
	}
	if msg.From == "" {
		msg.From = s.Hello.Name
	}
	if msg.TS == 0 {
		msg.TS = time.Now().Unix()
	}
	a.mu.Lock()
	if _, ok := a.seenChat[msg.ID]; ok {
		a.mu.Unlock()
		return
	}
	a.seenChat[msg.ID] = time.Now().Unix()
	a.chat = append(a.chat, msg)
	if len(a.chat) > 500 {
		a.chat = a.chat[len(a.chat)-500:]
	}
	if len(a.seenChat) > 2000 {
		for k, ts := range a.seenChat {
			if time.Now().Unix()-ts > 3600 {
				delete(a.seenChat, k)
			}
		}
	}
	sessions := make([]*Session, 0, len(a.sessions))
	for _, other := range a.sessions {
		if other != s {
			sessions = append(sessions, other)
		}
	}
	a.mu.Unlock()
	a.Publish("chat", "message", msg)
	if msg.Hop < 4 {
		relay := msg
		relay.Hop++
		for _, other := range sessions {
			_ = other.send(proto.Envelope{Type: "chat", Chat: &relay})
		}
	}
}

// SendLocalChat helyi üzenetet küld a helyi felületnek és minden peernek.
func (a *App) SendLocalChat(text string) (proto.ChatMessage, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return proto.ChatMessage{}, errors.New("az üzenet nem lehet üres")
	}
	if len([]rune(text)) > 4000 {
		return proto.ChatMessage{}, errors.New("az üzenet legfeljebb 4000 karakter lehet")
	}
	name, err := a.nameOrErr()
	if err != nil {
		return proto.ChatMessage{}, err
	}
	msg := proto.ChatMessage{ID: a.nextID(), FromID: a.Ident.ID, From: name, Text: text, TS: time.Now().Unix()}
	a.mu.Lock()
	a.chat = append(a.chat, msg)
	if len(a.chat) > 500 {
		a.chat = a.chat[len(a.chat)-500:]
	}
	a.seenChat[msg.ID] = msg.TS
	sessions := make([]*Session, 0, len(a.sessions))
	for _, s := range a.sessions {
		sessions = append(sessions, s)
	}
	a.mu.Unlock()
	a.Publish("chat", "message", msg)
	for _, s := range sessions {
		_ = s.send(proto.Envelope{Type: "chat", Chat: &msg})
	}
	return msg, nil
}

func (s *Session) Close(reason string) {
	s.closeOnce.Do(func() {
		close(s.done)
		_ = s.ctrl.Close()
		_ = s.conn.Close()
		a := s.app
		a.mu.Lock()
		if cur := a.sessions[s.ID]; cur == s {
			delete(a.sessions, s.ID)
		}
		if p := a.nearby[s.ID]; p != nil {
			p.HasSession = false
		}
		a.mu.Unlock()
		a.removeRemoteGames(s.ID)
		a.logf("kapcsolat lezárult: %s (%s)", s.Hello.Name, reason)
		a.Publish("state", "peers", nil)
	})
}

func (a *App) sendGameState(s *Session) {
	a.mu.RLock()
	games := make([]proto.GameInfo, 0, len(a.running))
	for _, g := range a.running {
		games = append(games, g.Info("hosting"))
	}
	a.mu.RUnlock()
	for _, g := range games {
		_ = s.send(proto.Envelope{Type: "game", Game: &g})
	}
}

func (a *App) handleRemoteGame(g proto.GameInfo) {
	if g.HostID == "" {
		return
	}
	a.mu.Lock()
	if g.State == "stopped" {
		delete(a.remoteGames, g.HostID)
	} else {
		a.remoteGames[g.HostID] = g
	}
	a.mu.Unlock()
	a.Publish("games", "remote", g)
}

func (a *App) broadcast(env proto.Envelope) {
	a.mu.RLock()
	sessions := make([]*Session, 0, len(a.sessions))
	for _, s := range a.sessions {
		sessions = append(sessions, s)
	}
	a.mu.RUnlock()
	for _, s := range sessions {
		_ = s.send(env)
	}
}

var _ = context.Background
