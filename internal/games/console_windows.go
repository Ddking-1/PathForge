//go:build windows

package games

import (
	"syscall"
	"unsafe"
)

var setConsoleTitleProc = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleTitleW")

func setConsoleTitle(title string) {
	p, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _, _ = setConsoleTitleProc.Call(uintptr(unsafe.Pointer(p)))
}
