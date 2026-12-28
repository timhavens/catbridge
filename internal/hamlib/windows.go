//go:build windows

package hamlib

import (
	"os/exec"
	"syscall"
	"unsafe"
)

func hide(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // no console window
}

// portThere is whether Windows has a port of that name. It opens nothing.
func portThere(name string) bool {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	buf := make([]uint16, 1024)
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("QueryDosDeviceW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return n != 0
}
