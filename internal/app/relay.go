package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"time"

	"pathforge/internal/netx"
	"pathforge/internal/proto"
)

const maxRelayHops = 2

// sendGossip megosztja az ismert peer-táblát a munkamenet partnerével.
func (a *App) sendGossip(s *Session) {
	cards := a.peerCards("")
	_ = s.send(proto.Envelope{Type: "gossip", Gossip: &proto.Gossip{Peers: cards}})
}

func (a *App) peerCards(excludeID string) []proto.PeerCard {
	a.mu.RLock()
	defer a.mu.RUnlock()
	now := time.Now().Unix()
	out := make([]proto.PeerCard, 0, len(a.nearby)+1)
	out = append(out, proto.PeerCard{
		ID: a.Ident.ID, Name: a.Cfg.Username, IPs: a.IPs, TCPPort: a.tcpPort,
		QUICPort: a.quicPort, PublicIP: a.publicIP, LastSeen: now,
	})
	for id, p := range a.nearby {
		if id == excludeID || id == a.Ident.ID {
			continue
		}
		out = append(out, proto.PeerCard{
			ID: id, Name: p.Name, IPs: p.IPs, TCPPort: p.TCPPort,
			QUICPort: p.QUICPort, PublicIP: p.PublicIP, LastSeen: p.LastSeen.Unix(),
		})
	}
	return out
}

// mergeGossip a kapott útvonal-táblát beolvasztja, és relayt indít, ha kell.
func (a *App) mergeGossip(s *Session, g *proto.Gossip) {
	added := 0
	for _, card := range g.Peers {
		if card.ID == "" || card.ID == a.Ident.ID || card.ID == s.ID {
			continue
		}
		a.mu.Lock()
		p := a.nearby[card.ID]
		isNew := p == nil
		if p == nil {
			p = &Peer{ID: card.ID, FirstSeen: time.Now()}
			a.nearby[card.ID] = p
		}
		if isNew || p.Name == "" {
			p.Name = cleanRemoteName(card.Name)
		}
		if len(p.IPs) == 0 {
			p.IPs = append([]string(nil), card.IPs...)
		}
		if p.TCPPort == 0 {
			p.TCPPort = card.TCPPort
		}
		if p.QUICPort == 0 {
			p.QUICPort = card.QUICPort
		}
		if p.PublicIP == "" {
			p.PublicIP = card.PublicIP
		}
		p.LastSeen = time.Now()
		connected := a.sessions[card.ID] != nil
		relay := s.ID
		a.mu.Unlock()
		if isNew {
			added++
			a.logf("mesh gossip: megismert peer %s (%s)", cleanRemoteName(card.Name), card.ID[:8])
		}
		if !connected {
			go a.tryPeer(card.ID, relay)
		}
	}
	if added > 0 {
		a.Publish("state", "peers", nil)
	}
}

// relayStream kiszolgálja a bejövő relay kérést (vak TCP továbbítás).
func (a *App) handleRelayStream(s *Session, br *bufio.Reader, st netx.Stream) {
	if br == nil {
		return
	}
	var hdr proto.StreamHeader
	line, err := readLine(br, 8192)
	if err != nil {
		return
	}
	if json.Unmarshal(line, &hdr) != nil || hdr.Relay == nil {
		return
	}
	req := hdr.Relay
	if req.Addr == "" || req.Port < 1 || req.Port > 65535 {
		return
	}
	a.mu.RLock()
	target, known := a.nearby[req.TargetID]
	a.mu.RUnlock()
	if !known || target == nil || target.ID == a.Ident.ID {
		_ = writeJSONLine(st, map[string]string{"error": "ismeretlen relay cél"})
		return
	}
	if !allowedRelayAddr(req.Addr, target) {
		_ = writeJSONLine(st, map[string]string{"error": "nem engedélyezett relay cím"})
		return
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(req.Addr, itoa(req.Port)), 5*time.Second)
	if err != nil {
		_ = writeJSONLine(st, map[string]string{"error": "cél nem elérhető"})
		return
	}
	defer conn.Close()
	a.mu.Lock()
	a.relayFor[req.TargetID] = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.relayFor, req.TargetID)
		a.mu.Unlock()
	}()
	a.logf("relay forgalom továbbítva: %s -> %s", s.Hello.Name, req.TargetID[:8])
	if _, err := st.Write([]byte("OK\n")); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(conn, br)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(st, conn)
		done <- struct{}{}
	}()
	<-done
}

// dialViaRelay a relay munkameneten keresztül nyit end-to-end TLS kapcsolatot a célhoz.
func (a *App) dialViaRelay(ctx context.Context, relay *Session, targetID, targetAddr string, targetPort int) (*netx.Conn, error) {
	if relay == nil {
		return nil, fmt.Errorf("nincs relay munkamenet")
	}
	st, err := relay.conn.Mux.OpenStream()
	if err != nil {
		return nil, err
	}
	_ = st.SetDeadline(time.Now().Add(12 * time.Second))
	if _, err := st.Write([]byte{'R'}); err != nil {
		st.Close()
		return nil, err
	}
	hdr := proto.StreamHeader{
		Type: "relay",
		Relay: &proto.RelayRequest{
			TargetID: targetID, Addr: targetAddr, Port: targetPort, Proto: "tcp",
		},
	}
	if err := writeJSONLine(st, hdr); err != nil {
		st.Close()
		return nil, err
	}
	ack, err := readLineDirect(st, 512)
	if err != nil {
		st.Close()
		return nil, err
	}
	if string(ack) != "OK" {
		st.Close()
		return nil, fmt.Errorf("relay elutasítva: %s", string(ack))
	}
	_ = st.SetDeadline(time.Time{})
	conn, err := netx.WrapClient(ctx, st, a.Ident)
	if err != nil {
		st.Close()
		return nil, err
	}
	conn.Kind = "TCP/TLS (relay)"
	return conn, nil
}

func allowedRelayAddr(addr string, target *Peer) bool {
	if addr == "" {
		return false
	}
	for _, ip := range target.IPs {
		if ip == addr {
			return true
		}
	}
	return target.Addr == addr
}

// readLineDirect byte-onként olvas, hogy ne fogyasszon előre a TLS handshake bájtjaiból.
func readLineDirect(r io.Reader, max int) ([]byte, error) {
	buf := make([]byte, 0, 64)
	var one [1]byte
	for len(buf) < max {
		if _, err := io.ReadFull(r, one[:]); err != nil {
			return nil, err
		}
		if one[0] == '\n' {
			return buf, nil
		}
		buf = append(buf, one[0])
	}
	return nil, fmt.Errorf("túl hosszú sor")
}

func writeJSONLine(w io.Writer, v interface{}) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}

func readLine(br *bufio.Reader, max int) ([]byte, error) {
	line, err := br.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	if len(line) > max {
		return nil, fmt.Errorf("túl hosszú sor")
	}
	return line[:len(line)-1], nil
}
