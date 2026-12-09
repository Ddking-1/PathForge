package app

import (
	"net"
)

type nicInfo struct {
	Name  string
	Flags net.Flags
	IPv4  []string
	IPv6  []string
}

const (
	netFlagUp       = net.FlagUp
	netFlagLoopback = net.FlagLoopback
)

func netInterfaces() ([]nicInfo, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]nicInfo, 0, len(ifaces))
	for _, iface := range ifaces {
		info := nicInfo{Name: iface.Name, Flags: iface.Flags}
		addrs, err := iface.Addrs()
		if err != nil {
			out = append(out, info)
			continue
		}
		for _, a := range addrs {
			ip, _, err := net.ParseCIDR(a.String())
			if err != nil || ip == nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				info.IPv4 = append(info.IPv4, v4.String())
			} else {
				info.IPv6 = append(info.IPv6, ip.String())
			}
		}
		out = append(out, info)
	}
	return out, nil
}
