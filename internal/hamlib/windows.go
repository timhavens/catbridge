//go:build windows

package hamlib

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

const device, noPort, tail = `\\.\`, "Windows has no %s", ".exe"

const getIt = "Put it in a folder named hamlib beside CAT Bridge; WSJT-X and JTDX have it too"

// places are where rigctl can be, the best first: Hamlib by itself, then what came with WSJT-X or JTDX.
var places = func() (all [][]string) {
	for _, end := range []string{`hamlib*\bin\rigctl.exe`, `WSJT*\bin\rigctl-*.exe`, `WSJT*\*\bin\rigctl-*.exe`, `JTDX*\bin\rigctl-*.exe`, `JTDX*\*\bin\rigctl-*.exe`} {
		var at []string
		for _, p := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("SystemDrive") + `\`} {
			if len(p) > 1 {
				at = append(at, filepath.Join(p, end))
			}
		}
		all = append(all, at)
	}
	return all
}()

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
