package main

import (
	"io"
	"strings"
	"testing"

	"catbridge/internal/hamlib"
)

// Another radio, by the Hamlib of this PC and its own simulated one, through each way in.
func TestOtherRadio(t *testing.T) {
	if _, err := hamlib.Find(); err != nil {
		t.Skip(err)
	}
	s := &server{}
	b := newBridge(func() (io.ReadWriteCloser, error) { return s.line("hamlib:1", "", 0) })
	go b.run()
	t.Cleanup(b.close)
	until(t, "connected", func() bool { return b.state().OK && b.state().Hz > 0 })
	r := rig{b: b}
	c := r.join(t, b.serveRigctl, "wsjtx.exe")
	for _, v := range []struct {
		q     string
		lines int
		want  string
	}{
		{"F VFOA 432100000.000000", 1, rigDone}, {"f VFOA", 1, "432100000\n"}, {"M VFOA USB 0", 1, rigDone}, {"m VFOA", 2, "USB\n2400\n"}, {"t", 1, "0\n"},
		{"I VFOA 432200000", 1, rigDone}, {"S VFOA 1 VFOB", 1, rigDone}, {"s", 2, "1\nVFOB\n"}, {"i", 1, "432200000\n"}, {"f", 1, "432100000\n"},
		{"T 1", 1, rigNone}, {`\send_morse CQ`, 1, rigNone}, {"F 20000000000", 1, rigInvalid}, {"l SWR", 1, "0.000000\n"},
	} {
		if got := c.rig(t, v.q, v.lines); got != v.want {
			t.Errorf("%s: %q, want %q", v.q, got, v.want)
		}
	}
	p := b.join("x.exe", "Commander")
	for _, v := range [][3]string{
		{"CmdGetFreq", "", "<CmdFreq:11>432,100.000"}, {"CmdSendSplit", "", "<CmdSplit:2>ON"}, {"CmdGetTXFreq", "", "<CmdTXFreq:11>432,200.000"}, {"CmdSendTX", "", "<CmdTX:3>OFF"},
		{"CmdSetFreqMode", "<xcvrfreq:9>1296100.5<xcvrmode:2>CW", ""}, {"CmdGetFreq", "", "<CmdFreq:13>1,296,100.500"}, {"CmdSendMode", "", "<CmdMode:2>CW"}, {"CmdSendSplit", "", "<CmdSplit:3>OFF"},
	} {
		if a, _, _, err := b.dxlab(p, v[0], v[1]); err != nil || a != v[2] {
			t.Errorf("%s: %q, %v", v[0], a, err)
		}
	}
	if _, _, refused, err := b.dxlab(p, "xcvrcommand", "<1:5>'TX1;"); !refused || err == nil {
		t.Error("TX1; got through")
	}
	if got := ddeItems(b.state()); got["radioname"] != "Dummy" || got["freqdisplay"] != "1,296,100.500" {
		t.Error(got["radioname"], got["freqdisplay"])
	}
	if s := b.dumpState(); !strings.Contains(s, "100000.000000 10500000000.000000 ") || !strings.HasSuffix(s, "done\n") {
		t.Error(s)
	}
}
