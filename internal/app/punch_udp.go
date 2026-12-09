package app

import (
	"net"
	"time"
)

// punchLoop tűzfal-barát „lyukasztás”: minden ismert, QUIC porttal rendelkező
// peernek küld egy apró UDP csomagot a saját QUIC socketünkről. A kimenő csomag
// a Windows tűzfalban (és a NAT-ban) létrehoz egy állapotbejegyzést, így a peer
// válasza már bejöhet rendszergazdai jog és engedélykérés nélkül.
func (a *App) punchLoop() {
	// Az első 20 kör sűrűn (1 mp), hogy a lyuk gyorsan kialakuljon, utána 2,5 mp.
	t := time.NewTicker(1 * time.Second)
	defer t.Stop()
	rounds := 0
	for {
		select {
		case <-a.Ctx.Done():
			return
		case <-t.C:
		}
		rounds++
		if rounds == 20 {
			t.Reset(2500 * time.Millisecond)
		}
		a.mu.RLock()
		ql := a.quicLn
		self := a.Ident.ID
		type target struct {
			addr string
		}
		var targets []target
		seen := map[string]bool{}
		for id, p := range a.nearby {
			if id == self || p.HasSession || p.QUICPort <= 0 {
				continue
			}
			ips := append([]string{}, p.IPs...)
			if p.Addr != "" {
				ips = append(ips, p.Addr)
			}
			if p.PublicIP != "" {
				ips = append(ips, p.PublicIP)
			}
			n := 0
			// A peer valódi forrás-címe (IP:port) a legjobb cél: ott már van
			// kimenő állapot a peer tűzfalán/NAT-ján, ezért a válasz bejut.
			if p.SrcAddr != "" {
				if !seen[p.SrcAddr] {
					seen[p.SrcAddr] = true
					targets = append(targets, target{p.SrcAddr})
				}
			}
			for _, ip := range ips {
				if ip == "" || n >= 3 {
					continue
				}
				host := net.JoinHostPort(ip, itoa(p.QUICPort))
				if seen[host] {
					continue
				}
				seen[host] = true
				n++
				targets = append(targets, target{host})
			}
		}
		a.mu.RUnlock()
		for _, tg := range targets {
			if ql != nil {
				_ = ql.Punch(tg.addr)
			}
		}
	}
}
