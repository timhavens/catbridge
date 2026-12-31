package main

import (
	"errors"
	"io"
	"net"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// quietPort is a port's end that says so when nothing comes, as a real one does.
type quietPort struct{ net.Conn }

func (q quietPort) Read(b []byte) (int, error) {
	q.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	n, err := q.Conn.Read(b)
	if errors.Is(err, io.EOF) { // the other end is gone, which a real one gives another error for
		return n, io.ErrClosedPipe
	}
	var late net.Error
	if errors.As(err, &late) && late.Timeout() {
		return n, io.EOF
	}
	return n, err
}

func TestComWay(t *testing.T) {
	names := []string{"COM201", "COM202", "COM203"}
	if runtime.GOOS != "windows" {
		names = []string{"/dev/ttyV1", "/dev/ttyV2", "/dev/ttyV3"}
	}
	r := startNull(t)
	w := newComWays(nil, r.n)
	defer w.close()
	w.again = 20 * time.Millisecond
	w.taken = func() string { return names[2] }
	var kept []comSet
	w.keep = func(s []comSet) error { kept = s; return nil }
	ends, opened := make(chan net.Conn, 10), atomic.Int32{}
	w.open = func(port string, _ int) (io.ReadWriteCloser, error) {
		if port != names[0] {
			t.Error("opened", port)
		}
		opened.Add(1)
		a, b := net.Pipe()
		ends <- b
		return quietPort{a}, nil
	}
	for _, bad := range []comSet{{Port: names[2], Baud: 9600, Null: 3}, {Port: "nowhere", Baud: 9600}, {Port: names[0], Baud: 1}, {Port: names[0], Baud: 9600, Null: 100}} {
		if w.add(bad) == nil {
			t.Errorf("took %+v", bad)
		}
	}
	if err := w.add(comSet{names[0], 9600, 3}); err != nil {
		t.Fatal(err)
	}
	if w.add(comSet{names[0], 9600, 3}) == nil {
		t.Error("took it twice")
	}
	if err := w.add(comSet{names[1], 9600, 4}); err != nil { // that receiver isn't there, so nothing is opened
		t.Fatal(err)
	}
	end := <-ends
	c := newTestClient(end)
	is := func(q, want string) {
		t.Helper()
		if a := c.cat(t, q); a != want {
			t.Errorf("%s gave %q, want %q", q, a, want)
		}
	}
	is("ID;", "ID0362;")
	is("FA;", "FA50260000;")
	time.Sleep(100 * time.Millisecond) // longer than a read lasts
	is("FA50280000;FA;", "FA50280000;")
	is("TX1;", "?;")
	is("TX;", "TX0;")
	until(t, "the other waits", func() bool { return w.state()[1].Say == "waiting for that receiver" })
	end.Close() // the port goes, and is opened anew
	c = newTestClient(<-ends)
	is("FA;", "FA50280000;")
	if err := w.drop(names[0]); err != nil {
		t.Fatal(err)
	}
	if n := opened.Load(); n != 2 || len(kept) != 1 || len(w.state()) != 1 {
		t.Error(n, kept)
	}
}
