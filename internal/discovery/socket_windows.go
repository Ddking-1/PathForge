//go:build windows

package discovery

import (
	"context"
	"net"
	"syscall"
)

const (
	soReuseAddr     = 0x0004
	soBroadcast     = 0x0020
	ipProtoIP       = 0
	ipAddMembership = 12
)

func reuseControl(network, address string, c syscall.RawConn) error {
	var serr error
	err := c.Control(func(fd uintptr) {
		serr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, soReuseAddr, 1)
	})
	if err != nil {
		return err
	}
	return serr
}

func listenReuse4(port int) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: reuseControl}
	pc, err := lc.ListenPacket(context.Background(), "udp4", net.JoinHostPort("0.0.0.0", itoa(port)))
	if err != nil {
		return nil, err
	}
	uc, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close()
		return nil, net.ErrClosed
	}
	_ = uc.SetReadBuffer(1 << 20)
	_ = uc.SetWriteBuffer(1 << 20)
	rc, err := uc.SyscallConn()
	if err == nil {
		_ = rc.Control(func(fd uintptr) {
			_ = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, soBroadcast, 1)
		})
	}
	return uc, nil
}

func listenReuse6(port int) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: reuseControl}
	pc, err := lc.ListenPacket(context.Background(), "udp6", net.JoinHostPort("::", itoa(port)))
	if err != nil {
		return nil, err
	}
	uc, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close()
		return nil, net.ErrClosed
	}
	_ = uc.SetReadBuffer(1 << 20)
	return uc, nil
}

// join4 csatlakozik a multicast csoporthoz minden IPv4 interfészen.
func join4(c *net.UDPConn, group [4]byte) error {
	rc, err := c.SyscallConn()
	if err != nil {
		return err
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	var firstErr error
	joined := 0
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ip, _, err := net.ParseCIDR(a.String())
			if err != nil || ip.To4() == nil {
				continue
			}
			mreq := &syscall.IPMreq{Multiaddr: group, Interface: [4]byte{ip.To4()[0], ip.To4()[1], ip.To4()[2], ip.To4()[3]}}
			if err := rc.Control(func(fd uintptr) {
				firstErr = syscall.SetsockoptIPMreq(syscall.Handle(fd), ipProtoIP, ipAddMembership, mreq)
			}); err == nil && firstErr == nil {
				joined++
			}
			break
		}
	}
	if joined == 0 && firstErr != nil {
		return firstErr
	}
	return nil
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [6]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
