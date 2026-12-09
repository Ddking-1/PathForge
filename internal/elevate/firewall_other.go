//go:build !windows

package elevate

import "errors"

// FixFirewall nem-Windows platformon nem értelmezett.
func FixFirewall(exePath string) error {
	return errors.New("tűzfal kezelés ezen a platformon nem támogatott")
}
