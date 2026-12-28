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
	portName = regexp.MustCompile(`^COM[1-9][0-9]{0,2}$`)
	errName  = errors.New("the port has to be as Windows names it, COM and a number")

	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	getCommState    = kernel32.NewProc("GetCommState")
	setCommState    = kernel32.NewProc("SetCommState")
	setCommTimeouts = kernel32.NewProc("SetCommTimeouts")
)

// dcb is Windows' DCB.
type dcb struct {
	size, baud, flags          uint32
	_                          uint16
	xonLim, xoffLim            uint16
	bits, parity, stop         byte
	xon, xoff, err, eof, event byte
	_                          uint16
}

// dcbFlags has only binary mode on, and RTS if wanted. DTR stays off, and no
// handshake touches either.
func dcbFlags(rts bool) uint32 {
	const binary, rtsOn = 1, 1 << 12
	if rts {
		return binary | rtsOn
	}
	return binary
}

// Open opens a port. Opening one can disturb what is on it, so it is only for a port the
// operator named.
func Open(name string, baud int, rts bool) (*os.File, error) {
	if err := Check(name, baud); err != nil {
		return nil, err
	}
	path, err := syscall.UTF16PtrFromString(`\\.\` + name)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	switch {
	case errors.Is(err, syscall.ERROR_ACCESS_DENIED):
		return nil, fmt.Errorf("another program has %s: close Commander and LP-Bridge first", name)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	d := dcb{size: uint32(unsafe.Sizeof(dcb{}))}
	ok, _, err := getCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d)))
	if ok != 0 {
		d.baud, d.flags, d.bits, d.parity, d.stop = uint32(baud), dcbFlags(rts), 8, 0, 2 // two stop bits, as the manual has it
		ok, _, err = setCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d)))
	}
	if ok != 0 {
		wait := [5]uint32{10, 0, 50, 0, 500} // a read ends 50 ms after nothing came
		ok, _, err = setCommTimeouts.Call(uintptr(h), uintptr(unsafe.Pointer(&wait)))
	}
	if ok == 0 {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("%s can't be set up: %w", name, err)
	}
	return os.NewFile(uintptr(h), name), nil
}
