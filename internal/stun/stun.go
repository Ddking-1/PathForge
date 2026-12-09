// Package stun egy egyszerű STUN Binding klienst tartalmaz a publikus cím felderítéséhez.
package stun

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

const (
	magicCookie  = 0x2112A442
	bindingReq   = 0x0001
	bindingResp  = 0x0101
	attrMapped   = 0x0001
	attrXorMap   = 0x0020
	attrChanged  = 0x0005
	attrSoftware = 0x8022
)

// Servers a beépített nyilvános STUN kiszolgálók.
var Servers = []string{
	"stun.l.google.com:19302",
	"stun1.l.google.com:19302",
	"stun.cloudflare.com:3478",
	"stun.nextcloud.com:3478",
}

// Result a STUN válaszból kinyert publikus végpont.
type Result struct {
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	Server string `json:"server"`
	NAT    string `json:"nat,omitempty"`
}

// Query párhuzamosan kérdez több STUN szervert, és az első érvényes választ adja.
func Query(ctx context.Context, perServer time.Duration) (Result, error) {
	if perServer <= 0 {
		perServer = 2 * time.Second
	}
	type outcome struct {
		res Result
		err error
	}
	ch := make(chan outcome, len(Servers))
	for _, server := range Servers {
		go func(server string) {
			sctx, cancel := context.WithTimeout(ctx, perServer)
			defer cancel()
			res, err := queryOne(sctx, server)
			ch <- outcome{res, err}
		}(server)
	}
	var lastErr error
	for range Servers {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case out := <-ch:
			if out.err == nil {
				return out.res, nil
			}
			lastErr = out.err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("egyetlen STUN szerver sem válaszolt")
	}
	return Result{}, lastErr
}

func queryOne(ctx context.Context, server string) (Result, error) {
	raddr, err := net.ResolveUDPAddr("udp4", server)
	if err != nil {
		return Result{}, err
	}
	conn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return Result{}, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	var txID [12]byte
	if _, err := rand.Read(txID[:]); err != nil {
		return Result{}, err
	}
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], bindingReq)
	binary.BigEndian.PutUint16(req[2:], 0)
	binary.BigEndian.PutUint32(req[4:], magicCookie)
	copy(req[8:], txID[:])
	if _, err := conn.Write(req); err != nil {
		return Result{}, err
	}
	buf := make([]byte, 1500)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return Result{}, err
		}
		res, err := parseResponse(buf[:n], txID)
		if err != nil {
			continue
		}
		res.Server = server
		return res, nil
	}
}

func parseResponse(b []byte, txID [12]byte) (Result, error) {
	if len(b) < 20 {
		return Result{}, errors.New("rövid STUN válasz")
	}
	if binary.BigEndian.Uint16(b[0:]) != bindingResp {
		return Result{}, errors.New("nem STUN Binding válasz")
	}
	if binary.BigEndian.Uint32(b[4:]) != magicCookie {
		return Result{}, errors.New("hibás STUN cookie")
	}
	for i := 0; i < 12; i++ {
		if b[8+i] != txID[i] {
			return Result{}, errors.New("hibás STUN tranzakció")
		}
	}
	length := int(binary.BigEndian.Uint16(b[2:]))
	if 20+length > len(b) {
		length = len(b) - 20
	}
	off := 20
	var res Result
	for off+4 <= 20+length {
		typ := binary.BigEndian.Uint16(b[off:])
		alen := int(binary.BigEndian.Uint16(b[off+2:]))
		off += 4
		if off+alen > len(b) {
			break
		}
		val := b[off : off+alen]
		switch typ {
		case attrXorMap:
			if len(val) >= 20 {
				port := int(binary.BigEndian.Uint16(val[2:]) ^ 0x2112)
				ip := make(net.IP, 16)
				mask := make([]byte, 16)
				binary.BigEndian.PutUint32(mask[0:], magicCookie)
				copy(mask[4:], txID[:])
				for i := 0; i < 16; i++ {
					ip[i] = val[4+i] ^ mask[i]
				}
				res.IP = ip.String()
				res.Port = port
			} else if len(val) >= 8 {
				port := int(binary.BigEndian.Uint16(val[2:]) ^ 0x2112)
				ip := make(net.IP, 4)
				cookie := make([]byte, 4)
				binary.BigEndian.PutUint32(cookie, magicCookie)
				for i := 0; i < 4; i++ {
					ip[i] = val[4+i] ^ cookie[i]
				}
				res.IP = ip.String()
				res.Port = port
			}
		case attrMapped:
			if len(val) >= 8 {
				port := int(binary.BigEndian.Uint16(val[2:]))
				ip := net.IPv4(val[4], val[5], val[6], val[7])
				if res.IP == "" {
					res.IP = ip.String()
					res.Port = port
				}
			}
		}
		off += alen
		if alen%4 != 0 {
			off += 4 - alen%4
		}
	}
	if res.IP == "" || res.Port == 0 {
		return Result{}, errors.New("a STUN válasz nem tartalmaz leképezett címet")
	}
	res.NAT = classify(res.IP)
	return res, nil
}

func classify(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return "ismeretlen"
	}
	if parsed.IsPrivate() || parsed.IsLoopback() || parsed.IsLinkLocalUnicast() {
		return "symmetrikus / korlátozott NAT"
	}
	return "nyilvános cím"
}

func init() {
	_ = fmt.Sprintf
	_ = attrChanged
	_ = attrSoftware
}
