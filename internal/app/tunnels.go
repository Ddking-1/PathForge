package app

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"pathforge/internal/netx"
	"pathforge/internal/proto"
)

// Tunnel egy helyi TCP/UDP portot köt össze a távoli hoszt játékportjával.
type Tunnel struct {
	app        *App
	key        string
	sess       *Session
	remotePort int
	proto      string
	tcp        net.Listener
	udp        *net.UDPConn
	LocalPort  int
	client     atomic.Value
	done       chan struct{}
	closeOnce  sync.Once
	opened     atomic.Int64
}

// Close lezárja az alagút összes végpontját.
func (t *Tunnel) Close() {
	t.closeOnce.Do(func() {
		close(t.done)
		if t.tcp != nil {
			_ = t.tcp.Close()
		}
		if t.udp != nil {
			_ = t.udp.Close()
		}
		t.app.mu.Lock()
		if t.app.tunnels[t.key] == t {
			delete(t.app.tunnels, t.key)
		}
		t.app.mu.Unlock()
	})
}

func (t *Tunnel) closed() bool {
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

// StartClientTunnel helyi portot nyit, és a forgalmat a peer játékportjára továbbítja.
func (a *App) StartClientTunnel(sess *Session, remotePort int, protocol string) (*Tunnel, error) {
	return a.StartClientTunnelPref(sess, remotePort, protocol, 0)
}

// StartClientTunnelPref a preferált helyi porton próbál figyelni (a játék saját
// portja), hogy a játék változtatás nélkül, "helyi szerverként" csatlakozhasson.
// Ha az foglalt, szabad portra esik vissza.
func (a *App) StartClientTunnelPref(sess *Session, remotePort int, protocol string, prefer int) (*Tunnel, error) {
	if sess == nil {
		return nil, errors.New("nincs muxolt kapcsolat a hoszttal")
	}
	if remotePort < 1 || remotePort > 65535 {
		return nil, errors.New("érvénytelen távoli port")
	}
	proto := protocol
	if proto == "" {
		proto = "tcp"
	}
	t := &Tunnel{
		app: a, key: fmt.Sprintf("%s-%d", sess.ID, remotePort), sess: sess,
		remotePort: remotePort, proto: proto, done: make(chan struct{}),
	}
	if proto == "udp" || proto == "both" {
		var uc *net.UDPConn
		var err error
		if prefer > 0 {
			uc, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: prefer})
		}
		if uc == nil || err != nil {
			uc, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
		}
		if err != nil {
			return nil, err
		}
		t.udp = uc
		t.LocalPort = uc.LocalAddr().(*net.UDPAddr).Port
		go t.udpClientLoop()
	} else {
		var ln net.Listener
		var err error
		if prefer > 0 {
			ln, err = net.Listen("tcp4", net.JoinHostPort("127.0.0.1", itoa(prefer)))
		}
		if ln == nil || err != nil {
			ln, err = net.Listen("tcp4", "127.0.0.1:0")
		}
		if err != nil {
			return nil, err
		}
		t.tcp = ln
		t.LocalPort = ln.Addr().(*net.TCPAddr).Port
		go t.tcpClientLoop()
	}
	a.mu.Lock()
	a.tunnels[t.key] = t
	a.mu.Unlock()
	a.logf("helyi alagút nyitva: 127.0.0.1:%d -> %s:%d (%s)", t.LocalPort, sess.Hello.Name, remotePort, proto)
	return t, nil
}

func (t *Tunnel) tcpClientLoop() {
	for {
		if t.closed() {
			return
		}
		conn, err := t.tcp.Accept()
		if err != nil {
			return
		}
		t.opened.Add(1)
		go t.pipeTCP(conn)
	}
}

func (t *Tunnel) pipeTCP(conn net.Conn) {
	defer conn.Close()
	st, err := t.sess.conn.Mux.OpenStream()
	if err != nil {
		return
	}
	defer st.Close()
	if _, err := st.Write([]byte{'T'}); err != nil {
		return
	}
	hdr := proto.StreamHeader{Type: "tcp", Port: t.remotePort}
	if err := writeJSONLine(st, hdr); err != nil {
		return
	}
	_ = st.SetDeadline(time.Time{})
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(st, conn)
		if cw, ok := st.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, st)
		done <- struct{}{}
	}()
	<-done
}

func (t *Tunnel) udpClientLoop() {
	buf := make([]byte, 65535)
	var cur *udpClientStream
	defer func() {
		if cur != nil {
			cur.close()
		}
	}()
	for {
		if t.closed() {
			return
		}
		_ = t.udp.SetReadDeadline(time.Now().Add(time.Second))
		n, addr, err := t.udp.ReadFromUDP(buf)
		if err != nil {
			if t.closed() {
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		if n == 0 || addr == nil {
			continue
		}
		if cur == nil || cur.client != addr.String() {
			if cur != nil {
				cur.close()
			}
			if cur = t.openUDPStream(addr); cur == nil {
				continue
			}
		}
		if err := cur.write(buf[:n]); err != nil {
			cur.close()
			cur = nil
		}
	}
}

// udpClientStream egy UDP alagút kliensoldali, tartós csatornája.
type udpClientStream struct {
	st     netx.Stream
	client string
	tunnel *Tunnel
	mu     sync.Mutex
	closed sync.Once
}

func (t *Tunnel) openUDPStream(addr *net.UDPAddr) *udpClientStream {
	if t.closed() {
		return nil
	}
	st, err := t.sess.conn.Mux.OpenStream()
	if err != nil {
		return nil
	}
	if _, err := st.Write([]byte{'U'}); err != nil {
		st.Close()
		return nil
	}
	hdr := proto.StreamHeader{Type: "udp", Port: t.remotePort}
	if err := writeJSONLine(st, hdr); err != nil {
		st.Close()
		return nil
	}
	us := &udpClientStream{st: st, client: addr.String(), tunnel: t}
	go us.readLoop(addr)
	return us
}

func (u *udpClientStream) write(payload []byte) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	_ = u.st.SetWriteDeadline(time.Now().Add(4 * time.Second))
	_, err := u.st.Write(frame(payload))
	return err
}

func (u *udpClientStream) readLoop(addr *net.UDPAddr) {
	defer u.close()
	for {
		_ = u.st.SetReadDeadline(time.Now().Add(45 * time.Second))
		data, err := readFrame(u.st)
		if err != nil {
			return
		}
		if data == nil {
			continue
		}
		if _, err := u.tunnel.udp.WriteToUDP(data, addr); err != nil {
			return
		}
	}
}

func (u *udpClientStream) close() {
	u.closed.Do(func() { _ = u.st.Close() })
}

func frame(payload []byte) []byte {
	if len(payload) > 65535 {
		payload = payload[:65535]
	}
	out := make([]byte, 2+len(payload))
	binary.BigEndian.PutUint16(out, uint16(len(payload)))
	copy(out[2:], payload)
	return out
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(hdr[:]))
	if n == 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// streamAcceptLoop a peer által nyitott adatcsatornákat dolgozza fel.
func (a *App) streamAcceptLoop(s *Session) {
	for {
		st, err := s.conn.Mux.AcceptStream()
		if err != nil {
			return
		}
		go a.handleDataStream(s, st)
	}
}

// handleDataStream egy peer által nyitott adatcsatornát dolgoz fel. Egy hibás
// vagy félbemaradt stream soha nem állíthatja le az egész programot.
func (a *App) handleDataStream(s *Session, st netx.Stream) {
	defer st.Close()
	defer func() {
		if r := recover(); r != nil {
			a.logf("adatcsatorna hiba (a kapcsolat él): %v", r)
		}
	}()
	_ = st.SetReadDeadline(time.Now().Add(15 * time.Second))
	var typ [1]byte
	if _, err := io.ReadFull(st, typ[:]); err != nil {
		return
	}
	_ = st.SetReadDeadline(time.Time{})
	switch typ[0] {
	case 'T':
		a.handleTCPTunnel(s, st)
	case 'U':
		a.handleUDPTunnel(s, st)
	case 'F':
		a.handleFileStream(s, st)
	case 'R':
		a.handleRelayStream(s, bufio.NewReader(st), st)
	default:
		a.logf("ismeretlen adatcsatorna-típus: %q", typ[0])
	}
}

func (a *App) handleTCPTunnel(s *Session, st netx.Stream) {
	line, err := readLineDirect(st, 4096)
	if err != nil {
		return
	}
	var hdr proto.StreamHeader
	if json.Unmarshal(line, &hdr) != nil || hdr.Port < 1 || hdr.Port > 65535 {
		return
	}
	// Csak a játékhoz tartozó, ismert portokat engedjük továbbítani.
	if !a.allowedTunnelPort(hdr.Port) {
		_ = writeJSONLine(st, map[string]string{"error": "nem engedélyezett port"})
		return
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoa(hdr.Port)), 4*time.Second)
	if err != nil {
		_ = writeJSONLine(st, map[string]string{"error": "a helyi játékport nem elérhető"})
		return
	}
	defer conn.Close()
	a.mu.Lock()
	a.relayFor[s.ID] = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.relayFor, s.ID)
		a.mu.Unlock()
	}()
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(conn, st)
		if cw, ok := conn.(*net.TCPConn); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(st, conn)
		done <- struct{}{}
	}()
	<-done
}

func (a *App) handleUDPTunnel(s *Session, st netx.Stream) {
	line, err := readLineDirect(st, 4096)
	if err != nil {
		return
	}
	var hdr proto.StreamHeader
	if json.Unmarshal(line, &hdr) != nil || hdr.Port < 1 || hdr.Port > 65535 {
		return
	}
	if !a.allowedTunnelPort(hdr.Port) {
		return
	}
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: hdr.Port})
	if err != nil {
		return
	}
	defer conn.Close()
	var writeMu sync.Mutex
	go func() {
		buf := make([]byte, 65535)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			if n == 0 {
				continue
			}
			writeMu.Lock()
			_, werr := st.Write(frame(buf[:n]))
			writeMu.Unlock()
			if werr != nil {
				return
			}
		}
	}()
	for {
		data, err := readFrame(st)
		if err != nil {
			return
		}
		if data != nil {
			_, _ = conn.Write(data)
		}
	}
}

func (a *App) allowedTunnelPort(port int) bool {
	for _, g := range a.runningGamesSnapshot() {
		if g.Port == port || g.LocalPort == port {
			return true
		}
	}
	for _, g := range a.remoteGamesSnapshot() {
		if g.Port == port {
			return true
		}
	}
	return false
}

func (a *App) runningGamesSnapshot() []proto.GameInfo {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]proto.GameInfo, 0, len(a.running))
	for _, g := range a.running {
		out = append(out, g.Info("hosting"))
	}
	return out
}

func (a *App) remoteGamesSnapshot() []proto.GameInfo {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]proto.GameInfo, 0, len(a.remoteGames))
	for _, g := range a.remoteGames {
		out = append(out, g)
	}
	return out
}
