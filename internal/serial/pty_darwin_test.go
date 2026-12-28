package serial

import (
	"bytes"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

func speed(t *syscall.Termios) uint64 { return t.Ospeed }

func pty(t *testing.T) (*os.File, string) {
	f, fd := master(t)
	var name [128]byte
	for what, with := range map[uintptr]unsafe.Pointer{syscall.TIOCPTYGRANT: nil, syscall.TIOCPTYUNLK: nil, syscall.TIOCPTYGNAME: unsafe.Pointer(&name)} {
		if err := ioctl(fd, what, with); err != nil {
			t.Fatal(err)
		}
	}
	n, _, _ := bytes.Cut(name[:], []byte{0})
	return f, string(n)
}
