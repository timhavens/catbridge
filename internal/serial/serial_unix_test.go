//go:build linux || darwin

package serial

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// A made-up port, with this test at its other end. No real one is opened.
func TestOpen(t *testing.T) {
	far, name := pty(t)
	if _, err := Open("/dev/no-such-port", 9600, false); err == nil || !strings.Contains(err.Error(), "there is no") {
		t.Error(err)
	}
	p, err := Open(name, 4800, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(name, 4800, false); err == nil || !strings.Contains(err.Error(), "another program has") {
		t.Error("opened twice:", err)
	}
	var is, want syscall.Termios
	if err := ioctl(int(p.Fd()), getTermios, unsafe.Pointer(&is)); err != nil {
		t.Fatal(err)
	}
	if setSpeed(&want, 4800); speed(&is) != speed(&want) {
		t.Error("speed", speed(&is))
	}
	buf := make([]byte, 99)
	if _, err := p.Write([]byte("ID;\n")); err != nil {
		t.Fatal(err)
	}
	if n, _ := far.Read(buf); string(buf[:n]) != "ID;\n" {
		t.Errorf("%q", buf[:n])
	}
	far.Write([]byte("ID0362;\r\x03\x11"))
	time.Sleep(20 * time.Millisecond)
	if n, _ := p.Read(buf); string(buf[:n]) != "ID0362;\r\x03\x11" {
		t.Errorf("%q", buf[:n])
	}
	start := time.Now()
	if n, _ := p.Read(buf); n != 0 || time.Since(start) < 50*time.Millisecond || time.Since(start) > time.Second {
		t.Error("a silent port:", n, time.Since(start))
	}
	p.Close()
	if p, err = Open(name, 9600, true); err != nil {
		t.Fatal("it wasn't given back:", err)
	}
	p.Close()
}

func TestCheck(t *testing.T) {
	for _, n := range []string{"", "/dev/", "COM3", "ttyUSB0", "/dev/../etc/passwd", "/dev/ttyUSB0 ", "/dev/a//b", "/dev/a\n", "/etc/passwd", "/dev/-r"} {
		if Check(n, 9600) == nil {
			t.Errorf("%q", n)
		}
	}
	for _, n := range []string{"/dev/ttyUSB0", "/dev/cu.usbserial-1410", "/dev/serial/by-id/usb-FTDI_FT232R_USB_UART_A1-if00-port0"} {
		if err := Check(n, 9600); err != nil {
			t.Error(n, err)
		}
	}
	if Check("/dev/ttyUSB0", 9601) == nil {
		t.Error("9601 baud")
	}
}

func master(t *testing.T) (*os.File, int) {
	t.Helper()
	fd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no made-up ports here:", err)
	}
	f := os.NewFile(uintptr(fd), "ptmx")
	t.Cleanup(func() { f.Close() })
	return f, fd
}
