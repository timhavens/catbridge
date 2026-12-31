package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type relayRig struct {
	near    *nullRig // the end with the receiver
	give    *relay
	far     *nullCATs
	get     *relay
	at      map[int]string
	key     string
	addr    string
	farFile string
}

func startRelay(t *testing.T) *relayRig {
	r := &relayRig{near: startNull(t), far: newNullCATs(nil), at: map[int]string{}}
	r.far.listen = func(port int, serve func(io.ReadWriter, string)) (net.Listener, error) {
		l, err := listen("127.0.0.1:0", serve)
		if err == nil {
			r.at[port] = l.Addr().String()
		}
		return l, err
	}
	var err error
	if r.give, err = newRelay(r.near.n, filepath.Join(t.TempDir(), "a-relay.json")); err != nil {
		t.Fatal(err)
	}
	r.farFile = filepath.Join(t.TempDir(), "b-relay.json")
	if r.get, err = newRelay(r.far, r.farFile); err != nil {
		t.Fatal(err)
	}
	r.give.host = "127.0.0.1"
	r.give.start()
	r.get.start()
	t.Cleanup(func() { r.get.close(); r.give.close(); r.far.close() })
	if r.key, err = r.give.do(relayAsk{Add: "Shack 2"}); err != nil {
		t.Fatal(err)
	}
	on := true
	_, p, _ := net.SplitHostPort(freeAddr(t))
	n := 0
	fmt.Sscan(p, &n)
	if _, err := r.give.do(relayAsk{On: &on, Port: &n}); err != nil || r.give.state().Say != "" {
		t.Fatal(err, r.give.state().Say)
	}
	r.addr = fmt.Sprint("127.0.0.1:", n)
	return r
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func (r *relayRig) join(t *testing.T, key string) error {
	on := true
	_, err := r.get.do(relayAsk{From: &on, Addr: &r.addr, Key: &key})
	return err
}

func TestRelay(t *testing.T) {
	r := startRelay(t)
	if err := r.join(t, r.key); err != nil {
		t.Fatal(err)
	}
	until(t, "connected", func() bool { return r.get.state().OK && r.give.state().Keys[0].Here })
	until(t, "there", func() bool { s := r.far.state(); return len(s) == 1 && s[0].OK && s[0].Hz == 50260000 })
	if s := r.far.state()[0]; s.ID != relayFirst+3 || s.Mode != "PKTUSB" || s.Name != "RSPduo 3, by relay" {
		t.Errorf("%+v", s)
	}
	c, err := net.Dial("tcp4", r.at[nullHamlib+relayFirst+3])
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := newTestClient(c)
	is := func(q string, lines int, want string) {
		t.Helper()
		if a := h.rig(t, q, lines); a != want {
			t.Errorf("%s gave %q, want %q", q, a, want)
		}
	}
	is("m", 2, "PKTUSB\n4000\n")
	// A program there tunes the receiver here, and has the new frequency at once.
	is("F 50290000", 1, "RPRT 0\n")
	is("f", 1, "50290000\n")
	r.near.mu.Lock()
	if r.near.hz != 50290000 {
		t.Error("the receiver is at", r.near.hz)
	}
	r.near.lock = true
	r.near.mu.Unlock()
	is("F 50100000", 1, "RPRT 0\n")
	is("f", 1, "50290000\n") // a locked one stays
	is("T 1", 1, "RPRT -11\n")
	is("t", 1, "0\n")
	// What leads to a transceiver isn't given, and can't be tuned.
	near := r.near.n.get(3)
	r.near.n.mu.Lock()
	near.way = "own"
	r.near.n.mu.Unlock()
	g := &relayGuest{name: "x", done: map[int]int{}, last: map[int]int{}, busy: map[int]bool{}}
	if l := r.give.cats(g); len(l) != 0 {
		t.Errorf("gave %+v", l)
	}
	r.give.wish(g, relayWish{ID: 3, N: 1, Hz: 50123000})
	if g.last[3] != 0 {
		t.Error("took a wish for a transceiver")
	}
	r.near.n.mu.Lock()
	near.way = ""
	r.near.n.mu.Unlock()
	until(t, "there again", func() bool { return r.far.state()[0].OK })
	// The key taken away: its connection ends, and the programs there have nothing, rather than what was.
	if _, err := r.give.do(relayAsk{Drop: "Shack 2"}); err != nil {
		t.Fatal(err)
	}
	until(t, "gone", func() bool { s := r.get.state(); return !s.OK && s.ToSay != "" })
	until(t, "silent", func() bool { return !r.far.state()[0].OK })
	time.Sleep(freshFor)
	for i := 0; i < 2; i++ { // the second question is on the reopened line
		if a := h.rig(t, "f", 1); a != rigIO {
			t.Errorf("gave %q", a)
		}
	}
}

func TestRelayKeys(t *testing.T) {
	r := startRelay(t)
	for _, bad := range []string{"", "CB1-", r.key[:40], "x" + r.key} {
		if err := r.join(t, bad); err == nil {
			t.Errorf("took %q", bad)
		}
	}
	says := func(key, want string) {
		t.Helper()
		if err := r.join(t, key); err != nil {
			t.Fatal(err)
		}
		until(t, want, func() bool { return strings.Contains(r.get.state().ToSay, want) })
		if r.get.state().OK {
			t.Error("connected")
		}
	}
	other, _ := newRelay(r.near.n, "")
	theirs, err := other.do(relayAsk{Add: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	says(theirs, "another CAT Bridge") // and it never saw the secret
	b := []byte(r.key)
	if b[len(b)-10] = 'A'; string(b) == r.key {
		b[len(b)-10] = 'B'
	}
	says(string(b), "isn't known")
	// Whoever comes without one gets no word of what is here.
	c, err := tls.Dial("tcp", r.addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintln(c, `{"wish":[{"id":3,"n":1,"hz":50111000}]}`)
	c.SetDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 4096)
	if n, _ := c.Read(buf); strings.TrimSpace(string(buf[:n])) != `{"no":"that key isn't known here"}` {
		t.Errorf("%q", buf[:n])
	}
	if r.near.n.get(3).b.state().Hz != 50260000 {
		t.Error("tuned without a key")
	}
	// The window isn't told the keys, and all is there after a start.
	if s := fmt.Sprintf("%+v", r.get.state()); strings.Contains(s, "CB1-") || !r.get.state().HasKey {
		t.Error(s)
	}
	again, err := newRelay(r.near.n, r.give.file)
	if err != nil || again.knows(mustSecret(r.key)) != "Shack 2" || !again.set.On {
		t.Error("not kept", err)
	}
	off := false
	r.give.do(relayAsk{On: &off})
	if c, err := net.Dial("tcp", r.addr); err == nil {
		c.Close()
		t.Error("it still waits for others")
	}
}

func mustSecret(key string) string { _, s, _ := relayParts(key); return s }
