//go:build windows

package elevate

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

var (
	shell32  = syscall.NewLazyDLL("shell32.dll")
	procExec = shell32.NewProc("ShellExecuteW")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	procFree = kernel32.NewProc("LocalFree")
)

// Supported jelzi, hogy az adott platformon elérhető az emelt szintű indítás.
func Supported() bool { return true }

// Run a megadott programot "runas" igével indítja, azaz a felhasználó
// jóváhagyásával emelt jogosultsággal. Ha a felhasználó elutasítja (UAC),
// hibát ad vissza, amit a hívónak kezelnie kell - a program ettől még fut.
func Run(file string, args []string) error {
	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	exe, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	argLine := syscall.EscapeArg(file)
	if len(args) > 0 {
		argLine = ""
		for i, a := range args {
			if i > 0 {
				argLine += " "
			}
			argLine += syscall.EscapeArg(a)
		}
	}
	params, err := syscall.UTF16PtrFromString(argLine)
	if err != nil {
		return err
	}
	dir, err := syscall.UTF16PtrFromString("")
	if err != nil {
		return err
	}
	ret, _, _ := procExec.Call(
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(exe)),
		uintptr(unsafe.Pointer(params)),
		uintptr(unsafe.Pointer(dir)),
		1, // SW_SHOWNORMAL
	)
	// ShellExecuteW > 32 esetén siker.
	if ret <= 32 {
		switch ret {
		case 5:
			return errors.New("a felhasználó elutasította az emelt szintű indítást (UAC)")
		case 1223:
			return errors.New("az emelt szintű indítás megszakítva (UAC)")
		default:
			return fmt.Errorf("emelt szintű indítás sikertelen (kód: %d)", ret)
		}
	}
	return nil
}
