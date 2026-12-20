//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// enableVT schaltet im Windows-Konsolenfenster Farbcodes ein (für den QR-Code). Ältere Konsolen: false.
func enableVT() bool {
	k := syscall.NewLazyDLL("kernel32.dll")
	h := uintptr(os.Stdout.Fd())
	var mode uint32
	if r, _, _ := k.NewProc("GetConsoleMode").Call(h, uintptr(unsafe.Pointer(&mode))); r == 0 {
		return false
	}
	r, _, _ := k.NewProc("SetConsoleMode").Call(h, uintptr(mode|0x0004)) // ENABLE_VIRTUAL_TERMINAL_PROCESSING
	return r != 0
}
