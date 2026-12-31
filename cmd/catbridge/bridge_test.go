package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"catbridge/internal/ftdx5000"
)

type rig struct {
	b   *bridge
	sim *ftdx5000.Sim
}

func start(t *testing.T) rig {
	t.Helper()
	sim := ftdx5000.NewSim(0)
	b := newBridge(sim.Open)
	go b.run()
	t.Cleanup(b.close)
	until(t, "connected", func() bool { return b.state().OK && b.state().Hz > 0 })
	return rig{b, sim}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never: %s", what)
		}
	}
}

type client struct {
	net.Conn
	r *bufio.Reader
}

func (r rig) join(t *testing.T, serve func(io.ReadWriter, string), name string) client {
	near, far := net.Pipe()
	go func() { defer far.Close(); serve(far, name) }()
	t.Cleanup(func() { near.Close() })
	return client{near, bufio.NewReader(near)}
}

// ask sends q, and reads until each of ends has come.
func (c client) ask(t *testing.T, q string, end byte, ends int) string {
	t.Helper()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.WriteString(c, q); err != nil {
		t.Fatalf("%q: %v", q, err)
	}
	var a string
	for range ends {
		s, err := c.r.ReadString(end)
		if a += s; err != nil {
			t.Fatalf("%q gave %q: %v", q, a, err)
		}
	}
	return a
}

func (c client) cat(t *testing.T, q string) string { t.Helper(); return c.ask(t, q, ';', 1) }
func (c client) rig(t *testing.T, q string, lines int) string {
	t.Helper()
	return c.ask(t, q+"\n", '\n', lines)
}

// Several programs at once each get the answers to their own questions.
func TestShared(t *testing.T) {
	r := start(t)
	r.sim.Set(func(a *ftdx5000.SimState) { a.B = 7074000 })
	var all sync.WaitGroup
	for i := range 6 {
		c := r.join(t, r.b.serveCAT, fmt.Sprint("program ", i))
		all.Go(func() {
			for range 40 {
				q, want := "FA;", "FA50313000;"
				if i%2 == 1 {
					q, want = "FB;", "FB07074000;"
				}
				c.SetDeadline(time.Now().Add(3 * time.Second))
				io.WriteString(c, q)
				if a, err := c.r.ReadString(';'); a != want {
					t.Errorf("program %d got %q for %s: %v", i, a, q, err)
					return
				}
			}
		})
	}
	all.Wait()
	if k := r.sim.Keyed(); len(k) > 0 {
		t.Error("keyed:", k)
	}
}

func TestCAT(t *testing.T) {
	r := start(t)
	a, b := r.join(t, r.b.serveCAT, "a"), r.join(t, r.b.serveCAT, "b")
	if got := b.cat(t, "AI1;AI;"); got != "AI1;" {
		t.Error(got)
	}
	// In pieces, with line ends, in small letters, and more than one at a time.
	io.WriteString(a, "FA5031")
	if got := a.cat(t, "4000;\r\nfa;"); got != "FA50314000;" {
		t.Error(got)
	}
	// The other one is told, as it asked to be. The first isn't.
	if got := b.cat(t, ""); got != "FA50314000;" {
		t.Error(got)
	}
	if got := a.cat(t, "ID;"); got != "ID0362;" {
		t.Error(got)
	}
	// Nothing that keys gets through, and the program is told.
	for _, q := range []string{"TX1;", "MX1;", "AC002;", "EX0341;", "KY1;"} {
		if got := a.cat(t, q); got != "?;" {
			t.Errorf("%s gave %q", q, got)
		}
	}
	if k := r.sim.Keyed(); len(k) > 0 {
		t.Error("keyed:", k)
	}
	r.b.mu.Lock()
	refused := r.b.programs[0].Refused + r.b.programs[1].Refused
	r.b.mu.Unlock()
	if refused != 5 {
		t.Error("refused", refused)
	}
	// One that may only look changes nothing.
	r.b.look("a", true)
	if got := a.cat(t, "FA14074000;FA;"); got != "FA50314000;" || r.sim.State().A != 50314000 {
		t.Error(got)
	}
	r.b.look("a", false)
	if got := a.cat(t, "FA14074000;FA;"); got != "FA14074000;" {
		t.Error(got)
	}
}

// What JTDX asks, in its order (its HamlibTransceiver.cpp), and with the VFOs named.
func TestRigctl(t *testing.T) {
	if strings.Contains(dumpState, "ptt_type") {
		t.Error("a program's own way of keying would be put aside")
	}
	r := start(t)
	c := r.join(t, r.b.serveRigctl, "jtdx.exe")
	r.sim.Set(func(a *ftdx5000.SimState) { a.S = 195 })
	until(t, "the S-meter", func() bool { return r.b.state().S == 195 })
	for _, v := range []struct {
		q     string
		lines int
		want  string
	}{
		{`\get_powerstat`, 1, "1\n"}, {`\get_lock_mode`, 2, "0\nRPRT 0\n"}, {`\chk_vfo`, 1, "1\n"}, {"v", 1, "VFOA\n"}, {"f VFOA", 1, "50313000\n"}, {"m VFOA", 2, "PKTUSB\n2400\n"}, {"s VFOA", 2, "0\nVFOA\n"},
		{"l VFOA STRENGTH", 1, "32\n"}, {"l STRENGTH", 1, "32\n"}, {"l SWR", 1, "0.000000\n"}, {"l RFPOWER_METER_WATTS", 1, "0.000000\n"}, {"t VFOA", 1, "0\n"},
		{"F VFOA 14074000.000000", 1, rigDone}, {"f", 1, "14074000\n"}, {"M VFOA USB 0", 1, rigDone}, {"m", 2, "USB\n2400\n"},
		{"S VFOA 1 VFOB", 1, rigDone}, {"I VFOA 14076000", 1, rigDone}, {"f VFOB", 1, "14076000\n"}, {"f VFOA", 1, "14074000\n"}, {"s", 2, "1\nVFOB\n"}, {"i", 1, "14076000\n"}, {"X PKTUSB 0", 1, rigDone}, {"x", 2, "PKTUSB\n2400\n"},
		{"T 1", 1, rigNone}, {"T VFOA 1", 1, rigNone}, {`\set_ptt VFOA 3`, 1, rigNone}, {"T 0", 1, rigDone}, {"F NaN", 1, rigInvalid}, {"F 1", 1, rigInvalid}, {"F", 1, rigInvalid}, {"M NOSUCH 0", 1, rigInvalid}, {"l NOSUCH", 1, rigInvalid}, {`\send_morse CQ`, 1, rigNone}, {`w TX1;`, 1, rigNone}, {`\send_cmd TX1;`, 1, rigNone},
	} {
		if got := c.rig(t, v.q, v.lines); got != v.want {
			t.Errorf("%s: %q, want %q", v.q, got, v.want)
		}
	}
	r.sim.Set(func(a *ftdx5000.SimState) { a.On, a.Power, a.SWR = true, 120, 75 })
	until(t, "transmitting", func() bool { return r.b.state().TX && r.b.state().Power == 120 })
	for q, want := range map[string]string{"t": "1\n", "l SWR": "1.708000\n", "l RFPOWER_METER_WATTS": "55.800000\n", "l STRENGTH": "-54\n"} {
		if got := c.rig(t, q, 1); got != want {
			t.Errorf("sending, %s: %q, want %q", q, got, want)
		}
	}
	r.sim.Set(func(a *ftdx5000.SimState) { a.SWR = 0 })
	until(t, "no SWR", func() bool { return r.b.state().SWR == 0 })
	if got := c.rig(t, "l SWR", 1); got != "0.000000\n" {
		t.Errorf("no reading, but an SWR of %q", got)
	}
	if k := r.sim.Keyed(); len(k) > 0 {
		t.Error("keyed:", k)
	}
}

// A radio that is switched off is said so, and found again. Another make is asked nothing more.
func TestRadioGone(t *testing.T) {
	r := start(t)
	r.sim.Set(func(a *ftdx5000.SimState) { a.Silent = true })
	until(t, "gone", func() bool { return !r.b.state().OK })
	c := r.join(t, r.b.serveRigctl, "jtdx.exe")
	if got := c.rig(t, "f", 1); got != rigIO {
		t.Errorf("%q", got)
	}
	r.sim.Set(func(a *ftdx5000.SimState) { a.Silent, a.A = false, 7074000 })
	until(t, "found again", func() bool { return r.b.state().OK && r.b.state().Hz == 7074000 })
	if got := c.rig(t, "f", 1); got != "7074000\n" {
		t.Errorf("%q", got)
	}

	near, far := net.Pipe()
	defer near.Close()
	sent := make(chan string, 9)
	go func() {
		b := make([]byte, 99)
		for {
			n, err := near.Read(b)
			if err != nil {
				return
			}
			sent <- string(b[:n])
			near.Write([]byte("ID021;"))
		}
	}()
	b := newBridge(func() (io.ReadWriteCloser, error) { return far, nil })
	defer b.close()
	if err := b.connect(); err == nil || !strings.Contains(err.Error(), "isn't an FTDX-5000") {
		t.Error(err)
	}
	if got := <-sent; got != "ID;" || len(sent) > 0 {
		t.Errorf("%q, and %d more", got, len(sent))
	}
}

// What isn't the radio is asked once, and the port closed and left alone, until told otherwise.
func TestWrongPort(t *testing.T) {
	for _, says := range []string{"ID0310;", "", "\x00garbage", "?;"} {
		t.Run(says, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			opened, closed, sent := 0, 0, ""
			p := &odd{says: says, on: func(f func(*int, *int, *string)) { mu.Lock(); defer mu.Unlock(); f(&opened, &closed, &sent) }}
			b := newBridge(func() (io.ReadWriteCloser, error) {
				p.on(func(o, _ *int, _ *string) { *o++ })
				return p, nil
			})
			go b.run()
			until(t, "stopped", func() bool { return b.state().Stopped })
			time.Sleep(reopen + 300*time.Millisecond)
			p.on(func(o, c *int, s *string) {
				if *o != 1 || *c != 1 || *s != "ID;" {
					t.Errorf("%q: opened %d times, closed %d, sent %q", says, *o, *c, *s)
				}
			})
			if b.state().Say == "" || b.state().OK {
				t.Errorf("%q: %+v", says, b.state())
			}
			b.again <- true
			until(t, "tried again", func() bool { n := 0; p.on(func(o, _ *int, _ *string) { n = *o }); return n == 2 })
			b.close()
		})
	}
}

// odd is something else on a port.
type odd struct {
	says string
	on   func(func(opened, closed *int, sent *string))
	due  string
}

func (o *odd) Write(b []byte) (int, error) {
	o.on(func(_, _ *int, s *string) { *s += string(b) })
	o.due = o.says
	return len(b), nil
}

func (o *odd) Read(b []byte) (int, error) {
	time.Sleep(10 * time.Millisecond)
	n := copy(b, o.due)
	o.due = o.due[n:]
	return n, nil
}

func (o *odd) Close() error { o.on(func(_, c *int, _ *string) { *c++ }); return nil }

func TestPage(t *testing.T) {
	r := start(t)
	h := (&server{b: r.b, sim: r.sim}).handler()
	do := func(method, path, host, origin, body string) (int, string) {
		q := httptest.NewRequest(method, path, strings.NewReader(body))
		q.Host = host
		if origin != "" {
			q.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		return w.Code, w.Body.String()
	}
	const here = "127.0.0.1:8098"
	for _, v := range []struct {
		method, path, host, origin, body string
		code                             int
		want                             string
	}{
		{"GET", "/", here, "", "", 200, "CAT Bridge"}, {"GET", "/state?after=0", here, "", "", 200, `"program":"catbridge","version":"`}, {"GET", "/state", here, "", "", 200, `"width":2400,"width_from":"auto"`}, {"GET", "/about", here, "", "", 200, `"home":"https://`},
		{"GET", "/state", "evil.example", "", "", 403, ""}, {"POST", "/send", here, "http://evil.example", `{"text":"FA;"}`, 403, ""},
		{"POST", "/send", here, "", `{"text":"fa"}`, 200, "FA50313000;"}, {"POST", "/send", here, "", `{"text":"TX1;"}`, 400, "not on the list"}, {"POST", "/send", here, "", `{"text":"FA;TX1;"}`, 400, ""},
	} {
		if code, got := do(v.method, v.path, v.host, v.origin, v.body); code != v.code || !strings.Contains(got, v.want) {
			t.Errorf("%s %s %s %s: %d %s", v.method, v.path, v.host, v.body, code, got)
		}
	}
	if k := r.sim.Keyed(); len(k) > 0 {
		t.Error("keyed:", k)
	}
}

func newTestClient(c net.Conn) client { return client{c, bufio.NewReader(c)} }
