package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"sync"
	"time"

	"pathforge/internal/discovery"
	"pathforge/internal/proto"
)

type routeCache struct {
	Updated int64         `json:"updated"`
	Routes  []proto.Route `json:"routes"`
}

var routeMu sync.Mutex

// loadRoutes beolvassa a korábbi sikeres útvonalakat (nem blokkoló).
func (a *App) loadRoutes() {
	b, err := os.ReadFile(a.Paths.CacheFile)
	if err != nil {
		return
	}
	var rc routeCache
	if json.Unmarshal(b, &rc) != nil {
		return
	}
	a.mu.Lock()
	a.routes = rc.Routes
	for _, r := range rc.Routes {
		if !r.Success {
			continue
		}
		p := a.nearby[r.PeerID]
		if p == nil {
			p = &Peer{ID: r.PeerID, FirstSeen: time.Now()}
			a.nearby[r.PeerID] = p
			p.Name = r.Name
			p.Addr = r.Addr
			p.TCPPort = r.Port
		}
	}
	a.mu.Unlock()
	a.logf("%d korábbi útvonal betöltve a gyorsítótárból", len(rc.Routes))
}

func (a *App) saveRoutes() {
	a.mu.RLock()
	routes := append([]proto.Route(nil), a.routes...)
	a.mu.RUnlock()
	sort.Slice(routes, func(i, j int) bool { return routes[i].LastSeen > routes[j].LastSeen })
	if len(routes) > 200 {
		routes = routes[:200]
	}
	b, err := json.MarshalIndent(routeCache{Updated: time.Now().Unix(), Routes: routes}, "", "  ")
	if err != nil {
		return
	}
	routeMu.Lock()
	defer routeMu.Unlock()
	tmp := a.Paths.CacheFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, a.Paths.CacheFile)
	}
}

// applyRoute frissíti az útvonal-táblát és a peer állapotát.
func (a *App) applyRoute(peerID, name, method, addr string, rtt int64, success bool, via string) {
	if peerID == "" || addr == "" {
		return
	}
	port := 0
	host := addr
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			host = addr[:i]
			for j := i + 1; j < len(addr); j++ {
				if addr[j] < '0' || addr[j] > '9' {
					break
				}
				port = port*10 + int(addr[j]-'0')
			}
			break
		}
	}
	now := time.Now().Unix()
	a.mu.Lock()
	idx := -1
	for i := range a.routes {
		r := &a.routes[i]
		if r.PeerID == peerID && r.Addr == host && r.Port == port && r.Protocol == method {
			idx = i
			break
		}
	}
	route := proto.Route{
		PeerID: peerID, Name: name, Protocol: method, Addr: host, Port: port,
		RTTms: rtt, Success: success, Via: via, LastSeen: now,
		Score: 1,
	}
	if idx >= 0 {
		old := a.routes[idx]
		route.Failures = old.Failures
		if !success {
			route.Failures++
		}
		route.Score = scoreRoute(route)
		a.routes[idx] = route
	} else {
		if !success {
			route.Failures = 1
		}
		route.Score = scoreRoute(route)
		a.routes = append(a.routes, route)
	}
	if p := a.nearby[peerID]; p != nil {
		if success {
			p.RTTms = rtt
			p.Via = via
			if p.Methods == nil {
				p.Methods = []string{method}
			}
		}
	}
	a.mu.Unlock()
	go a.saveRoutes()
}

func scoreRoute(r proto.Route) float64 {
	score := 0.1
	if r.Success {
		score = 6
		if r.RTTms > 0 {
			score += 2000 / float64(r.RTTms+50)
		}
	}
	score -= float64(r.Failures) * 0.7
	if score < 0.1 {
		score = 0.1
	}
	return score
}

// routeCandidates a peerhez ismert, sikeres címeket adja súlyozva.
func (a *App) routeCandidates(peerID string) []proto.Route {
	a.mu.RLock()
	defer a.mu.RUnlock()
	var out []proto.Route
	for _, r := range a.routes {
		if r.PeerID == peerID && r.Success && r.Addr != "" && r.Port > 0 {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// AddHint kézi tippet regisztrál azonnali, prioritásos próbához.
// Hosztnevet is elfogad: ilyenkor minden feloldott címre külön tipp készül.
func (a *App) AddHint(raw, name string) error {
	raw = trim(raw)
	if raw == "" {
		return errors.New("adj meg egy IP-címet vagy hosztnevet")
	}
	host, port := splitHostPort(raw)
	if host == "" {
		return errors.New("érvénytelen cím")
	}
	targets := a.resolveHintHost(host)
	if len(targets) == 0 {
		return fmt.Errorf("a(z) %s nem oldható fel IP-címre", host)
	}
	now := time.Now().Unix()
	for _, ip := range targets {
		h := hint{IP: ip, Port: port, Name: name, Source: "manual", TS: now}
		a.mu.Lock()
		a.hints = append(a.hints, h)
		if len(a.hints) > 200 {
			a.hints = a.hints[len(a.hints)-200:]
		}
		a.mu.Unlock()
		a.saveHint(h)
		go a.dialHint(h)
	}
	a.logf("manuális tipp: %s:%d (%d cím)", host, port, len(targets))
	return nil
}

// resolveHintHost IP-t vagy hosztnevet old fel, legfeljebb 4 címre.
func (a *App) resolveHintHost(host string) []string {
	if ip := net.ParseIP(host); ip != nil {
		return []string{ip.String()}
	}
	ctx, cancel := context.WithTimeout(a.Ctx, 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return nil
	}
	var v4, v6 []string
	for _, addr := range addrs {
		ip := net.ParseIP(addr)
		if ip == nil {
			continue
		}
		if ip.To4() != nil {
			v4 = append(v4, ip.String())
		} else {
			v6 = append(v6, ip.String())
		}
	}
	out := append(v4, v6...)
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

// hint a felderítési tippek közös típusa.
type hint = discovery.Hint

func (a *App) saveHint(h hint) {
	b, _ := json.Marshal(h)
	_ = os.MkdirAll(a.Paths.CacheDir, 0o755)
	f, err := os.OpenFile(a.Paths.CacheDir+"/hints.jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func (a *App) Hints() []hint {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]hint(nil), a.hints...)
}

func splitHostPort(raw string) (string, int) {
	raw = trim(raw)
	if raw == "" {
		return "", 0
	}
	if raw[0] == '[' {
		if end := indexByte(raw, ']'); end > 0 {
			host := raw[1:end]
			if len(raw) > end+1 && raw[end+1] == ':' {
				if port := parsePort(raw[end+2:]); port > 0 {
					return host, port
				}
			}
			return host, 0
		}
	}
	if countByte(raw, ':') > 1 {
		// Zárójel nélküli IPv6 cím: nincs benne port.
		return raw, 0
	}
	if i := lastIndex(raw, ':'); i > 0 && i < len(raw)-1 {
		if port := parsePort(raw[i+1:]); port > 0 {
			return trim(raw[:i]), port
		}
	}
	return raw, 0
}

func parsePort(s string) int {
	if s == "" || len(s) > 5 {
		return 0
	}
	port := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0
		}
		port = port*10 + int(s[i]-'0')
	}
	if port < 1 || port > 65535 {
		return 0
	}
	return port
}

func countByte(s string, b byte) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			n++
		}
	}
	return n
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func trim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\n' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

func lastIndex(s string, b byte) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == b {
			return i
		}
	}
	return -1
}
