//go:build windows

// Package firewall a Windows tűzfal állapotát olvassa ki admin jog nélkül.
// A cél: a program soha ne indítson olyan figyelő portot, amihez a Windows
// rendszergazdai engedélyt kérne. Ha a bejövő forgalom nincs engedélyezve,
// a PathForge csendben, kérés nélkül passzív módban indul.
package firewall

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Status a tűzfal állapota ehhez a programhoz.
type Status string

const (
	// Allowed: van érvényes bejövő engedély a programnak.
	Allowed Status = "allowed"
	// Blocked: van tiltó szabály a programra (a felhasználó korábban elutasította).
	Blocked Status = "blocked"
	// Unknown: nincs szabály, ezért az első figyelő port engedélykérést indítana.
	Unknown Status = "unknown"
	// Disabled: a tűzfal ki van kapcsolva, nincs korlátozás.
	Disabled Status = "disabled"
)

const rulesKey = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`

// Inspect megmondja, hogy a megadott program indíthat-e figyelő portot
// anélkül, hogy a Windows engedélyt kérne. Csak olvas, nem módosít semmit.
func Inspect(exePath string) Status {
	if exePath == "" {
		return Unknown
	}
	exe, err := filepath.Abs(exePath)
	if err != nil {
		return Unknown
	}
	if FirewallOff() {
		return Disabled
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, rulesKey, registry.QUERY_VALUE)
	if err != nil {
		return Unknown
	}
	defer k.Close()
	names, err := k.ReadValueNames(0)
	if err != nil {
		return Unknown
	}
	allowed := false
	for _, name := range names {
		raw, _, err := k.GetStringValue(name)
		if err != nil {
			continue
		}
		rule := parseRule(raw)
		if !rule.active || rule.dir != "In" {
			continue
		}
		if rule.program == "" || !samePath(rule.program, exe) {
			continue
		}
		switch rule.action {
		case "Block":
			// A tiltó szabály mindig erősebb, mint az engedélyező.
			return Blocked
		case "Allow":
			if rule.localPortAny() {
				allowed = true
			}
		}
	}
	if allowed {
		return Allowed
	}
	return Unknown
}

// FirewallOff igaz, ha minden profilban ki van kapcsolva a tűzfal.
func FirewallOff() bool {
	profiles := []string{"DomainProfile", "StandardProfile", "PublicProfile"}
	off := 0
	for _, p := range profiles {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE,
			`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\`+p,
			registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		v, _, err := k.GetIntegerValue("EnableFirewall")
		k.Close()
		if err != nil {
			return false
		}
		if v == 0 {
			off++
		}
	}
	return off == len(profiles)
}

type rule struct {
	action  string
	active  bool
	dir     string
	program string
	proto   string
	lport   string
}

func (r rule) localPortAny() bool {
	if r.lport == "" || r.lport == "Any" || r.lport == "*" {
		return true
	}
	return false
}

func parseRule(raw string) rule {
	var r rule
	for _, field := range strings.Split(raw, "|") {
		switch {
		case strings.HasPrefix(field, "Action="):
			r.action = strings.TrimPrefix(field, "Action=")
		case strings.HasPrefix(field, "Active="):
			r.active = strings.EqualFold(strings.TrimPrefix(field, "Active="), "TRUE")
		case strings.HasPrefix(field, "Dir="):
			r.dir = strings.TrimPrefix(field, "Dir=")
		case strings.HasPrefix(field, "App="):
			r.program = expandEnv(strings.TrimPrefix(field, "App="))
		case strings.HasPrefix(field, "Protocol="):
			r.proto = strings.TrimPrefix(field, "Protocol=")
		case strings.HasPrefix(field, "LPort="):
			r.lport = strings.TrimPrefix(field, "LPort=")
		}
	}
	return r
}

// expandEnv a registry-ban használt %Változó% alakot oldja fel.
func expandEnv(v string) string {
	if !strings.Contains(v, "%") {
		return v
	}
	return os.Expand(v, func(name string) string {
		// A registry néha rövid nevet használ (SystemRoot).
		if val, ok := os.LookupEnv(name); ok {
			return val
		}
		if strings.EqualFold(name, "SystemRoot") {
			if val, ok := os.LookupEnv("SystemRoot"); ok {
				return val
			}
		}
		return "%" + name + "%"
	})
}

func samePath(a, b string) bool {
	ca, errA := filepath.Abs(filepath.Clean(a))
	cb, errB := filepath.Abs(filepath.Clean(b))
	if errA != nil || errB != nil {
		return strings.EqualFold(a, b)
	}
	return strings.EqualFold(ca, cb)
}

// Describe rövid, emberi magyarázat a felületnek.
func Describe(s Status) string {
	switch s {
	case Allowed:
		return "A Windows tűzfal engedi a bejövő forgalmat."
	case Blocked:
		return "A Windows tűzfal tiltja a bejövő forgalmat ehhez a programhoz (korábban elutasítva)."
	case Disabled:
		return "A Windows tűzfal ki van kapcsolva, nincs korlátozás."
	default:
		return "A Windows tűzfal még nem engedélyezte a bejövő forgalmat ehhez a programhoz."
	}
}
