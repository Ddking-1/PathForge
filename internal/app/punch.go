package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"time"
)

const punchPayload = "PFPUNCH1|"

// punchAll minden ismert, publikus címmel rendelkező peerrel lyukasztást kísérel.
func (a *App) punchAll() {
	a.mu.RLock()
	type target struct {
		id   string
		name string
		ip   string
		port int
	}
	var targets []target
	for id, p := range a.nearby {
		if p.PublicIP == "" || p.TCPPort <= 0 {
			continue
		}
		targets = append(targets, target{id, p.Name, p.PublicIP, p.TCPPort})
	}
	a.mu.RUnlock()
	for _, t := range targets {
		go a.punchPeer(t.id, t.name, t.ip, t.port)
	}
}

// punchPeer 256 párhuzamos porton kísérli meg a NAT lyukasztást (birthday paradox).
func (a *App) punchPeer(peerID, name, ip string, basePort int) {
	if ip == "" || basePort <= 0 {
		return
	}
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return
	}
	defer conn.Close()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return
	}
	token := punchPayload + a.Ident.ID + "|" + hex.EncodeToString(nonce[:])
	payload := []byte(token)

	stop := make(chan struct{})
	go func() {
		buf := make([]byte, 2048)
		_ = conn.SetReadDeadline(time.Now().Add(6 * time.Second))
		for {
			n, src, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if src == nil || len(buf[:n]) < len(punchPayload) {
				continue
			}
			if string(buf[:len(punchPayload)]) != punchPayload {
				continue
			}
			if string(buf[:n]) == token {
				continue
			}
			a.mu.Lock()
			a.discState.HolePunch = true
			a.mu.Unlock()
			a.applyRoute(peerID, name, "UDP hole punch", net.JoinHostPort(src.IP.String(), itoa(src.Port)), 0, true, "")
			a.logf("UDP hole punch siker: %s (%s:%d)", name, src.IP, src.Port)
			close(stop)
			return
		}
	}()

	for i := 0; i < 256; i++ {
		select {
		case <-stop:
			return
		default:
		}
		_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: net.ParseIP(ip), Port: basePort + i})
		if i%16 == 0 {
			time.Sleep(2 * time.Millisecond)
		}
	}
	// Válaszüzenet a saját címünkre is (NAT visszajelzés).
	for i := 0; i < 64; i++ {
		select {
		case <-stop:
			return
		default:
		}
		_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: net.ParseIP(ip), Port: basePort + i})
	}
	select {
	case <-stop:
	case <-time.After(1500 * time.Millisecond):
		a.logf("UDP hole punch nem járt sikerrel: %s (szigorú NAT vagy tűzfal)", fmt.Sprintf("%s:%d", ip, basePort))
	}
}
