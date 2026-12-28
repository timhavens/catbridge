package main

import (
	"encoding/binary"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

var (
	tcpTable  = syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	imageName = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")
)

// who is the program at the other end of a connection from this PC, by its file's name.
func who(c net.Conn) string {
	far, ok := c.RemoteAddr().(*net.TCPAddr)
	if !ok || far.IP.To4() == nil {
		return ""
	}
	size := uint32(64 << 10)
	for range 4 {
		buf := make([]byte, size)
		const ipv4, ownerConnections = 2, 4
		r, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, ipv4, ownerConnections, 0)
		if r == uintptr(syscall.ERROR_INSUFFICIENT_BUFFER) {
			size += 4096
			continue
		}
		if r != 0 {
			return ""
		}
		// Rows of state, address, port, far address, far port, process. Ports are the network's way about.
		n := int(binary.LittleEndian.Uint32(buf))
		for i := 0; i < n && 4+24*(i+1) <= len(buf); i++ {
			row := buf[4+24*i:]
			if net.IP(row[4:8]).Equal(far.IP) && int(binary.BigEndian.Uint16(row[8:])) == far.Port {
				return processName(binary.LittleEndian.Uint32(row[20:]))
			}
		}
		return ""
	}
	return ""
}

func processName(pid uint32) string {
	const limited = 0x1000
	h, err := syscall.OpenProcess(limited, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	name := make([]uint16, 1024)
	n := uint32(len(name))
	if r, _, _ := imageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(name[:n]))
}

// pageWindow is Edge's window with the page, 0 without one.
func pageWindow(title string) uintptr {
	class, _ := syscall.UTF16PtrFromString("Chrome_WidgetWin_1")
	name, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)))
	return h
}

// notFull waits for the new window, and takes it out of full size if Edge had it so last
// time. The page then makes it as large as its contents, but can't do this itself.
func notFull(title string) {
	for range 40 {
		if h := pageWindow(title); h != 0 {
			if r, _, _ := isZoomed.Call(h); r != 0 {
				showWindow.Call(h, 9)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// openWindow shows the page in a window of its own with Edge, which Windows has, or
// else in the usual browser. One that is open already, also from the last run, is brought to the front.
func openWindow(url, title string) error {
	go taskbar(title)
	if h := pageWindow(title); h != 0 {
		if r, _, _ := isIconic.Call(h); r != 0 {
			showWindow.Call(h, 9) // as it was
		}
		setForeground.Call(h)
		return nil
	}
	for _, edge := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		edge := filepath.Join(os.Getenv(edge), "Microsoft", "Edge", "Application", "msedge.exe")
		if exec.Command(edge, "--app="+url, "--window-size=760,860").Start() == nil {
			notFull(title)
			return nil
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
