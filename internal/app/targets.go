package app

import "net"

// addSweepTarget a felderítésbe felveszi a megadott címet, és a /24-es
// alhálózatának gazdagépeit is, hogy a másik hálózaton lévő példányok is
// megtalálhatók legyenek. Csak kimenő, unicast csomagok mennek ki.
func (a *App) addSweepTarget(ip string) {
	v := net.ParseIP(ip)
	if v == nil || v.To4() == nil {
		return
	}
	// Hurok-, link-local és többes küldésű címeket nem kopogtatunk.
	if v.IsLoopback() || v.IsUnspecified() || v.IsMulticast() || v.IsLinkLocalUnicast() {
		return
	}
	a.mu.RLock()
	d := a.discovery
	a.mu.RUnlock()
	if d == nil {
		return
	}
	d.AddTarget(ip)
	// Ha a cím helyi alhálózaton van, a helyi kopogtatás már lefedi.
	for _, s := range localSubnets() {
		if _, n, err := net.ParseCIDR(s); err == nil && n.Contains(v) {
			return
		}
	}
	// Távoli alhálózat: a /24-es tartományát is felvesszük, hogy a szomszédos
	// hálózat példányai is megtalálhatók legyenek.
	b := v.To4()
	for i := 1; i < 255; i++ {
		d.AddTarget(net.IPv4(b[0], b[1], b[2], byte(i)).String())
	}
}
