package main

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	registerClass   = user32.NewProc("RegisterClassExW")
	createWindow    = user32.NewProc("CreateWindowExW")
	defWindowProc   = user32.NewProc("DefWindowProcW")
	getMessage      = user32.NewProc("GetMessageW")
	dispatchMessage = user32.NewProc("DispatchMessageW")
	postMessage     = user32.NewProc("PostMessageW")
	registerMessage = user32.NewProc("RegisterWindowMessageW")
	createMenu      = user32.NewProc("CreatePopupMenu")
	appendMenu      = user32.NewProc("AppendMenuW")
	trackMenu       = user32.NewProc("TrackPopupMenu")
	destroyMenu     = user32.NewProc("DestroyMenu")
	setForeground   = user32.NewProc("SetForegroundWindow")
	findWindow      = user32.NewProc("FindWindowW")
	isIconic        = user32.NewProc("IsIconic")
	isZoomed        = user32.NewProc("IsZoomed")
	showWindow      = user32.NewProc("ShowWindow")
	getCursor       = user32.NewProc("GetCursorPos")
	makeIcon        = user32.NewProc("CreateIconFromResourceEx")
	messageBox      = user32.NewProc("MessageBoxW")
	notifyIcon      = shell32.NewProc("Shell_NotifyIconW")
	moduleHandle    = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmClose      = 0x10
	wmEndSession = 0x16
	wmLeftUp     = 0x202
	wmRightUp    = 0x205
	wmTray       = 0x8001
	wmChanged    = 0x8002 // what the icon shows
)

type notifyData struct {
	size             uint32
	wnd              uintptr
	id, flags, msg   uint32
	icon             uintptr
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	version          uint32
	infoTitle        [64]uint16
	infoFlags        uint32
	guid             [16]byte
	balloon          uintptr
}

type windowClass struct {
	size, style        uint32
	proc               uintptr
	clsExtra, wndExtra int32
	instance           uintptr
	icon, cursor, back uintptr
	menu, name         *uint16
	small              uintptr
}

type message struct {
	wnd            uintptr
	msg            uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

// tray shows the icon by the clock until quit is closed, or calls stop when Quit is chosen
// there. state gives what to show: a text, whether the radio answers, whether it transmits.
func tray(state func() (string, bool, bool), show, stop func(), quit <-chan struct{}) error {
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // a window's messages come to the thread that made it
		wnd, err := trayWindow(state, show, stop)
		ready <- err
		if err != nil {
			return
		}
		go func() {
			last := ""
			for {
				text, on, tx := state()
				if key := text + map[bool]string{true: "1"}[on] + map[bool]string{true: "T"}[tx]; key != last {
					last = key
					postMessage.Call(wnd, wmChanged, 0, 0)
				}
				select {
				case <-quit:
					return
				case <-time.After(300 * time.Millisecond):
				}
			}
		}()
		var m message
		for {
			if r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
				return
			}
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return <-ready
}

// trayGone takes the icon away, which Windows leaves there until the mouse is over it.
var trayGone = func() {}

func trayWindow(state func() (string, bool, bool), show, stop func()) (uintptr, error) {
	icons := map[[2]bool]uintptr{}
	for k, c := range map[[2]bool][]byte{{false, false}: iconPNG(32, iconOff), {true, false}: iconPNG(32, iconOn), {true, true}: iconPNG(32, iconTX)} {
		h, _, err := makeIcon.Call(uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)), 1, 0x30000, 32, 32, 0)
		if h == 0 {
			return 0, err
		}
		icons[k] = h
	}
	d := &notifyData{id: 1, msg: wmTray}
	d.size = uint32(unsafe.Sizeof(*d))
	give := func(how uintptr) {
		text, on, tx := state()
		tip, _ := syscall.UTF16FromString(text)
		d.tip = [128]uint16{}
		copy(d.tip[:127], tip)
		d.flags, d.icon = 1|2|4, icons[[2]bool{on, on && tx}] // message, icon, tip
		if ok, _, _ := notifyIcon.Call(how, uintptr(unsafe.Pointer(d))); ok == 0 && how == 1 {
			notifyIcon.Call(0, uintptr(unsafe.Pointer(d))) // it wasn't there: as at sign-in, before the taskbar is
		}
	}
	name, _ := syscall.UTF16PtrFromString("CATBridgeTray")
	title, _ := syscall.UTF16PtrFromString("CAT Bridge")
	created, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	again, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(created)))
	instance, _, _ := moduleHandle.Call(0)
	class := windowClass{instance: instance, name: name}
	class.size = uint32(unsafe.Sizeof(class))
	class.proc = syscall.NewCallback(func(wnd, msg, w, l uintptr) uintptr {
		switch msg {
		case wmTray:
			switch l & 0xffff {
			case wmLeftUp:
				go show()
			case wmRightUp:
				trayMenu(wnd, show, stop)
			}
			return 0
		case wmChanged:
			give(1)
			return 0
		case again: // Explorer started afresh, and has no icon of anybody
			give(0)
			return 0
		case wmClose:
			go stop()
			return 0
		case wmEndSession:
			if w != 0 {
				stop()
			}
			return 0
		}
		r, _, _ := defWindowProc.Call(wnd, msg, w, l)
		return r
	})
	if r, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return 0, err
	}
	wnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if wnd == 0 {
		return 0, err
	}
	d.wnd = wnd
	give(0)
	gone := *d
	trayGone = func() { notifyIcon.Call(2, uintptr(unsafe.Pointer(&gone))) }
	return wnd, nil
}

func trayMenu(wnd uintptr, show, stop func()) {
	menu, _, _ := createMenu.Call()
	defer destroyMenu.Call(menu)
	for i, s := range []string{"Open CAT Bridge", "Quit CAT Bridge"} {
		p, _ := syscall.UTF16PtrFromString(s)
		appendMenu.Call(menu, 0, uintptr(i+1), uintptr(unsafe.Pointer(p)))
	}
	var at [2]int32
	getCursor.Call(uintptr(unsafe.Pointer(&at)))
	setForeground.Call(wnd)                                                                     // or it stays when clicked elsewhere
	n, _, _ := trackMenu.Call(menu, 0x100|0x80|0x20, uintptr(at[0]), uintptr(at[1]), 0, wnd, 0) // the answer is what was chosen
	switch n {
	case 1:
		go show()
	case 2:
		go stop()
	}
}

// tell says why it didn't start: in a box when there is no console, as from a shortcut.
func tell(err error) {
	if h, e := syscall.GetStdHandle(syscall.STD_ERROR_HANDLE); e == nil && h != 0 && h != syscall.InvalidHandle {
		if _, e := os.Stderr.WriteString(err.Error() + "\n"); e == nil {
			return
		}
	}
	s, e := syscall.UTF16PtrFromString(err.Error())
	if e != nil {
		s, _ = syscall.UTF16PtrFromString(errors.New("it couldn't start").Error())
	}
	title, _ := syscall.UTF16PtrFromString("CAT Bridge")
	messageBox.Call(0, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(title)), 0x30)
}
