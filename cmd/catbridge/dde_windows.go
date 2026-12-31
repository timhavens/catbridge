package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	ddeInit       = user32.NewProc("DdeInitializeA")
	ddeUninit     = user32.NewProc("DdeUninitialize")
	ddeString     = user32.NewProc("DdeCreateStringHandleA")
	ddeQuery      = user32.NewProc("DdeQueryStringA")
	ddeFree       = user32.NewProc("DdeFreeStringHandle")
	ddeService    = user32.NewProc("DdeNameService")
	ddeData       = user32.NewProc("DdeCreateDataHandle")
	ddeGet        = user32.NewProc("DdeGetData")
	ddePost       = user32.NewProc("DdePostAdvise")
	ddeConnect    = user32.NewProc("DdeConnect")
	ddeSend       = user32.NewProc("DdeClientTransaction")
	ddeDisconnect = user32.NewProc("DdeDisconnect")
	ddeInfo       = user32.NewProc("DdeQueryConvInfo")
	peekMessage   = user32.NewProc("PeekMessageW")
	msgWait       = user32.NewProc("MsgWaitForMultipleObjects")
	windowProcess = user32.NewProc("GetWindowThreadProcessId")
)

const (
	ddeConnectAsk = 0x1062 // the kinds of call that Windows makes
	ddeConnected  = 0x8072
	ddeClosed     = 0x80c2
	ddeAdvise     = 0x1030
	ddeAdviseGive = 0x2022
	ddeRequest    = 0x20b0
	ddeExecute    = 0x4050
	ddeDone       = 0x8080

	ddeText   = 1                      // the only format
	ddeSilent = 3 * time.Second        // a radio that says nothing for that long isn't there
	ddeLook   = 100 * time.Millisecond // how often what is given is looked at
)

type ddeConvInfo struct { // Windows' CONVINFO
	size                                             uint32
	user, partner, partnerName, service, topic, item uintptr
	format, kind, status, state, last                uint32
	list                                             uintptr
	context                                          [9]uint32
	window, partnerWindow                            uintptr
}

type dde struct {
	b        *bridge
	service  string
	topics   []string
	programs []string // who is told that it is there

	kind  string                                   // for the window
	now   func() (*bridge, map[string]string)      // whose values these are, nil: there are none now
	does  func(b *bridge, p *program, text string) // a command
	again string                                   // the item that is given anew after a command, "": none
	ddeAsked

	inst  uint32
	call  uintptr
	names map[string]uintptr
	up    bool
	convs map[uintptr]*program // conversations others began
	last  map[string]string
	fresh map[string]bool // linked just now: given once unasked
	work  chan func()
}

// serveDDE answers as Commander until quit is closed. The channel it gives is closed when it is gone.
func serveDDE(d *dde, quit <-chan struct{}) (<-chan struct{}, error) {
	ready, gone := make(chan error, 1), make(chan struct{})
	d.names, d.convs, d.work = map[string]uintptr{}, map[uintptr]*program{}, make(chan func(), 64)
	d.fresh = map[string]bool{}
	if d.now == nil {
		d.own()
	}
	go func() {
		defer close(gone)
		runtime.LockOSThread() // all of DDE has to be on the thread that began it
		d.call = syscall.NewCallback(d.called)
		if r, _, _ := ddeInit.Call(uintptr(unsafe.Pointer(&d.inst)), d.call, 0, 0); r != 0 {
			ready <- fmt.Errorf("DDE error %#x", r)
			return
		}
		ready <- nil
		defer ddeUninit.Call(uintptr(d.inst)) // closes what is open
		go func() {                           // the radio is slower than DDE should be kept waiting
			for f := range d.work {
				f()
			}
		}()
		defer close(d.work)
		answered, told := time.Time{}, int64(0)
		for {
			var m message
			for {
				if r, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); r == 0 {
					break
				}
				dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
			}
			select {
			case <-quit:
				d.hangUp()
				return
			default:
			}
			done := d.done.Load() // before the values are read
			if b, items := d.now(); b != nil {
				if b != d.b { // another one's from now on
					d.hangUp()
					d.b = b
				}
				answered = time.Now()
				if d.again == "" || done == d.asked.Load() {
					if d.again != "" && done != told {
						told, d.fresh[d.again] = done, true
					}
					d.give(items)
				}
			} else if d.up && time.Since(answered) > ddeSilent {
				d.hangUp()
			}
			msgWait.Call(0, 0, 0, uintptr(ddeLook/time.Millisecond), 0x4ff)
		}
	}()
	return gone, <-ready
}

// name is DDE's own number for a text.
func (d *dde) name(s string) uintptr {
	h, ok := d.names[s]
	if !ok {
		c := append([]byte(s), 0)
		h, _, _ = ddeString.Call(uintptr(d.inst), uintptr(unsafe.Pointer(&c[0])), 1004) // Windows' own code page
		d.names[s] = h
	}
	return h
}

func (d *dde) text(h uintptr) string {
	c := make([]byte, 256)
	n, _, _ := ddeQuery.Call(uintptr(d.inst), h, uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)), 1004)
	return string(c[:min(int(n), len(c))])
}

// give passes on what changed, and begins the service when it isn't there.
func (d *dde) give(now map[string]string) {
	before := d.last
	d.last = now
	if !d.up {
		d.up = true
		ddeService.Call(uintptr(d.inst), d.name(d.service), 0, 1)
		for _, p := range d.programs {
			d.tell(p)
		}
		return
	}
	for item, value := range now {
		if before[item] == value && !d.fresh[item] {
			continue
		}
		delete(d.fresh, item)
		for _, t := range d.topics {
			ddePost.Call(uintptr(d.inst), d.name(t), d.name(item))
		}
	}
}

// tell has a program that runs already link to this one.
func (d *dde) tell(program string) {
	conv, _, _ := ddeConnect.Call(uintptr(d.inst), d.name(program), d.name("DDEClient"), 0)
	if conv == 0 {
		return // it doesn't run
	}
	c := []byte("000start\x00")
	if r, _, _ := ddeSend.Call(uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)), conv, 0, 0, ddeExecute, 0xffffffff, 0); r == 0 {
		ddeDisconnect.Call(conv)
	}
}

func (d *dde) hangUp() {
	if !d.up {
		return
	}
	d.up = false
	ddeService.Call(uintptr(d.inst), d.name(d.service), 0, 2)
	for conv := range d.convs {
		ddeDisconnect.Call(conv)
		d.left(conv)
	}
}

func (d *dde) left(conv uintptr) {
	if p := d.convs[conv]; p != nil {
		d.b.leaveShort(p)
	}
	delete(d.convs, conv)
}

func (d *dde) called(kind, format, conv, one, two, data, _, _ uintptr) uintptr {
	switch kind {
	case ddeConnectAsk:
		if d.up && strings.EqualFold(d.text(two), d.service) {
			for _, t := range d.topics {
				if strings.EqualFold(d.text(one), t) {
					return 1
				}
			}
		}
	case ddeConnected:
		name := ""
		var info ddeConvInfo
		info.size = uint32(unsafe.Sizeof(info))
		if r, _, _ := ddeInfo.Call(conv, 0xffffffff, uintptr(unsafe.Pointer(&info))); r != 0 {
			var pid uint32
			windowProcess.Call(info.partnerWindow, uintptr(unsafe.Pointer(&pid)))
			name = processName(pid)
		}
		d.convs[conv] = d.b.joinShort(name, d.kind)
	case ddeClosed:
		d.left(conv)
	case ddeAdvise:
		item := strings.ToLower(d.text(two))
		if _, ok := d.last[item]; ok && format == ddeText {
			d.fresh[item] = true
			return 1
		}
	case ddeRequest, ddeAdviseGive:
		item := strings.ToLower(d.text(two))
		value, ok := d.last[item]
		if !ok || format != ddeText {
			return 0
		}
		if p := d.convs[conv]; p != nil && value != "" {
			d.b.note(p, d.text(two), value, false, false)
		}
		c := append([]byte(value), 0)
		h, _, _ := ddeData.Call(uintptr(d.inst), uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)), 0, two, ddeText, 0)
		return h
	case ddeExecute:
		n, _, _ := ddeGet.Call(data, 0, 0, 0)
		p := d.convs[conv]
		if p == nil || n == 0 || n > dxlabMost {
			return 0
		}
		c := make([]byte, n)
		ddeGet.Call(data, uintptr(unsafe.Pointer(&c[0])), n, 0)
		b, text, number := d.b, string(c), d.asked.Add(1)
		freq := d.again != "" && strings.HasPrefix(strings.ToLower(text), "freq ")
		if freq {
			d.freq.Store(number)
		}
		select {
		case d.work <- func() {
			if !freq || d.freq.Load() == number { // else it was tuned on by then
				d.does(b, p, text)
			}
			d.done.Add(1)
		}:
		default:
			d.done.Add(1)
			return 0x4000 // busy
		}
		return 0x8000 // taken, even if it is refused: a program that is told no hangs up
	case ddeDone:
		ddeDisconnect.Call(conv)
	}
	return 0
}
