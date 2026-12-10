package app

import (
	"net"
)

// netListenUDP egy UDP socketet nyit a megadott porton (0.0.0.0), hogy a
// port szabad-e, kiderüljön. A hívó azonnal bezárja.
func netListenUDP(port int) (net.PacketConn, error) {
	return net.ListenPacket("udp4", "0.0.0.0:"+itoa(port))
}

// netListenTCP egy TCP figyelőt nyit a megadott porton (0.0.0.0).
func netListenTCP(port int) (net.Listener, error) {
	return net.Listen("tcp4", "0.0.0.0:"+itoa(port))
}

// NetModeNow az aktuális hálózati mód (off/udp/full).
func (a *App) NetModeNow() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.netMode == "" {
		return NetFull
	}
	return a.netMode
}
