package serial

import "syscall"

const (
	example    = "such as /dev/cu.usbserial-1410"
	allow      = ""
	getTermios = syscall.TIOCGETA
	setTermios = syscall.TIOCSETA
)

func setSpeed(t *syscall.Termios, baud int) { t.Ispeed, t.Ospeed = uint64(baud), uint64(baud) }
