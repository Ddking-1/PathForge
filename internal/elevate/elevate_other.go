//go:build !windows

package elevate

import "errors"

// Supported jelzi, hogy az adott platformon elérhető az emelt szintű indítás.
func Supported() bool { return false }

// Run nem-Windows platformon nem támogatott.
func Run(file string, args []string) error {
	return errors.New("emelt szintű indítás ezen a platformon nem támogatott")
}
