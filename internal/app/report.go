package app

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

// Finding egy megállapítás a jelentésben (a "hol a lyuk" összegzéshez).
type Finding struct {
	Level string `json:"level"` // good | info | warn
	Area  string `json:"area"`
	Text  string `json:"text"`
}

// ReportView a diagnosztikai jelentés gépi formája.
type ReportView struct {
	Generated int64     `json:"generated"`
	Version   string    `json:"version"`
	Subnets   []string  `json:"subnets"`
	LocalIP   string    `json:"local_ip"`
	Findings  []Finding `json:"findings"`
	State     StateView `json:"state"`
	Markdown  string    `json:"markdown,omitempty"`
}

// Report összeállítja a felderítési és kapcsolódási jelentést. A cél, hogy
// gyorsan látszódjon: mely csatornák élnek, mely címeken/portokon sikerült a
// kapcsolat, hol zárt a bejövő forgalom, és történt-e hamisítási próbálkozás.
func (a *App) Report(token string) ReportView {
	// Friss felderítési állapot, hogy a jelentés ne 3 mp-es késéssel mutasson.
	a.refreshDiscStatus()
	st := a.Snapshot(token)
	rv := ReportView{
		Generated: time.Now().Unix(),
		Version:   st.Version,
		State:     st,
		LocalIP:   outboundIP(),
		Subnets:   localSubnets(),
	}
	add := func(level, area, text string) {
		rv.Findings = append(rv.Findings, Finding{Level: level, Area: area, Text: text})
	}

	// Hálózati mód és tűzfal.
	switch {
	case st.NetMode == NetOff:
		add("warn", "hálózat", "A hálózati mód ki van kapcsolva (-listen=off); nincs peer-forgalom.")
	case st.Firewall == "blocked" || st.UDPOnly:
		add("good", "tűzfal", "A bejövő TCP tiltott, ezért tűzfal-barát UDP mód fut: a kapcsolat kimenő UDP lyukasztással jön létre, admin nélkül.")
		if st.TCPPort == 0 {
			add("info", "tűzfal", "Nincs TCP figyelő port; a forgalom QUIC/UDP-n megy. Ez nem hiba, hanem az admin nélküli működés feltétele.")
		}
	default:
		add("good", "tűzfal", "A bejövő forgalom engedélyezett; teljes mód (TCP + QUIC) fut.")
	}

	// Felderítési csatornák.
	d := st.Discovery
	var on []string
	for _, ch := range []struct {
		ok   bool
		name string
	}{
		{d.Running, "alap"}, {d.Broadcast, "broadcast"}, {d.Multicast, "multicast"},
		{d.IPv6, "IPv6"}, {d.MDNS, "mDNS"}, {d.Registry, "helyi registry"},
		{d.Passive, "passzív"}, {d.QUIC, "QUIC"}, {d.HolePunch, "lyukasztás"},
	} {
		if ch.ok {
			on = append(on, ch.name)
		}
	}
	if len(on) > 0 {
		add("good", "felderítés", "Aktív csatornák: "+strings.Join(on, ", ")+".")
	}
	if d.LastRecv == 0 && !anyConnected(st.Peers) {
		add("warn", "felderítés", "Még nem érkezett hirdetés. Ellenőrizd, hogy a másik fél ugyanabban a szobában van-e, és fut-e.")
	}
	if d.Sweeps > 0 {
		add("info", "felderítés", fmt.Sprintf("Unicast kopogtatás: %d kör, utolsó körben %d címre (a routeren is átmegy).", d.Sweeps, d.SweepTargets))
	}
	if len(rv.Subnets) > 0 {
		add("info", "hálózat", "Helyi alhálózatok: "+strings.Join(rv.Subnets, ", ")+".")
	}

	// Peer-enkénti kapcsolódási kép.
	connected := 0
	for _, p := range st.Peers {
		if p.Connected {
			connected++
			via := p.ConnType
			if via == "" {
				via = "ismeretlen"
			}
			add("good", "peer", fmt.Sprintf("%s kapcsolódva (%s, %s:%d).", p.Name, via, p.Addr, firstPort(p.TCPPort, p.QUICPort)))
			continue
		}
		var fails []string
		for _, r := range st.Routes {
			if r.PeerID != p.ID || r.Success {
				continue
			}
			fails = append(fails, fmt.Sprintf("%s:%d/%s", r.Addr, r.Port, r.Protocol))
		}
		sort.Strings(fails)
		if len(fails) > 0 {
			if len(fails) > 6 {
				fails = fails[:6]
			}
			add("warn", "peer", fmt.Sprintf("%s látszik, de nincs kapcsolat. Sikertelen próbák: %s.", p.Name, strings.Join(fails, ", ")))
		} else {
			add("info", "peer", fmt.Sprintf("%s látszik, de még nem indult kapcsolódási kísérlet.", p.Name))
		}
	}
	if connected == 0 && len(st.Peers) > 0 {
		add("warn", "peer", "Egy peer-hez sem jött létre kapcsolat. Ilyenkor a két gép közötti NAT/tűzfal a szűk keresztmetszet.")
	}

	// Biztonsági jelzések.
	if d.Rejected > 0 {
		add("warn", "védelem", fmt.Sprintf("%d érvénytelen (hamisított vagy lejárt) hirdetést utasítottunk el. Az aláírás miatt más nem tud a nevedben megjelenni.", d.Rejected))
	}
	if d.RateLimited > 0 {
		add("warn", "védelem", fmt.Sprintf("%d csomagot dobtunk el forrás-korlát miatt (elárasztás-védelem).", d.RateLimited))
	}
	if st.PublicIP != "" {
		add("info", "hálózat", "Külső cím (STUN): "+st.PublicIP+".")
	}

	// Futó játékok.
	for _, g := range st.Running {
		add("good", "játék", fmt.Sprintf("%s fut (%s, port %d).", g.Name, g.State, g.Port))
	}

	rv.Markdown = renderReport(rv)
	return rv
}

func anyConnected(peers []PeerView) bool {
	for _, p := range peers {
		if p.Connected {
			return true
		}
	}
	return false
}

func firstPort(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}

// renderReport a jelentés emberi olvasásra szánt Markdown változata.
func renderReport(rv ReportView) string {
	var b strings.Builder
	st := rv.State
	fmt.Fprintf(&b, "# PathForge jelentés\n\n")
	fmt.Fprintf(&b, "- Verzió: %s\n", rv.Version)
	fmt.Fprintf(&b, "- Készült: %s\n", time.Unix(rv.Generated, 0).Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- Gép: %s (%s)\n", st.Name, st.Hostname)
	fmt.Fprintf(&b, "- Hálózati mód: %s (tűzfal: %s)\n", st.NetMode, st.Firewall)
	fmt.Fprintf(&b, "- Helyi cím: %s\n", rv.LocalIP)
	fmt.Fprintf(&b, "- Alhálózatok: %s\n", strings.Join(rv.Subnets, ", "))
	fmt.Fprintf(&b, "- Portok: TCP %d, QUIC/UDP %d, web %d\n", st.TCPPort, st.QUICPort, st.WebPort)
	fmt.Fprintf(&b, "- Külső cím: %s\n\n", valueOr(st.PublicIP, "nincs"))

	b.WriteString("## Megállapítások\n\n")
	for _, f := range rv.Findings {
		mark := map[string]string{"good": "OK", "warn": "FIGYELEM", "info": "INFO"}[f.Level]
		fmt.Fprintf(&b, "- **[%s] %s:** %s\n", mark, f.Area, f.Text)
	}

	b.WriteString("\n## Peer-ek\n\n")
	if len(st.Peers) == 0 {
		b.WriteString("Nincs ismert peer.\n")
	} else {
		b.WriteString("| Név | Cím | QUIC | TCP | Kapcsolat | Típus | Forrás-cím |\n|---|---|---|---|---|---|---|\n")
		for _, p := range st.Peers {
			conn := "nincs"
			if p.Connected {
				conn = "él"
			}
			fmt.Fprintf(&b, "| %s | %s | %d | %d | %s | %s | %s |\n",
				p.Name, valueOr(p.Addr, "-"), p.QUICPort, p.TCPPort, conn, valueOr(p.ConnType, "-"), valueOr(p.SrcAddr, "-"))
		}
	}

	fails := 0
	for _, r := range st.Routes {
		if !r.Success && r.Failures > 0 {
			fails++
		}
	}
	if fails > 0 {
		b.WriteString("\n## Sikertelen útvonal-próbák\n\n")
		b.WriteString("| Peer | Cím | Port | Protokoll | Hibák |\n|---|---|---|---|---|\n")
		shown := 0
		for _, r := range st.Routes {
			if r.Success || r.Failures == 0 {
				continue
			}
			if shown >= 20 {
				break
			}
			shown++
			fmt.Fprintf(&b, "| %s | %s | %d | %s | %d |\n", r.Name, r.Addr, r.Port, r.Protocol, r.Failures)
		}
	}

	fmt.Fprintf(&b, "\n## Felderítés\n\n")
	fmt.Fprintf(&b, "- Körök (unicast): %d, utolsó célpontszám: %d\n", st.Discovery.Sweeps, st.Discovery.SweepTargets)
	fmt.Fprintf(&b, "- Látott hirdetések: %d, elutasított (hamis/lejárt): %d, forrás-korlát: %d\n",
		st.Discovery.PeersSeen, st.Discovery.Rejected, st.Discovery.RateLimited)
	if len(st.Discovery.Errors) > 0 {
		fmt.Fprintf(&b, "- Hibák: %s\n", strings.Join(st.Discovery.Errors, "; "))
	}
	b.WriteString("\n> AI-val készült szoftver. Csak megbízható, saját vagy engedélyezett hálózaton használd.\n")
	return b.String()
}

func valueOr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// outboundIP a kimenő forgalom helyi címét adja meg anélkül, hogy csomag
// menne ki (UDP connect csak útvonal-választás).
func outboundIP() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	if ua, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return ua.IP.String()
	}
	return ""
}

// localSubnets a helyi IPv4 alhálózatokat adja vissza CIDR alakban.
func localSubnets() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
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
			s := ipnet.String()
			if seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
