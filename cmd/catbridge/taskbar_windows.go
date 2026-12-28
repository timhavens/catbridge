package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// The window is one of Edge's, so the taskbar takes it for Edge: under its icon, and a pin
// of it would start Edge. Windows lets a window say what it is of, and how that is started.

var (
	windowStore = shell32.NewProc("SHGetPropertyStoreForWindow")
	comBegin    = syscall.NewLazyDLL("ole32.dll").NewProc("CoInitializeEx")
	comEnd      = syscall.NewLazyDLL("ole32.dll").NewProc("CoUninitialize")
)

type propertyStore struct{ calls *[8]uintptr }

type propertyKey struct {
	set syscall.GUID
	id  uint32
}

type propertyText struct {
	kind uint16
	_    [3]uint16
	text *uint16
	_    uintptr
}

// taskbar has the window of that title stand for this program, once it is there.
func taskbar(title string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	icon := filepath.Join(filepath.Dir(exe), "catbridge.ico")
	if want := iconFile(); !sameFile(icon, want) {
		os.WriteFile(icon, want, 0o644)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	comBegin.Call(0, 2)
	defer comEnd.Call()
	for range 60 {
		if h := pageWindow(title); h != 0 {
			own := [][2]string{{"2", `"` + exe + `"`}, {"3", icon + ",0"}, {"4", "CAT Bridge"}, {"5", "CATBridge"}} // the last is what makes it count
			if err := windowIs(h, own); err != nil {
				fmt.Fprintln(os.Stderr, "The taskbar's icon:", err)
			}
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func sameFile(file string, want []byte) bool {
	b, err := os.ReadFile(file)
	return err == nil && bytes.Equal(b, want)
}

func windowIs(h uintptr, own [][2]string) error {
	store := syscall.GUID{Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446, Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}
	var s *propertyStore
	if r, _, _ := windowStore.Call(h, uintptr(unsafe.Pointer(&store)), uintptr(unsafe.Pointer(&s))); r != 0 || s == nil {
		return fmt.Errorf("error %#x", r)
	}
	self := uintptr(unsafe.Pointer(s))
	defer syscall.SyscallN(s.calls[2], self)
	for _, v := range own {
		text, err := syscall.UTF16PtrFromString(v[1])
		if err != nil {
			return err
		}
		key := propertyKey{syscall.GUID{Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39, Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}, uint32(v[0][0] - '0')}
		value := propertyText{kind: 31, text: text}
		if r, _, _ := syscall.SyscallN(s.calls[6], self, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value))); int32(r) < 0 {
			return fmt.Errorf("error %#x", r)
		}
	}
	syscall.SyscallN(s.calls[7], self)
	return nil
}
