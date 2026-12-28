package serial

import "syscall"

const (
	example    = "such as /dev/ttyUSB0"
	allow      = ". On most systems this lets you: sudo usermod -aG dialout $USER (on Arch: uucp), then log out and in again"
	getTermios = syscall.TCGETS
	setTermios = syscall.TCSETS
)

func setSpeed(t *syscall.Termios, baud int) {
	code := map[int]uint32{1200: syscall.B1200, 2400: syscall.B2400, 4800: syscall.B4800, 9600: syscall.B9600,
		19200: syscall.B19200, 38400: syscall.B38400, 57600: syscall.B57600, 115200: syscall.B115200}[baud]
	t.Cflag |= code
	t.Ispeed, t.Ospeed = code, code
}
