package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"catbridge/internal/ftdx5000"
)

// Hamlib's network language, as its rigctld speaks it: JTDX and WSJT-X have it as "Hamlib
// NET rigctl". Written from what the rigctld that comes with JTDX answers (2026-12-28).
//
// Of what can be asked for, keying is refused: those programs key by a port of their own.
const (
	rigInvalid = "RPRT -1\n"
	rigIO      = "RPRT -6\n"
	rigNone    = "RPRT -11\n" // not available
	rigDone    = "RPRT 0\n"
)

// Hamlib's bits for the levels.
const levelBits = 1<<28 | 1<<29 | 1<<30 | 1<<32 | 1<<39 // SWR, ALC, STRENGTH, RFPOWER_METER, RFPOWER_METER_WATTS

// dumpState is what a program is told of the radio as it connects. It has no ptt_type: Hamlib
// takes that in place of the program's own setting, so a "none" there kept JTDX from keying
// the radio by RTS on its own port (2026-12-28).
var dumpState = func() string {
	const modes, tx = "0x20201dbf", "0x20201c3e" // what the radio receives and sends in
	return "1\n1032\n0\n" +
		"30000.000000 60000000.000000 " + modes + " -1 -1 0x3 0x1f\n0 0 0 0 0 0 0\n" +
		"1800000.000000 54000000.000000 " + tx + " 5000 200000 0x3 0xf\n0 0 0 0 0 0 0\n" +
		modes + " 10\n0 0\n" +
		"0xc0c 4000\n0x192 2400\n0x20000001 9000\n0x201020 16000\n0 0\n" +
		"9999\n9999\n0\n0\n0\n0\n0x0\n0x0\n" +
		fmt.Sprintf("0x%x\n0x0\n0x0\n0x0\n", uint64(levelBits)) +
		"vfo_ops=0x0\ntargetable_vfo=0x3\nhas_set_vfo=1\nhas_get_vfo=1\nhas_set_freq=1\nhas_get_freq=1\n" +
		"has_set_conf=0\nhas_get_conf=0\nhas_power2mW=0\nhas_mW2power=0\nhas_get_ant=0\nhas_set_ant=0\ntimeout=0\nrig_model=1032\ndone\n"
}()

// dumpState is that with another radio's range and meters.
func (b *bridge) dumpState() string {
	d := b.driver()
	if d == nil {
		return dumpState
	}
	bits := uint64(levelBits)
	for _, l := range d.Lacks() {
		bits &^= map[string]uint64{"s": 1 << 30, "power": 1<<32 | 1<<39, "swr": 1 << 28, "alc": 1 << 29}[l]
	}
	top := fmt.Sprintf(" %d.000000 ", highest)
	return strings.NewReplacer("30000.000000 60000000.000000 ", "30000.000000"+top, "1800000.000000 54000000.000000 ", "100000.000000"+top, fmt.Sprintf("0x%x\n", uint64(levelBits)), fmt.Sprintf("0x%x\n", bits)).Replace(dumpState)
}

var rigLong = map[string]string{
	"get_freq": "f", "set_freq": "F", "get_mode": "m", "set_mode": "M", "get_vfo": "v", "set_vfo": "V", "get_ptt": "t", "set_ptt": "T",
	"get_split_vfo": "s", "set_split_vfo": "S", "get_split_freq": "i", "set_split_freq": "I", "get_split_mode": "x", "set_split_mode": "X",
	"get_level": "l", "quit": "q", "exit": "q",
}

func (b *bridge) serveRigctl(conn io.ReadWriter, name string) {
	p := b.join(name, "Hamlib")
	defer b.leave(p)
	in := bufio.NewScanner(conn)
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if long, ok := strings.CutPrefix(f[0], `\`); ok {
			if f[0] = long; rigLong[long] != "" {
				f[0] = rigLong[long]
			}
		}
		if f[0] == "q" {
			return
		}
		a, set, refused := b.rigctl(p, f)
		short := strings.TrimSpace(strings.ReplaceAll(a, "\n", " "))
		if len(short) > 60 {
			short = short[:60] + "…"
		}
		b.note(p, line, short, set, refused)
		if _, err := io.WriteString(conn, a); err != nil {
			return
		}
	}
}

func rigFailed(err error) string {
	switch {
	case errors.Is(err, errUnknown):
		return rigInvalid
	case errors.Is(err, errLook), errors.Is(err, ftdx5000.ErrRefused):
		return rigNone
	}
	return rigIO
}

// width is what Hamlib is told of the filter, as the radio's own is not read. For a sideband
// it is as wide as any: JTDX can keep to it, and with 2400 it decoded next to nothing above
// that, where a wide receiver beside the radio had signals (2026-12-29).
func width(mode string) int {
	switch mode {
	case "CW", "CWR", "RTTY", "RTTYR":
		return 500
	case "AM":
		return 9000
	case "FM", "PKTFM", "FMN":
		return 16000
	}
	return 4000
}

func (b *bridge) rigctl(p *program, f []string) (a string, set, refused bool) {
	// chk_vfo says that a command may name its VFO, before all else: in split a program
	// asks for B's frequency so, and would get A's otherwise.
	other := false
	if len(f) > 1 && f[0] != "V" {
		switch f[1] {
		case "VFOB", "Sub":
			other = true
			fallthrough
		case "VFOA", "Main", "currVFO", "VFO":
			f = append([]string{f[0]}, f[2:]...)
		}
	}
	either := func(a, b string) string {
		if other {
			return b
		}
		return a
	}
	arg := func(i int) string {
		if len(f) > i {
			return f[i]
		}
		return ""
	}
	change := func(c string) (string, bool, bool) {
		if err := b.change(p, c); err != nil {
			return rigFailed(err), true, errors.Is(err, errLook) || errors.Is(err, ftdx5000.ErrRefused)
		}
		return rigDone, true, false
	}
	// tuned is a VFO's frequency and mode.
	tuned := func(q string) (hz int, mode string, err error) {
		if _, err = b.read(q, freshFor); err != nil {
			return 0, "", err
		}
		s := b.state()
		if q == "OI;" {
			return s.HzB, s.ModeB, nil
		}
		return s.Hz, s.Mode, nil
	}
	freq := func(q string) (string, bool, bool) {
		hz, _, err := tuned(q)
		if err != nil {
			return rigFailed(err), false, false
		}
		return fmt.Sprintf("%d\n", hz), false, false
	}
	mode := func(q string) (string, bool, bool) {
		_, m, err := tuned(q)
		if err != nil {
			return rigFailed(err), false, false
		}
		return fmt.Sprintf("%s\n%d\n", m, width(m)), false, false
	}
	setFreq := func(c string) (string, bool, bool) {
		hz, err := strconv.ParseFloat(arg(1), 64)
		if err != nil || !(hz >= 30000 && hz <= float64(b.top())) {
			return rigInvalid, true, false
		}
		return change(fmt.Sprintf("%s%08.0f;", c, math.Round(hz)))
	}
	setMode := func(c string) (string, bool, bool) {
		m := ftdx5000.ModeCode(arg(1))
		if m == 0 {
			return rigInvalid, true, false
		}
		return change(fmt.Sprintf("%s%c;", c, m))
	}
	switch f[0] {
	case "chk_vfo":
		return "1\n", false, false
	case "dump_state":
		return b.dumpState(), false, false
	case "get_lock_mode": // asked before each change of mode. A client that is refused it waits forever (Hamlib 5.0 git, 2026-12-28)
		return "0\n" + rigDone, false, false
	case "get_powerstat":
		if b.state().OK {
			return "1\n", false, false
		}
		return "0\n", false, false
	case "f":
		return freq(either("IF;", "OI;"))
	case "i":
		return freq("OI;")
	case "m":
		return mode(either("IF;", "OI;"))
	case "x":
		return mode("OI;")
	case "F":
		return setFreq(either("FA", "FB"))
	case "I":
		return setFreq("FB")
	case "M":
		return setMode(either("MD0", "MD1"))
	case "X":
		return setMode("MD1")
	case "v":
		return "VFOA\n", false, false
	case "V":
		if arg(1) == "VFOA" || arg(1) == "Main" || arg(1) == "currVFO" {
			return rigDone, true, false
		}
		return rigNone, true, false
	case "s":
		if _, err := b.read("FT;", freshFor); err != nil {
			return rigFailed(err), false, false
		}
		if b.state().Split {
			return "1\nVFOB\n", false, false
		}
		return "0\nVFOA\n", false, false
	case "S":
		switch arg(1) {
		case "0":
			return change("FT2;")
		case "1":
			return change("FT3;")
		}
		return rigInvalid, true, false
	case "t":
		if _, err := b.read("TX;", freshFor); err != nil {
			return rigFailed(err), false, false
		}
		if b.state().TX {
			return "1\n", false, false
		}
		return "0\n", false, false
	case "T": // never sent to the radio, whatever it says
		if arg(1) == "0" {
			return rigDone, true, false
		}
		return rigNone, true, true
	case "l":
		return b.level(arg(1)), false, false
	}
	return rigNone, false, false
}

// level is a meter. An SWR of 0 is that there is none, which JTDX takes so. While receiving the transmitter's are at rest, and the other way about.
func (b *bridge) level(name string) string {
	q := map[string]string{"STRENGTH": "SM0;", "SWR": "RM6;", "ALC": "RM4;", "RFPOWER_METER": "RM5;", "RFPOWER_METER_WATTS": "RM5;"}[name]
	if q == "" {
		return rigInvalid
	}
	tx := b.state().TX
	if tx != (name != "STRENGTH") {
		return map[string]string{"STRENGTH": "-54\n"}[name] + map[bool]string{true: "0.000000\n"}[name != "STRENGTH"]
	}
	if _, err := b.read(q, freshFor); err != nil {
		return rigFailed(err)
	}
	s := b.state()
	switch name {
	case "STRENGTH":
		return fmt.Sprintf("%.0f\n", s.DB)
	case "SWR":
		return fmt.Sprintf("%.6f\n", s.Ratio)
	case "ALC":
		return fmt.Sprintf("%.6f\n", float64(s.ALC)/255)
	case "RFPOWER_METER":
		return fmt.Sprintf("%.6f\n", min(1, s.Watts/200))
	}
	return fmt.Sprintf("%.6f\n", s.Watts)
}
