package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// nullRig is null CATs on ports that the system picks, and a receiver that tells one.
type nullRig struct {
	n    *nullCATs
	at   map[int]string // by the port it would have
	mu   sync.Mutex
	hz   int
	lock bool // it doesn't go where a program wishes
	done int
	mute bool
	iq   bool
}

func startNull(t *testing.T) *nullRig {
	r := &nullRig{n: newNullCATs(nil), at: map[int]string{}, hz: 50260000}
	r.n.listen = func(port int, serve func(io.ReadWriter, string)) (net.Listener, error) {
		l, err := listen("127.0.0.1:0", serve)
		if err == nil {
			r.at[port] = l.Addr().String()
		}
		return l, err
	}
	stop, over := make(chan struct{}), make(chan struct{})
	r.tell(t)
	go func() {
		defer close(over)
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				r.tell(t)
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-over; r.n.close() })
	until(t, "on the line", func() bool { return r.n.get(3).b.state().OK })
	return r
}

func (r *nullRig) tell(t *testing.T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.mute {
		return
	}
	a, err := r.n.tell(map[string]string{"id": "3", "name": "RSPduo 3", "xcvrfreq": fmt.Sprintf("%d.%03d", r.hz/1000, r.hz%1000), "xcvrmode": "PKTUSB", "width": "4000", "done": fmt.Sprint(r.done), "dde": map[bool]string{true: "1"}[r.iq]})
	var c, h, wish, hz int
	if _, e := fmt.Sscan(a, &c, &h, &wish, &hz); err != nil || e != nil || c != nullCommander+3 || h != nullHamlib+3 {
		t.Error(a, err, e)
	}
	if hz != 0 {
		if r.done = wish; !r.lock {
			r.hz = hz
		}
	}
}

func (r *nullRig) dial(t *testing.T, port int) client {
	t.Helper()
	c, err := net.Dial("tcp4", r.at[port])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return client{c, bufio.NewReader(c)}
}

func TestNullCAT(t *testing.T) {
	r := startNull(t)
	h, d := r.dial(t, nullHamlib+3), r.dial(t, nullCommander+3)
	is := func(got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	is(h.rig(t, "f", 1), "50260000\n")
	is(h.rig(t, "m", 2), "PKTUSB\n4000\n")
	is(h.rig(t, "t", 1), "0\n")
	is(h.rig(t, "s", 2), "0\nVFOA\n")
	d.dx(t, "", "CmdGetFreq", "<CmdFreq:10>50,260.000")
	d.dx(t, "", "CmdSendMode", "<CmdMode:6>DATA-U")
	// A wish is seen to before the program is answered.
	is(h.rig(t, "F 50280000", 1), "RPRT 0\n")
	is(h.rig(t, "f", 1), "50280000\n")
	d.dx(t, dxMessage("CmdSetFreqMode", "<xcvrfreq:9>50313.000<xcvrmode:3>USB"), "CmdGetFreq", "<CmdFreq:10>50,313.000")
	d.dx(t, "", "CmdSendMode", "<CmdMode:6>DATA-U") // the receiver's own
	// A locked one stays, and the program is told where that is.
	r.mu.Lock()
	r.lock = true
	r.mu.Unlock()
	is(h.rig(t, "F 50100000", 1), "RPRT 0\n")
	is(h.rig(t, "f", 1), "50313000\n")
	// It never transmits, and has no split.
	is(h.rig(t, "T 1", 1), "RPRT -11\n")
	is(h.rig(t, "t", 1), "0\n")
	is(h.rig(t, "S 1 VFOB", 1), "RPRT -1\n")
	is(h.rig(t, "S 0 VFOA", 1), "RPRT 0\n")
	for _, bad := range []string{"TX1;", "TX0;", "MX1;", "AC002;", "KY0A;", "PB01;", "EX0010;", "VX1;", "ID", "FA1;", "FAx0000000;"} {
		if _, err := r.n.get(3).line.Check(bad); err == nil {
			t.Errorf("took %s", bad)
		}
	}
	if s := r.n.state(); len(s) != 1 || s[0].Name != "RSPduo 3" || !s[0].OK || s[0].Hz != 50313000 || len(s[0].Programs) != 2 {
		t.Errorf("%+v", s)
	}
}

// Once the receiver is silent there is no answer, rather than an old one, and it is back at once.
func TestNullCATSilent(t *testing.T) {
	r := startNull(t)
	h := r.dial(t, nullHamlib+3)
	r.mu.Lock()
	r.mute = true
	r.mu.Unlock()
	l := r.n.get(3).line
	l.mu.Lock()
	l.told = time.Now().Add(-nullFresh)
	l.mu.Unlock()
	time.Sleep(freshFor)
	if a := h.rig(t, "f", 1); a != rigIO {
		t.Errorf("silent, and gave %q", a)
	}
	until(t, "seen as gone", func() bool { return !r.n.get(3).b.state().OK })
	r.mu.Lock()
	r.mute, r.hz = false, 50190000
	r.mu.Unlock()
	until(t, "back", func() bool { return h.rig(t, "f", 1) == "50190000\n" })
	r.mu.Lock()
	r.mute = true
	r.mu.Unlock()
	r.n.drop(0)
	if len(r.n.state()) != 0 {
		t.Error("still there")
	}
	if c, err := net.Dial("tcp4", r.at[nullHamlib+3]); err == nil {
		c.Close()
		t.Error("its port is still open")
	}
}

// Over Commander's port, as DeepDX does it, and not on a null CAT's own.
func TestNullCATMessage(t *testing.T) {
	r := start(t)
	r.b.nulls = newNullCATs(r.b)
	defer r.b.nulls.close()
	r.b.nulls.listen = func(port int, serve func(io.ReadWriter, string)) (net.Listener, error) {
		if port == nullHamlib+8 {
			return nil, io.ErrClosedPipe
		}
		return listen("127.0.0.1:0", serve)
	}
	d := r.join(t, r.b.serveDXLab, "deepdx.exe")
	ask := func(id, mode, want string) {
		t.Helper()
		m := dxMessage("CmdNullCAT", fmt.Sprintf("<id:%d>%s<name:1>x<xcvrfreq:9>50313.000<xcvrmode:%d>%s<width:4>3000<done:1>0", len(id), id, len(mode), mode))
		d.dx(t, m, "CmdSendTX", fmt.Sprintf("<CmdNullCAT:%d>%s<CmdTX:3>OFF", len(want), want))
	}
	ask("7", "PKTUSB", "26107 26307 0 0 off")
	ask("8", "PKTUSB", "! another program has port 26308")
	ask("0", "PKTUSB", "! want a null CAT from 1 to 99")
	ask("7", "SSTV", `! no mode "SSTV"`)
	r.b.mu.Lock()
	for _, l := range r.b.traffic {
		if strings.Contains(l.Out, "NullCAT") {
			t.Error("in the traffic:", l.Out)
		}
	}
	r.b.mu.Unlock()
	if a, _, refused, err := r.b.nulls.get(7).b.dxlab(&program{}, "CmdNullCAT", ""); a != "" || !refused || err == nil {
		t.Error("a null CAT gave another")
	}
}

func startNullListen(_ int, serve func(io.ReadWriter, string)) (net.Listener, error) {
	return listen("127.0.0.1:0", serve)
}
