//go:build linux || darwin

package serial

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"syscall"
	"unsafe"
)

var (
	portName = regexp.MustCompile(`^/dev/([A-Za-z0-9_][A-Za-z0-9_.:+@-]*/)*[A-Za-z0-9_][A-Za-z0-9_.:+@-]*$`)
	errName  = errors.New("the port has to be as this computer names it, " + example)
)

// Port is an open one.
type Port struct{ *os.File }

// Close lets others open it again. A port that the system keeps, as made-up ones are, would stay shut to them.
func (p *Port) Close() error {
	ioctl(int(p.Fd()), syscall.TIOCNXCL, nil)
	return p.File.Close()
}

func ioctl(fd int, what uintptr, with unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), what, uintptr(with)); e != 0 {
		return e
	}
	return nil
}

// Open opens a port. Opening one can disturb what is on it, so it is only for a port the
// operator named. The system itself raises RTS and DTR as a port opens; they are switched
// off right after, which no program can do sooner.
func Open(name string, baud int, rts bool) (*Port, error) {
	if err := Check(name, baud); err != nil {
		return nil, err
	}
	// Without O_NONBLOCK it could wait for a modem's carrier.
	fd, err := syscall.Open(name, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	switch {
	case errors.Is(err, syscall.EBUSY):
		return nil, taken(name)
	case errors.Is(err, syscall.EACCES):
		return nil, fmt.Errorf("you aren't allowed to use %s%s", name, allow)
	case errors.Is(err, syscall.ENOENT):
		return nil, fmt.Errorf("there is no %s: is the cable plugged in?", name)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := setUp(fd, baud, rts); err != nil {
		syscall.Close(fd)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, taken(name)
		}
		return nil, fmt.Errorf("%s can't be set up: %w", name, err)
	}
	return &Port{os.NewFile(uintptr(fd), name)}, nil
}

func taken(name string) error { return fmt.Errorf("another program has %s: close it first", name) }

func setUp(fd, baud int, rts bool) error {
	off, on := int32(syscall.TIOCM_DTR|syscall.TIOCM_RTS), int32(syscall.TIOCM_RTS)
	if rts {
		off = syscall.TIOCM_DTR
	}
	// A port that hasn't these lines says so. One that has them has to do as it is told.
	lines := func(what uintptr, which *int32) error {
		err := ioctl(fd, what, unsafe.Pointer(which))
		if errors.Is(err, syscall.ENOTTY) || errors.Is(err, syscall.EINVAL) {
			return nil
		}
		return err
	}
	if err := lines(syscall.TIOCMBIC, &off); err != nil {
		return err
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	if err := ioctl(fd, syscall.TIOCEXCL, nil); err != nil { // nobody else can open it now
		return err
	}
	var t syscall.Termios
	if err := ioctl(fd, getTermios, unsafe.Pointer(&t)); err != nil {
		return err
	}
	// Nothing is changed on the way, there is no handshake, and closing doesn't touch the lines.
	t.Iflag, t.Oflag, t.Lflag = syscall.IGNPAR, 0, 0
	t.Cflag = syscall.CS8 | syscall.CSTOPB | syscall.CREAD | syscall.CLOCAL // two stop bits, as the manual has it
	setSpeed(&t, baud)
	t.Cc[syscall.VMIN], t.Cc[syscall.VTIME] = 0, 1 // a read ends 0.1 s after nothing came
	if err := ioctl(fd, setTermios, unsafe.Pointer(&t)); err != nil {
		return err
	}
	if rts {
		if err := lines(syscall.TIOCMBIS, &on); err != nil {
			return err
		}
	}
	return syscall.SetNonblock(fd, false)
}
