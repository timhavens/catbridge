package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// ddeClient asks as a program of DXLab's does, on a thread of its own.
type ddeClient struct {
	d    dde
	conv uintptr
	got  chan string
}

func (c *ddeClient) called(kind, format, conv, one, two, data, _, _ uintptr) uintptr {
	if kind == 0x4010 { // a value that changed
		c.got <- c.d.text(two) + "=" + ddeTextOf(data)
		return 0x8000
	}
	return 0
}

func ddeTextOf(data uintptr) string {
	n, _, _ := ddeGet.Call(data, 0, 0, 0)
	if n == 0 {
		return ""
	}
	b := make([]byte, n)
	ddeGet.Call(data, uintptr(unsafe.Pointer(&b[0])), n, 0)
	return strings.TrimRight(string(b), "\x00")
}

func (c *ddeClient) do(kind uintptr, item, text string) (string, bool) {
	var p, n, h uintptr
	b := append([]byte(text), 0)
	if text != "" {
		p, n = uintptr(unsafe.Pointer(&b[0])), uintptr(len(b))
	}
	if item != "" {
		h = c.d.name(item)
	}
	format := uintptr(ddeText)
	if text != "" {
		format = 0
	}
	r, _, _ := ddeSend.Call(p, n, c.conv, h, format, kind, 3000, 0)
	runtime.KeepAlive(b)
	if kind == ddeRequest && r != 0 {
		return ddeTextOf(r), true
	}
	return "", r != 0
}

func pump(d time.Duration) {
	var m message
	for end := time.Now().Add(d); time.Now().Before(end); {
		for {
			if r, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); r == 0 {
				break
			}
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
		msgWait.Call(0, 0, 0, 10, 0x4ff)
	}
}

func TestDDE(t *testing.T) {
	r := start(t)
	until(t, "the radio", func() bool { return r.b.state().OK && r.b.state().Hz > 0 })
	service := fmt.Sprint("CATBridgeTest", os.Getpid()) // never Commander's: DXKeeper may be running
	told := newBridge(r.sim.Open)                       // a program that runs already, and is to be told
	told.at.OK, told.at.Hz = true, 1
	quit, quitTold := make(chan struct{}), make(chan struct{})
	if _, err := serveDDE(&dde{b: told, service: service + "Log", topics: []string{"DDEClient"}}, quitTold); err != nil {
		t.Fatal(err)
	}
	defer close(quitTold)
	time.Sleep(300 * time.Millisecond)
	gone, err := serveDDE(&dde{b: r.b, service: service, topics: []string{"DDEServer", "CIV_CommanderUI"}, programs: []string{service + "Log", service + "None"}}, quit)
	if err != nil {
		t.Fatal(err)
	}
	until(t, "told a program that runs", func() bool {
		told.mu.Lock()
		defer told.mu.Unlock()
		return len(told.traffic) > 0 && told.traffic[0].Out == "000start"
	})

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := &ddeClient{got: make(chan string, 1000)}
	c.d.names = map[string]uintptr{}
	if r, _, _ := ddeInit.Call(uintptr(unsafe.Pointer(&c.d.inst)), syscall.NewCallback(c.called), 0x10, 0); r != 0 {
		t.Fatalf("%#x", r)
	}
	defer ddeUninit.Call(uintptr(c.d.inst))
	connect := func(topic string) uintptr {
		h, _, _ := ddeConnect.Call(uintptr(c.d.inst), c.d.name(service), c.d.name(topic), 0)
		return h
	}
	if connect("Other") != 0 {
		t.Error("took another topic")
	}
	if c.conv = connect("CIV_CommanderUI"); c.conv == 0 {
		t.Fatal("no link")
	}
	if s, _ := c.do(ddeRequest, "FreqDisplay", ""); s != "50,313.000" {
		t.Errorf("%q", s)
	}
	if c.conv = connect("DDEServer"); c.conv == 0 {
		t.Fatal("no link")
	}
	if _, ok := c.do(ddeRequest, "Nothing", ""); ok {
		t.Error("gave what isn't there")
	}
	for item, want := range map[string]string{"RcvFreq": "50,313.000", "XmitFreq": "50,313.000", "RadioSplit": "0", "Mode": "DATA-U"} {
		if _, ok := c.do(ddeAdvise, item, ""); !ok {
			t.Error("no link to", item)
		}
		if s, ok := c.do(ddeRequest, item, ""); !ok || s != want {
			t.Errorf("%s: %q", item, s)
		}
	}
	pump(300 * time.Millisecond)
	wait := func(want ...string) {
		t.Helper()
		left := map[string]bool{}
		for _, w := range want {
			left[w] = true
		}
		for end := time.Now().Add(4 * time.Second); len(left) > 0 && time.Now().Before(end); pump(20 * time.Millisecond) {
			for len(c.got) > 0 {
				delete(left, <-c.got)
			}
		}
		if len(left) > 0 {
			t.Error("never came:", left)
		}
	}
	wait("Mode=DATA-U", "RcvFreq=50,313.000") // once unasked, as it is linked
	do := func(s string) {
		t.Helper()
		if _, ok := c.do(ddeExecute, "", s); !ok {
			t.Error("not taken:", s)
		}
	}
	do("000xcvrfreqmode<xcvrfreq:9>14,074.00<xcvrmode:3>USB<preservesplitanddual:1>N")
	wait("RcvFreq=14,074.000", "Mode=USB")
	do("000split<xcvrfreq:5>14079<suppressdual:1>Y")
	wait("RadioSplit=1", "XmitFreq=14,079.000")
	do("000setsplitoff")
	wait("RadioSplit=0", "XmitFreq=14,074.000")
	do("000qsy7074.5")
	wait("RcvFreq=7,074.500")
	do("000xcvrfreqmode<xcvrfreq:4>7030<xcvrmode:3>SSB")
	wait("RcvFreq=7,030.000", "Mode=LSB")
	do("000xcvrfreqmode<xcvrfreq:5>14020<xcvrmode:4>WHAT")
	wait("RcvFreq=14,020.000")
	do("000xcvrfreqmode<xcvrfreq:9>  50314.1<xcvrmode:2>FM") // FT8's place, whatever an old spot says
	wait("RcvFreq=50,314.100")
	if m := r.b.state().Mode; m != "LSB" {
		t.Error("changed to", m)
	}
	do("000xcvrfreqmode<xcvrfreq:5>52525<xcvrmode:2>FM")
	wait("RcvFreq=52,525.000", "Mode=FM")
	do("000xcvrfreqmode<xcvrfreq:5>14020<xcvrmode:3>LSB")
	wait("RcvFreq=14,020.000", "Mode=LSB")
	for _, s := range []string{"000transmit", "000seqindex1", "000xcvrcommand'TX1;", "000", "x", "000qsy", "000setsliderscmd<x"} {
		do(s) // taken, as the program would hang up, and not done
	}
	pump(300 * time.Millisecond)
	if s := r.b.state(); s.TX || s.Hz != 14020000 || s.Mode != "LSB" {
		t.Errorf("%+v", s)
	}
	r.b.mu.Lock()
	n, refused := len(r.b.programs), 0
	for _, p := range r.b.programs {
		refused += p.Refused
	}
	r.b.mu.Unlock()
	if n != 1 || refused != 7 {
		t.Errorf("%d programs, %d refused", n, refused)
	}
	close(quit)
	pump(300 * time.Millisecond)
	<-gone
	if connect("DDEServer") != 0 {
		t.Error("still there")
	}
}
