// Package netx a titkosított, multiplexált peer-kapcsolatot valósítja meg TCP/TLS és QUIC felett.
package netx

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/quic-go/quic-go"

	"pathforge/internal/identity"
)

const quicMagic = "PFQ1"

// Stream a muxolt csatorna közös interfésze.
type Stream interface {
	io.ReadWriteCloser
	SetDeadline(time.Time) error
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}

// Mux egy multiplexáló munkamenet.
type Mux interface {
	OpenStream() (Stream, error)
	AcceptStream() (Stream, error)
	Close() error
	IsClosed() bool
}

type yamuxMux struct{ s *yamux.Session }

func (m *yamuxMux) OpenStream() (Stream, error)   { return m.s.OpenStream() }
func (m *yamuxMux) AcceptStream() (Stream, error) { return m.s.AcceptStream() }
func (m *yamuxMux) Close() error                  { return m.s.Close() }
func (m *yamuxMux) IsClosed() bool                { return m.s.IsClosed() }

// Conn egy hitelesített, titkosított, multiplexált peer-kapcsolat.
type Conn struct {
	TLS     *tls.Conn
	Mux     Mux
	PeerID  string
	PubB64  string
	Addr    string
	Kind    string
	Created time.Time
	closer  io.Closer
}

// Close lezárja a muxot, a QUIC kapcsolatot és a TLS kapcsolatot.
func (c *Conn) Close() error {
	var err error
	if c.Mux != nil {
		err = c.Mux.Close()
	}
	if c.closer != nil {
		if e := c.closer.Close(); err == nil {
			err = e
		}
	}
	if c.TLS != nil {
		if e := c.TLS.Close(); err == nil {
			err = e
		}
	}
	return err
}

// Listen elindítja a TCP figyelőt.
func Listen(addr string) (net.Listener, error) {
	if addr == "" {
		addr = "0.0.0.0:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("TCP figyelő indítása (%s): %w", addr, err)
	}
	return ln, nil
}

// DialTCP TLS 1.3 kapcsolatot létesít és yamux klienst indít.
func DialTCP(ctx context.Context, addr string, id *identity.Identity) (*Conn, error) {
	d := &net.Dialer{Timeout: 4 * time.Second, KeepAlive: 20 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	tc := tls.Client(raw, id.TLSConfig(false))
	hctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		raw.Close()
		return nil, err
	}
	peerID, pub, err := identity.PeerFromConn(tc.ConnectionState())
	if err != nil {
		tc.Close()
		return nil, err
	}
	mux, err := yamux.Client(tc, yamuxConfig())
	if err != nil {
		tc.Close()
		return nil, err
	}
	return &Conn{TLS: tc, Mux: &yamuxMux{s: mux}, PeerID: peerID, PubB64: pub,
		Addr: tc.RemoteAddr().String(), Kind: "TCP/TLS", Created: time.Now()}, nil
}

// AcceptTCP fogad egy bejövő TLS kapcsolatot és yamux szervert indít.
func AcceptTCP(ctx context.Context, ln net.Listener, id *identity.Identity) (*Conn, error) {
	raw, err := ln.Accept()
	if err != nil {
		return nil, err
	}
	tc := tls.Server(raw, id.TLSConfig(true))
	_ = tc.SetDeadline(time.Now().Add(10 * time.Second))
	hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		tc.Close()
		return nil, err
	}
	_ = tc.SetDeadline(time.Time{})
	peerID, pub, err := identity.PeerFromConn(tc.ConnectionState())
	if err != nil {
		tc.Close()
		return nil, err
	}
	mux, err := yamux.Server(tc, yamuxConfig())
	if err != nil {
		tc.Close()
		return nil, err
	}
	return &Conn{TLS: tc, Mux: &yamuxMux{s: mux}, PeerID: peerID, PubB64: pub,
		Addr: tc.RemoteAddr().String(), Kind: "TCP/TLS", Created: time.Now()}, nil
}

func yamuxConfig() *yamux.Config {
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard
	cfg.EnableKeepAlive = true
	cfg.KeepAliveInterval = 10 * time.Second
	cfg.ConnectionWriteTimeout = 20 * time.Second
	cfg.MaxStreamWindowSize = 4 * 1024 * 1024
	cfg.AcceptBacklog = 64
	return cfg
}

// ErrClosed a lezárt munkamenet hibája.
var ErrClosed = errors.New("a kapcsolat lezárult")

// OpenControl megnyitja a vezérlő csatornát, és elküldi a 'C' típusbájtot.
func (c *Conn) OpenControl() (Stream, error) {
	st, err := c.Mux.OpenStream()
	if err != nil {
		return nil, err
	}
	_ = st.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := st.Write([]byte{'C'}); err != nil {
		st.Close()
		return nil, err
	}
	_ = st.SetDeadline(time.Time{})
	return st, nil
}

// AcceptControl elfogadja a vezérlő csatornát.
func (c *Conn) AcceptControl() (Stream, error) {
	st, err := c.Mux.AcceptStream()
	if err != nil {
		return nil, err
	}
	_ = st.SetDeadline(time.Now().Add(10 * time.Second))
	var b [1]byte
	if _, err := io.ReadFull(st, b[:]); err != nil {
		st.Close()
		return nil, err
	}
	if b[0] != 'C' {
		st.Close()
		return nil, fmt.Errorf("váratlan csatornatípus: %q", b[0])
	}
	_ = st.SetDeadline(time.Time{})
	return st, nil
}

// QuicListener a QUIC/HTTP3 álcázott fogadó. A saját UDP socketjét használja,
// így a tűzfal „lyukasztása” (kimenő csomag a peer felé) ugyanazon a porton
// történik, amelyen a bejövő QUIC forgalmat várjuk. Ez teszi lehetővé, hogy
// rendszergazdai jog nélkül is létrejöjjön a kapcsolat szigorú tűzfal mellett.
type QuicListener struct {
	ln   *quic.Listener
	tr   *quic.Transport
	conn *net.UDPConn
}

// punchPayload a lyukasztó csomag előtagja; a QUIC ezt ismeretlen csomagként eldobja.
const punchPayload = "PFPUNCH2|"

type quicCloser struct{ c *quic.Conn }

func (q quicCloser) Close() error { return q.c.CloseWithError(0, "") }

// ListenQUIC elindítja a QUIC fogadót (jellemzően UDP 443, h3 ALPN).
// A socketet magunk nyitjuk, hogy lyukasztást is tudjunk küldeni rajta.
func ListenQUIC(addr string, id *identity.Identity) (*QuicListener, error) {
	ua, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", ua)
	if err != nil {
		return nil, err
	}
	tr := &quic.Transport{Conn: conn}
	conf := id.TLSConfig(true)
	conf.NextProtos = []string{"h3"}
	ln, err := tr.Listen(conf, quicConfig())
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &QuicListener{ln: ln, tr: tr, conn: conn}, nil
}

func (l *QuicListener) Addr() net.Addr { return l.ln.Addr() }

// Punch egy apró UDP csomagot küld a peer QUIC portjára. Ettől a Windowstól
// (és a NAT-tól) kap egy állapotbejegyzést, így a peer válasza már bejöhet.
func (l *QuicListener) Punch(addr string) error {
	if l == nil || l.conn == nil {
		return errors.New("nincs QUIC socket")
	}
	ua, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return err
	}
	_, err = l.conn.WriteToUDP([]byte(punchPayload), ua)
	return err
}

// Dial ugyanarról a socketről indít QUIC kapcsolatot, amelyen a fogadás fut,
// így a lyukasztással nyitott állapot erre a kapcsolatra is érvényes.
func (l *QuicListener) Dial(ctx context.Context, addr string, id *identity.Identity) (*Conn, error) {
	ua, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return nil, err
	}
	conf := id.TLSConfig(false)
	conf.NextProtos = []string{"h3"}
	qc, err := l.tr.Dial(ctx, ua, conf, quicConfig())
	if err != nil {
		return nil, err
	}
	return finishQUICClient(qc, id)
}

// AcceptQUIC elfogad egy QUIC kapcsolatot, ellenőrzi a tanúsítványt és yamux szervert indít.
func (l *QuicListener) AcceptQUIC(ctx context.Context, id *identity.Identity) (*Conn, error) {
	qc, err := l.ln.Accept(ctx)
	if err != nil {
		return nil, err
	}
	peerID, pub, err := identity.PeerFromConn(qc.ConnectionState().TLS)
	if err != nil {
		_ = qc.CloseWithError(1, "identity")
		return nil, err
	}
	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	st, err := qc.AcceptStream(sctx)
	if err != nil {
		_ = qc.CloseWithError(2, "no stream")
		return nil, err
	}
	magic := make([]byte, len(quicMagic))
	_ = st.SetReadDeadline(time.Now().Add(8 * time.Second))
	if _, err := io.ReadFull(st, magic); err != nil || string(magic) != quicMagic {
		_ = st.Close()
		_ = qc.CloseWithError(3, "magic")
		return nil, errors.New("érvénytelen QUIC csatorna")
	}
	_ = st.SetReadDeadline(time.Time{})
	mux, err := yamux.Server(st, yamuxConfig())
	if err != nil {
		_ = qc.CloseWithError(4, "yamux")
		return nil, err
	}
	return &Conn{Mux: &yamuxMux{s: mux}, PeerID: peerID, PubB64: pub,
		Addr: qc.RemoteAddr().String(), Kind: "QUIC/443 (h3)", Created: time.Now(), closer: quicCloser{qc}}, nil
}

// DialQUIC QUIC/HTTP3 álcázott kapcsolatot létesít.
func DialQUIC(ctx context.Context, addr string, id *identity.Identity) (*Conn, error) {
	conf := id.TLSConfig(false)
	conf.NextProtos = []string{"h3"}
	qc, err := quic.DialAddr(ctx, addr, conf, quicConfig())
	if err != nil {
		return nil, err
	}
	return finishQUICClient(qc, id)
}

// finishQUICClient a QUIC kézfogás utáni közös rész: identitás, magic, yamux.
func finishQUICClient(qc *quic.Conn, id *identity.Identity) (*Conn, error) {
	peerID, pub, err := identity.PeerFromConn(qc.ConnectionState().TLS)
	if err != nil {
		_ = qc.CloseWithError(1, "identity")
		return nil, err
	}
	sctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	st, err := qc.OpenStreamSync(sctx)
	if err != nil {
		_ = qc.CloseWithError(2, "stream")
		return nil, err
	}
	_ = st.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if _, err := st.Write([]byte(quicMagic)); err != nil {
		_ = qc.CloseWithError(3, "magic")
		return nil, err
	}
	_ = st.SetWriteDeadline(time.Time{})
	mux, err := yamux.Client(st, yamuxConfig())
	if err != nil {
		_ = qc.CloseWithError(4, "yamux")
		return nil, err
	}
	return &Conn{Mux: &yamuxMux{s: mux}, PeerID: peerID, PubB64: pub,
		Addr: qc.RemoteAddr().String(), Kind: "QUIC/443 (h3)", Created: time.Now(), closer: quicCloser{qc}}, nil
}

func quicConfig() *quic.Config {
	return &quic.Config{
		MaxIdleTimeout:        40 * time.Second,
		KeepAlivePeriod:       15 * time.Second,
		MaxIncomingStreams:    256,
		MaxIncomingUniStreams: 8,
		HandshakeIdleTimeout:  8 * time.Second,
		Allow0RTT:             false,
	}
}

// StreamConn egy muxolt adatcsatornát net.Conn-ként használ (relay és TLS-hez).
type StreamConn struct {
	Stream
	Local, Remote net.Addr
}

func (c *StreamConn) LocalAddr() net.Addr  { return c.Local }
func (c *StreamConn) RemoteAddr() net.Addr { return c.Remote }

// SetReadDeadline a muxolt stream olvasási határidejét állítja.
func (c *StreamConn) SetReadDeadline(t time.Time) error { return c.Stream.SetDeadline(t) }

// SetWriteDeadline a muxolt stream írási határidejét állítja.
func (c *StreamConn) SetWriteDeadline(t time.Time) error { return c.Stream.SetDeadline(t) }

// Closing a lezáráskor a mux-streamet lezárja.
func (c *StreamConn) Close() error { return c.Stream.Close() }

type addr string

func (a addr) Network() string { return "pathforge" }
func (a addr) String() string  { return string(a) }

// NewStreamConn becsomagolja a streamet net.Conn interfésszé.
func NewStreamConn(st Stream, local, remote string) *StreamConn {
	return &StreamConn{Stream: st, Local: addr(local), Remote: addr(remote)}
}

// WrapClient egy már megnyitott adatcsatornán end-to-end TLS + yamux klienst indít.
func WrapClient(ctx context.Context, st Stream, id *identity.Identity) (*Conn, error) {
	tc := tls.Client(NewStreamConn(st, "relay-local", "relay-remote"), id.TLSConfig(false))
	hctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		return nil, err
	}
	peerID, pub, err := identity.PeerFromConn(tc.ConnectionState())
	if err != nil {
		return nil, err
	}
	mux, err := yamux.Client(tc, yamuxConfig())
	if err != nil {
		return nil, err
	}
	return &Conn{TLS: tc, Mux: &yamuxMux{s: mux}, PeerID: peerID, PubB64: pub,
		Addr: "relay", Kind: "TCP/TLS (relay)", Created: time.Now()}, nil
}

// WrapServer a relayen át érkező TLS klienst szolgálja ki.
func WrapServer(ctx context.Context, st Stream, id *identity.Identity) (*Conn, error) {
	tc := tls.Server(NewStreamConn(st, "relay-local", "relay-remote"), id.TLSConfig(true))
	hctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		return nil, err
	}
	peerID, pub, err := identity.PeerFromConn(tc.ConnectionState())
	if err != nil {
		return nil, err
	}
	mux, err := yamux.Server(tc, yamuxConfig())
	if err != nil {
		return nil, err
	}
	return &Conn{TLS: tc, Mux: &yamuxMux{s: mux}, PeerID: peerID, PubB64: pub,
		Addr: "relay", Kind: "TCP/TLS (relay)", Created: time.Now()}, nil
}

// ReadControlHeader beolvassa egy adatcsatorna típusbájtját és a nyers fejlécsort.
func ReadControlHeader(r io.Reader, max int) (byte, []byte, error) {
	var typ [1]byte
	if _, err := io.ReadFull(r, typ[:]); err != nil {
		return 0, nil, err
	}
	buf := make([]byte, 0, 256)
	one := make([]byte, 1)
	for len(buf) < max {
		if _, err := io.ReadFull(r, one); err != nil {
			return typ[0], nil, err
		}
		if one[0] == '\n' {
			return typ[0], buf, nil
		}
		buf = append(buf, one[0])
	}
	return typ[0], nil, errors.New("túl hosszú fejléc")
}
