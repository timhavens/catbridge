package main

import (
	"fmt"
	"io"
	"net"
	"testing"
)

// A program on a null CAT's port has the transceiver while that is said, this CAT Bridge's or
// another's, and the receiver's frequency before and after, on the same connection.
func TestNullCATThrough(t *testing.T) {
	r := start(t)
	r.b.ways = ports{Commander: 52002, Hamlib: 4532, Yaesu: 14510}
	r.b.nulls = newNullCATs(r.b)
	defer r.b.nulls.close()
	at := map[int]string{}
	r.b.nulls.listen = func(port int, serve func(io.ReadWriter, string)) (net.Listener, error) {
		l, err := listen("127.0.0.1:0", serve)
		if err == nil {
			at[port] = l.Addr().String()
		}
		return l, err
	}
	yaesu, err := listen("127.0.0.1:0", r.b.serveCAT)
	if err != nil {
		t.Fatal(err)
	}
	defer yaesu.Close()
	tell := func(way string) {
		t.Helper()
		if a, err := r.b.nulls.tell(map[string]string{"id": "2", "name": "RSPduo", "xcvrfreq": "50260.000", "xcvrmode": "PKTUSB", "done": "0", "through": way}); err != nil {
			t.Fatal(a, err)
		}
	}
	tell("")
	until(t, "on the line", func() bool { return r.b.nulls.get(2).b.state().OK })
	n := &nullRig{at: at}
	h := n.dial(t, nullHamlib+2)
	is := func(cmd string, lines int, want string) {
		t.Helper()
		until(t, fmt.Sprintf("%s is %q", cmd, want), func() bool { tell(r.b.nulls.get(2).way); return h.rig(t, cmd, lines) == want })
	}
	is("f", 1, "50260000\n")
	radio := func() string { return fmt.Sprintf("%d\n", r.sim.State().A) }
	for i, way := range []string{"own", yaesu.Addr().String()} {
		tell(way)
		is("f", 1, radio())
		want := fmt.Sprintf("%d", 14080000+i*1000)
		if a := h.rig(t, "F "+want, 1); a != "RPRT 0\n" {
			t.Error(way, a)
		}
		if radio() != want+"\n" {
			t.Errorf("by %s the transceiver is on %s", way, radio())
		}
		is("f", 1, want+"\n")
		if a := h.rig(t, "T 1", 1); a != "RPRT -11\n" || r.sim.State().On {
			t.Error("it transmits, or could:", a)
		}
		tell("")
		is("f", 1, "50260000\n")
	}
	for _, bad := range []string{"192.168.1.5:14510", "x", "example.com:80"} {
		if _, err := r.b.nulls.tell(map[string]string{"id": "2", "xcvrfreq": "50260", "xcvrmode": "USB", "through": bad}); err == nil {
			t.Error("took", bad)
		}
	}
	if a, _, _, _ := r.b.dxlab(&program{}, "CmdBridge", ""); a != "<CmdBridge:16>52002 4532 14510" {
		t.Error(a)
	}
}
