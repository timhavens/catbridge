package main

import (
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"catbridge/internal/ftdx5000"
)

func dxField(name, value string) string { return fmt.Sprintf("<%s:%d>%s", name, len(value), value) }
func dxMessage(command string, params ...string) string {
	return dxField("command", command) + dxField("parameters", strings.Join(params, ""))
}

// dx sends message and then asks what is asked, so that the answer is to be the first thing that comes.
func (c client) dx(t *testing.T, message, asks string, want string) {
	t.Helper()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.WriteString(c, message+dxMessage(asks)); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(c.r, got); err != nil || string(got) != want {
		t.Errorf("%s %s: %q, %v, want %q", message, asks, got, err, want)
	}
}

// As JTDX, WSJT-X and others write them. The answers are what Commander 16.3.4 gave.
func TestDXLab(t *testing.T) {
	r := start(t)
	c := r.join(t, r.b.serveDXLab, "jtdx.exe")
	freq := func(v string) string { return dxField("xcvrfreq", v) }
	const keep, noDual, sameMode = "<preservesplitanddual:1>Y", "<SuppressDual:1>Y", "<SuppressModeChange:1>Y"
	for _, v := range []struct{ message, asks, want string }{
		{"", "CmdGetFreq", "<CmdFreq:10>50,313.000"}, {"", "CmdSendFreq", "<CmdFreq:10>50,313.000"}, {"", "CmdGetTXFreq", "<CmdTXFreq:10>50,313.000"},
		{"", "CmdSendMode", "<CmdMode:6>DATA-U"}, {"", "CmdSendSplit", "<CmdSplit:3>OFF"}, {"", "CmdSendTx", "<CmdTX:3>OFF"}, {"", "CmdSendTX", "<CmdTX:3>OFF"},
		{dxMessage("CmdSetFreq", freq("50,313.055")), "CmdGetFreq", "<CmdFreq:10>50,313.055"},
		{dxMessage("CmdSetFreq", freq(" 7,074.000")), "CmdGetFreq", "<CmdFreq:9>7,074.000"},
		{dxMessage("CmdSetFreq", freq("475.5")), "CmdGetFreq", "<CmdFreq:7>475.500"},
		{dxMessage("CmdSetFreqMode", freq("14074"), "<xcvrmode:3>USB", keep), "CmdSendMode", "<CmdMode:3>USB"},
		{"", "CmdGetFreq", "<CmdFreq:10>14,074.000"},
		// Split, in the mode it receives in, and the frequency it sends on.
		{dxMessage("CmdQSXSplit", freq("14076.5"), noDual), "CmdSendSplit", "<CmdSplit:2>ON"},
		{"", "CmdGetTXFreq", "<CmdTXFreq:10>14,076.500"}, {"", "CmdGetFreq", "<CmdFreq:10>14,074.000"},
		{dxMessage("CmdSetTXFreq", freq("14077")), "CmdSendTXFreq", "<CmdTXFreq:10>14,077.000"},
		{dxMessage("CmdSetFreqMode", freq("14080"), "<xcvrmode:4>CW-R", keep), "CmdSendSplit", "<CmdSplit:2>ON"},
		{dxMessage("CmdQSXSplit", freq("14078"), noDual, sameMode), "CmdSendMode", "<CmdMode:4>CW-R"},
		{dxMessage("CmdSetFreqMode", freq("14080"), "<xcvrmode:3>LSB"), "CmdSendSplit", "<CmdSplit:3>OFF"}, // as it isn't told to keep it
		{dxMessage("CmdSplit", "<1:2>on"), "CmdSendSplit", "<CmdSplit:2>ON"}, {dxMessage("CmdSplit", "<1:3>off"), "CmdSendSplit", "<CmdSplit:3>OFF"},
		{dxMessage("CmdSetMode", "<1:2>AM"), "CmdSendMode", "<CmdMode:2>AM"},
		// What makes no sense changes nothing, and neither does what transmits.
		{dxMessage("CmdSetFreq", freq("0")) + dxMessage("CmdSetFreq", freq("abc")) + dxMessage("CmdSetFreq") + dxMessage("CmdSetFreq", freq("144174")), "CmdGetFreq", "<CmdFreq:10>14,080.000"},
		{dxMessage("CmdSetFreqMode", freq("21074"), "<xcvrmode:3>FT8", keep) + dxMessage("CmdSetMode", "<1:3>FT8"), "CmdGetFreq", "<CmdFreq:10>14,080.000"},
		{dxMessage("CmdTX") + dxMessage("cwchars", "test de n0call") + dxMessage("seqindex", "<1:1>0") + dxMessage("CmdRX"), "CmdSendTX", "<CmdTX:3>OFF"},
		{dxMessage("xcvrcommand", "<1:5>'TX1;") + dxMessage("xcvrcommand", "<1:10>'AN01;TX1;") + dxMessage("xcvrcommand", "<1:4>AN01"), "CmdSendTX", "<CmdTX:3>OFF"},
	} {
		c.dx(t, v.message, v.asks, v.want)
	}
	if at := r.sim.State(); at.B != 14078000 || at.MB != '2' {
		t.Errorf("VFO B: %+v", at)
	}
	// The antennas, as a program can choose them: ANT 2 to send on, its RX ANT jack, and VFO B's.
	c.dx(t, dxMessage("xcvrcommand", "<1:6>'AN02;")+dxMessage("xcvrcommand", "<1:6>'AN05;")+dxMessage("xcvrcommand", "<1:6>'AN13;"), "CmdSendTX", "<CmdTX:3>OFF")
	if at := r.sim.State(); at.Antennas != [2]int{2, 3} || at.RX != [2]bool{true, false} {
		t.Errorf("antennas: %+v", at)
	}
	// In pieces, and a radio that transmits.
	for _, s := range []string{"<comm", "and:9>CmdSen", "dTX<parameters:"} {
		io.WriteString(c, s)
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(c, "0>")
	if got, err := c.r.ReadString('F'); got != "<CmdTX:3>OF" {
		t.Errorf("%q, %v", got, err)
	}
	c.r.ReadByte()
	r.sim.Set(func(a *ftdx5000.SimState) { a.On = true })
	until(t, "transmitting", func() bool { return r.b.state().TX })
	c.dx(t, "", "CmdSendTX", "<CmdTX:2>ON")
	r.sim.Set(func(a *ftdx5000.SimState) { a.On = false })
	if k := r.sim.Keyed(); len(k) > 0 {
		t.Error("keyed:", k)
	}
}

// With a radio that doesn't answer nothing is said of it, whatever was so before.
func TestDXLabSilent(t *testing.T) {
	r := start(t)
	r.sim.Set(func(a *ftdx5000.SimState) { a.Silent = true })
	until(t, "gone", func() bool { return !r.b.state().OK })
	for _, q := range []string{"CmdSendTX", "CmdGetFreq", "CmdGetTXFreq", "CmdSendMode", "CmdSendSplit"} {
		t.Run(q, func(t *testing.T) {
			t.Parallel()
			c := r.join(t, r.b.serveDXLab, "logger.exe")
			c.SetDeadline(time.Now().Add(8 * time.Second))
			io.WriteString(c, dxMessage(q))
			if got, err := io.ReadAll(c.r); err != nil || len(got) > 0 {
				t.Errorf("%q, %v", got, err)
			}
		})
	}
}

// One that connects for each look is one program in the window. One that may look only sets nothing.
func TestDXLabShort(t *testing.T) {
	r := start(t)
	r.b.linger = 200 * time.Millisecond
	count := func() int { r.b.mu.Lock(); defer r.b.mu.Unlock(); return len(r.b.programs) }
	for range 5 {
		c := r.join(t, r.b.serveDXLab, "logger.exe")
		c.dx(t, "", "CmdSendSplit", "<CmdSplit:3>OFF")
		c.Close()
	}
	r.b.mu.Lock()
	if len(r.b.programs) != 1 || r.b.programs[0].Asked != 5 {
		t.Errorf("%d programs", len(r.b.programs))
	}
	r.b.mu.Unlock()
	r.b.look("logger.exe", true)
	c := r.join(t, r.b.serveDXLab, "logger.exe")
	c.dx(t, dxMessage("CmdSetFreq", "<xcvrfreq:5>14074"), "CmdGetFreq", "<CmdFreq:10>50,313.000")
	time.Sleep(2 * r.b.linger)
	if n := count(); n != 1 {
		t.Errorf("%d programs, with one connected", n)
	}
	// Something else that connects there gets nothing.
	odd := r.join(t, r.b.serveDXLab, "odd")
	odd.SetDeadline(time.Now().Add(3 * time.Second))
	go io.WriteString(odd, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	if got, err := io.ReadAll(odd.r); err != nil || len(got) > 0 {
		t.Errorf("%q, %v", got, err)
	}
	c.Close()
	until(t, "gone from the window", func() bool { return count() == 0 })
}

// Commander's address is never taken from beside it: Windows would allow that.
func TestTaken(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := free(addr); err == nil || !strings.Contains(err.Error(), "has "+addr+" already") {
		t.Error(err)
	}
	l.Close()
	if err := free(addr); err != nil {
		t.Error(err)
	}
}
