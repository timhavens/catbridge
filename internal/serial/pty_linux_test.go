package serial

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

// speed is among the flags here.
func speed(t *syscall.Termios) uint32 { return t.Cflag & 0x100f }

func pty(t *testing.T) (*os.File, string) {
	f, fd := master(t)
	var lock, n int32
	if err := ioctl(fd, syscall.TIOCSPTLCK, unsafe.Pointer(&lock)); err != nil {
		t.Fatal(err)
	}
	if err := ioctl(fd, syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		t.Fatal(err)
	}
	return f, fmt.Sprintf("/dev/pts/%d", n)
}
