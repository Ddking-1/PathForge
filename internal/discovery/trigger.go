package discovery

import (
	"encoding/json"
	"net"
	"time"

	"pathforge/internal/proto"
)

// AnnounceNow azonnal kiküldi a reklámot minden csatornán.
func (d *Discovery) AnnounceNow() { d.announce() }

// QueryMDNS azonnal mDNS lekérdezést küld.
func (d *Discovery) QueryMDNS() { d.sendMDNSQuery() }

// ReadRegistryNow azonnal beolvassa a helyi registryt.
func (d *Discovery) ReadRegistryNow() { d.readRegistry() }

// SendTo célzott unicast reklámot küld a megadott IP-re (manuális tipp).
func (d *Discovery) SendTo(ip string) {
	ann := d.current()
	if ann == nil || ip == "" || net.ParseIP(ip) == nil {
		return
	}
	b, err := json.Marshal(ann)
	if err != nil {
		return
	}
	packet := append([]byte(proto.Magic), b...)
	d.mu.Lock()
	c4 := d.conn4
	d.mu.Unlock()
	if c4 == nil {
		return
	}
	_, _ = c4.WriteToUDP(packet, &net.UDPAddr{IP: net.ParseIP(ip), Port: d.opts.Port})
	d.setStatus(func(s *Status) { s.LastSend = time.Now().Unix() })
}
