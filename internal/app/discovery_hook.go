package app

import (
	"net"
	"time"

	"pathforge/internal/discovery"
	"pathforge/internal/proto"
)

func (a *App) onPeer(ann *proto.Announcement, srcIP string, srcPort int, method string) {
	if ann == nil || ann.ID == a.Ident.ID || (ann.TCPPort <= 0 && ann.QUICPort <= 0) {
		return
	}
	a.mu.RLock()
	room := a.Cfg.Room
	a.mu.RUnlock()
	if room != "" && ann.Room != "" && room != ann.Room {
		return
	}
	ip := srcIP
	if ip == "" || ip == "::" || ip == "0.0.0.0" {
		if len(ann.IPs) > 0 {
			ip = ann.IPs[0]
		}
	}
	if ip == "" {
		return
	}
	now := time.Now()
	a.mu.Lock()
	p := a.nearby[ann.ID]
	isNew := p == nil
	if p == nil {
		p = &Peer{ID: ann.ID, FirstSeen: now}
		a.nearby[ann.ID] = p
	}
	p.Name = cleanRemoteName(ann.Name)
	p.Hostname = ann.Hostname
	p.OS = ann.OS
	p.OSVersion = ann.OSVersion
	p.IPs = append([]string(nil), ann.IPs...)
	p.PublicIP = ann.PublicIP
	p.TCPPort = ann.TCPPort
	p.QUICPort = ann.QUICPort
	p.WebPort = ann.WebPort
	p.Game = ann.Game
	p.GameAdmin = ann.GameAdmin
	p.Methods = append([]string(nil), ann.Methods...)
	p.Addr = ip
	if srcPort > 0 && ip != "" && ip != "127.0.0.1" {
		p.SrcAddr = net.JoinHostPort(ip, itoa(srcPort))
	}
	p.LastSeen = now
	p.HasSession = a.sessions[ann.ID] != nil
	blocked := a.Cfg.Blocked[ann.ID] > now.Unix()
	a.mu.Unlock()

	if isNew {
		a.logf("új peer a hálózaton: %s (%s:%d, %s)", ann.Name, ip, ann.TCPPort, method)
		a.Publish("peers", "discovered", ann.ID)
	}
	if !blocked {
		port := ann.TCPPort
		if port <= 0 {
			port = ann.QUICPort
		}
		a.applyRoute(ann.ID, cleanRemoteName(ann.Name), method, net.JoinHostPort(ip, itoa(port)), 0, true, "")
		go a.tryPeer(ann.ID, "")
	}
	if len(ann.IPs) > 0 {
		go a.probe(ann.IPs[0])
	}
	if ip != "" {
		go a.addSweepTarget(ip)
	}
}

func (a *App) onMDNS(p discovery.MDNSPeer) {
	if p.ID == "" || p.ID == a.Ident.ID || (p.TCPPort <= 0 && p.QUICPort <= 0) || p.IP == "" {
		return
	}
	now := time.Now()
	a.mu.Lock()
	peer := a.nearby[p.ID]
	if peer == nil {
		peer = &Peer{ID: p.ID, FirstSeen: now}
		a.nearby[p.ID] = peer
	}
	if peer.Name == "" || peer.Name == "Nevtelen" {
		peer.Name = cleanRemoteName(p.Name)
	}
	if peer.Addr == "" {
		peer.Addr = p.IP
	}
	if peer.TCPPort == 0 {
		peer.TCPPort = p.TCPPort
	}
	if peer.QUICPort == 0 {
		peer.QUICPort = p.QUICPort
	}
	if peer.WebPort == 0 {
		peer.WebPort = p.WebPort
	}
	peer.LastSeen = now
	peer.HasSession = a.sessions[p.ID] != nil
	a.mu.Unlock()
	port := p.TCPPort
	if port <= 0 {
		port = p.QUICPort
	}
	a.applyRoute(p.ID, cleanRemoteName(p.Name), "mDNS", net.JoinHostPort(p.IP, itoa(port)), 0, true, "")
	a.Publish("peers", "mdns", p.ID)
	go a.addSweepTarget(p.IP)
	go a.tryPeer(p.ID, "")
}

func (a *App) onHint(h discovery.Hint) {
	if h.IP == "" {
		return
	}
	now := time.Now()
	a.mu.Lock()
	a.hints = append(a.hints, hint{IP: h.IP, Port: h.Port, Name: h.Name, Source: h.Source, TS: now.Unix()})
	if len(a.hints) > 200 {
		a.hints = a.hints[len(a.hints)-200:]
	}
	var matched string
	for id, p := range a.nearby {
		if p.Addr == h.IP {
			matched = id
			break
		}
		for _, ip := range p.IPs {
			if ip == h.IP {
				matched = id
				break
			}
		}
	}
	a.mu.Unlock()
	if matched != "" {
		go a.tryPeer(matched, "")
	}
	a.Publish("state", "hint", h)
}

// onPunch a peer NAT-ataszto (lyukaszto) csomagja: a felado valodi, kulso
// cime es QUIC portja. Erre a cimre azonnal lyukasztunk a sajat QUIC
// socketunkrol, igy a peer valasza es a QUIC kezfalas beengedest kap a
// tuzfalon/NAT-on, admin jog nelkul. Akkor is mukodik, ha a peer altal
// hirdetett port elavult vagy a hirdetes nem jut at.
func (a *App) onPunch(id, ip string, srcPort, quicPort int) {
	if id == "" || id == a.Ident.ID || ip == "" {
		return
	}
	punchAddr := ""
	if quicPort > 0 {
		punchAddr = net.JoinHostPort(ip, itoa(quicPort))
	}
	learned := ""
	name := ""
	a.mu.Lock()
	p := a.nearby[id]
	if p == nil {
		p = &Peer{ID: id, FirstSeen: time.Now()}
		a.nearby[id] = p
	}
	if quicPort > 0 {
		p.QUICPort = quicPort
	}
	if srcPort > 0 {
		addr := net.JoinHostPort(ip, itoa(srcPort))
		if p.SrcAddr != addr {
			if p.SrcAddr == "" {
				learned = addr
				name = cleanRemoteName(p.Name)
			}
			p.SrcAddr = addr
		}
	}
	if p.Addr == "" {
		p.Addr = ip
	}
	go a.addSweepTarget(ip)
	p.LastSeen = time.Now()
	ql := a.quicLn
	a.mu.Unlock()
	if learned != "" {
		a.logf("NAT-utvonal tanulva: %s (%s)", name, learned)
	}
	if punchAddr != "" && ql != nil {
		_ = ql.Punch(punchAddr)
	}
}
