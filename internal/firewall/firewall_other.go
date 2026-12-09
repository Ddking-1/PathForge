//go:build !windows

// Package firewall a Windows tűzfal állapotát olvassa ki admin jog nélkül.
// Nem Windows platformon nincs ilyen korlátozás.
package firewall

import "strings"

// Status a tűzfal állapota ehhez a programhoz.
type Status string

const (
	Allowed  Status = "allowed"
	Blocked  Status = "blocked"
	Unknown  Status = "unknown"
	Disabled Status = "disabled"
)

// Inspect nem Windows platformon mindig engedélyezett.
func Inspect(exePath string) Status { return Disabled }

// FirewallOff nem Windows platformon igaz.
func FirewallOff() bool { return true }

// Describe rövid magyarázat a felületnek.
func Describe(s Status) string {
	if s == Disabled {
		return "Ezen a platformon nincs tűzfal korlátozás."
	}
	return strings.TrimSpace(string(s))
}
