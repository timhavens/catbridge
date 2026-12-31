package main

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// As HDSDR asks, by a name of the test's own.
func TestHRD(t *testing.T) {
	r := startNull(t)
	quit := make(chan struct{})
	service := fmt.Sprint("CATBridgeHRD", os.Getpid())
	gone, err := serveDDE(r.n.hrdLink(service), quit)
	if err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := &ddeClient{got: make(chan string, 1000)}
	c.d.names = map[string]uintptr{}
	if r, _, _ := ddeInit.Call(uintptr(unsafe.Pointer(&c.d.inst)), syscall.NewCallback(c.called), 0x10, 0); r != 0 {
		t.Fatalf("%#x", r)
	}
	defer ddeUninit.Call(uintptr(c.d.inst))
	connect := func() bool {
		c.conv, _, _ = ddeConnect.Call(uintptr(c.d.inst), c.d.name(service), c.d.name(hrdTopic), 0)
		return c.conv != 0
	}
	linked := func(want bool) {
		t.Helper()
		for end := time.Now().Add(6 * time.Second); connect() != want; pump(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("linked, want ", want)
			}
		}
	}
	pump(300 * time.Millisecond)
	if connect() {
		t.Error("there without I/Q")
	}
	r.mu.Lock()
	r.iq = true
	r.mu.Unlock()
	linked(true)
	for item, want := range map[string]string{"HRD_HERTZ": "50260000", "HRD_MODE": "", "HRD_TX": "Off"} {
		if _, ok := c.do(ddeAdvise, item, ""); !ok {
			t.Error("no link to", item)
		}
		if s, ok := c.do(ddeRequest, item, ""); !ok || s != want {
			t.Errorf("%s: %q", item, s)
		}
	}
	hertz := func(want string, only bool) {
		t.Helper()
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); pump(20 * time.Millisecond) {
			for len(c.got) > 0 {
				if s := <-c.got; s == "HRD_HERTZ="+want {
					return
				} else if only {
					t.Error("given on the way:", s)
				}
			}
		}
		t.Error("never came:", want)
	}
	do := func(s string) {
		t.Helper()
		if _, ok := c.do(ddeExecute, "", s); !ok {
			t.Error("not taken:", s)
		}
	}
	quiet := func() {
		pump(400 * time.Millisecond)
		for len(c.got) > 0 {
			<-c.got
		}
	}
	quiet()
	// The receiver's knob, and HDSDR's: many steps in a row, and only the last is given.
	r.mu.Lock()
	r.hz = 50270000
	r.mu.Unlock()
	hertz("50270000", false)
	quiet()
	for hz := 50271000; hz <= 50290000; hz += 1000 {
		do(fmt.Sprint("freq ", hz))
	}
	hertz("50290000", true)
	quiet()
	// A locked receiver stays, and HDSDR is told where that is, though it is no news.
	r.mu.Lock()
	r.lock = true
	r.mu.Unlock()
	do("freq 50100000")
	hertz("50290000", true)
	quiet()
	for _, s := range []string{"butn tx=on", "butn tx=off", "mode USB", "freq", "freq x", "freq -5", "x", "TX1;"} {
		do(s)
	}
	pump(400 * time.Millisecond)
	b := r.n.get(3).b
	if s := b.state(); s.TX || s.Hz != 50290000 {
		t.Errorf("%+v", s)
	}
	b.mu.Lock()
	refused := 0
	for _, p := range b.programs {
		refused += p.Refused
	}
	b.mu.Unlock()
	if refused != 7 {
		t.Error(refused, "refused")
	}
	// Silent, it gives nothing; and it is there again with the receiver.
	r.mu.Lock()
	r.mute = true
	r.mu.Unlock()
	pump(nullFresh + ddeSilent + 500*time.Millisecond)
	if connect() {
		t.Error("there without its receiver")
	}
	r.mu.Lock()
	r.mute = false
	r.mu.Unlock()
	linked(true)
	r.mu.Lock()
	r.iq = false
	r.mu.Unlock()
	pump(ddeSilent + 500*time.Millisecond)
	if connect() {
		t.Error("there with sound")
	}
	close(quit)
	pump(100 * time.Millisecond)
	<-gone
}

// The lowest number with I/Q, and that one for as long as it is there.
func TestHRDWhich(t *testing.T) {
	n := newNullCATs(nil)
	defer n.close()
	n.listen = startNullListen
	tell := func(id, iq string) *bridge {
		if _, err := n.tell(map[string]string{"id": id, "xcvrfreq": "14040", "xcvrmode": "CW", "dde": iq}); err != nil {
			t.Fatal(err)
		}
		for _, c := range n.all {
			if fmt.Sprint(c.id) == id {
				return c.b
			}
		}
		return nil
	}
	tell("1", "")
	five := tell("5", "1")
	if n.forDDE() != five {
		t.Error("not the one with I/Q")
	}
	two := tell("2", "1")
	if n.forDDE() != five {
		t.Error("not the same")
	}
	if n.dded = nil; n.forDDE() != two {
		t.Error("not the lowest")
	}
	n.dded = five
	n.mu.Lock()
	if how, _ := n.ddeOf(n.all[2]); how != "taken" {
		t.Error(how)
	}
	if how, _ := n.ddeOf(n.all[1]); how != "off" {
		t.Error(how)
	}
	n.mu.Unlock()
	tell("5", "")
	if n.forDDE() != two {
		t.Error("still the one without")
	}
	if n.noDDE = true; n.forDDE() != nil {
		t.Error("there though it is off")
	}
}
