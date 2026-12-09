package discovery

import (
	"context"
	"net"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var ipv4Re = regexp.MustCompile(`\b((?:10|127|192\.168|172\.(?:1[6-9]|2[0-9]|3[01])|169\.254)\.\d{1,3}\.\d{1,3})\b`)

// passiveScan azonnali, nulla terhelésű rendszerinformációkat olvas.
func (d *Discovery) passiveScan() {
	defer d.wg.Done()
	d.readDNS()
	if d.ctx.Err() != nil {
		return
	}
	d.readNetstat()
	d.setStatus(func(s *Status) { s.Passive = true })
}

func (d *Discovery) run(command string, args ...string) string {
	ctx, cancel := context.WithTimeout(d.ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, command, args...)
	hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		d.errln(err)
		return ""
	}
	if len(out) > 512*1024 {
		out = out[:512*1024]
	}
	return string(out)
}

func (d *Discovery) readDNS() {
	out := d.run("ipconfig", "/displaydns")
	if out == "" {
		return
	}
	lines := strings.Split(out, "\n")
	var name string
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		lower := strings.ToLower(trim)
		if strings.HasPrefix(lower, "record name") || strings.HasPrefix(lower, "rekord neve") {
			if i := strings.LastIndex(trim, ":"); i >= 0 {
				name = strings.TrimSpace(trim[i+1:])
			}
			continue
		}
		if strings.Contains(lower, "a (host) record") || strings.Contains(lower, "a (gép) rekord") {
			if i := strings.LastIndex(trim, ":"); i >= 0 {
				ip := strings.TrimSpace(trim[i+1:])
				if v := net.ParseIP(ip); v != nil && isPrivate(v) {
					d.addHint(Hint{IP: ip, Name: name, Source: "DNS cache", TS: time.Now().Unix()})
				}
			}
		}
	}
}

func (d *Discovery) readNetstat() {
	out := d.run("netstat", "-n")
	if out == "" {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "ESTABLISHED") && !strings.Contains(line, "ESTABL") {
			continue
		}
		for _, m := range ipv4Re.FindAllString(line, -1) {
			ip := net.ParseIP(m)
			if ip == nil || isPrivate(ip) == false {
				continue
			}
			d.addHint(Hint{IP: m, Source: "netstat", TS: time.Now().Unix()})
		}
	}
}
