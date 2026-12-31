package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"catbridge/internal/ftdx5000"
)

// DXLab Commander's messages over TCP, so that programs set to Commander need no new
// settings: JTDX, WSJT-X and others. Written from its published list of 2019-07-11,
// and answers as Commander 16.3.4 gives them.
//
// Not taken: CmdTX and cwchars, which transmit, the user's own command sequences, and
// CmdSyncIcom. xcvrcommand is the radio's own language, by the closed list like any other.

const (
	dxlabMost   = 4096             // no message is that long
	dxlabLinger = 10 * time.Second // some programs connect afresh for each look: they stay in the window that long
)

// dxlabModes are Commander's names for the radio's modes, by Hamlib's.
var dxlabModes = map[string]string{"LSB": "LSB", "USB": "USB", "CW": "CW", "CWR": "CW-R", "AM": "AM", "FM": "FM", "FMN": "FM", "PKTFM": "FM",
	"RTTY": "RTTY", "RTTYR": "RTTY-R", "PKTLSB": "DATA-L", "PKTUSB": "DATA-U"}

// dxlabCodes are the other way about.
var dxlabCodes = map[string]byte{"LSB": '1', "USB": '2', "CW": '3', "FM": '4', "AM": '5', "RTTY": '6', "CW-R": '7', "DATA-L": '8', "PKT": '8', "RTTY-R": '9', "DATA-U": 'C', "PKT-R": 'C'}

var errMessage = errors.New("that isn't a message")

// dxlabField takes the first field, "<name:length>value", from s. ok is false while more is to come.
func dxlabField(s string) (name, value, rest string, ok bool, err error) {
	if s == "" {
		return "", "", "", false, nil
	}
	head, after, found := strings.Cut(s, ">")
	if s[0] != '<' || !found && len(s) > 64 {
		return "", "", "", false, errMessage
	}
	if !found {
		return "", "", s, false, nil
	}
	name, size, _ := strings.Cut(head[1:], ":")
	n, err := strconv.Atoi(size)
	if err != nil || n < 0 || n > dxlabMost {
		return "", "", "", false, errMessage
	}
	if len(after) < n {
		return "", "", s, false, nil
	}
	return strings.ToLower(name), after[:n], after[n:], true, nil
}

// dxlabHz reads kHz as a program writes them: 50313, 50313.5 or 50,313.000.
func dxlabHz(s string) (int, error) {
	whole, part := strings.TrimSpace(s), ""
	if i := strings.LastIndexAny(whole, ".,"); i >= 0 {
		whole, part = whole[:i], whole[i+1:]
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		if strings.ContainsRune(".,' \u00a0\ufffd", r) { // between the thousands
			return -1
		}
		return 'x'
	}, whole)
	khz, err := strconv.ParseFloat(digits+"."+part, 64)
	if err != nil || !(khz >= 30 && khz <= highest/1000) {
		return 0, fmt.Errorf("%q isn't a frequency", s)
	}
	return int(math.Round(khz * 1000)), nil
}

// dxlabKHz writes them as Commander does: 50,313.000.
func dxlabKHz(hz int) string {
	s := fmt.Sprintf("%d.%03d", hz/1000, hz%1000)
	for i := strings.IndexByte(s, '.') - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (b *bridge) serveDXLab(conn io.ReadWriter, name string) {
	p := b.joinShort(name, "Commander")
	defer b.leaveShort(p)
	in, buf := "", make([]byte, 1024)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return
		}
		in += string(buf[:n])
		for {
			in = strings.TrimLeft(in, "\r\n ")
			first, command, rest, ok, bad := dxlabField(in)
			var second, params string
			if ok {
				second, params, rest, ok, bad = dxlabField(rest)
			}
			if bad != nil || len(in) > 2*dxlabMost || ok && (first != "command" || second != "parameters") {
				b.note(p, fmt.Sprintf("%.40q", in), errMessage.Error(), false, true)
				return
			}
			if !ok {
				break
			}
			in = rest
			a, set, refused, err := b.dxlab(p, command, params)
			said := a
			if err != nil {
				said = err.Error()
			}
			if err != nil || !strings.EqualFold(command, nullCommand) { // that comes several times a second
				b.note(p, strings.TrimSpace(command+" "+params), said, set, refused)
			}
			if err != nil && !set {
				// Nothing is better than an old answer: whether it transmits is used to keep a
				// receiver safe. The program sees at once that there is none, and tries again.
				return
			}
			if a != "" {
				if _, err := io.WriteString(conn, a); err != nil {
					return
				}
			}
		}
	}
}

// dxlab is one message. Commander answers nothing to those that set something, whatever comes of them.
func (b *bridge) dxlab(p *program, command, params string) (a string, set, refused bool, err error) {
	with := map[string]string{}
	for rest := params; rest != ""; {
		name, value, more, ok, bad := dxlabField(rest)
		if bad != nil || !ok {
			break // cwchars has text there
		}
		with[name], rest = strings.TrimSpace(value), more
	}
	yes := func(name string) bool { return strings.EqualFold(with[name], "Y") }
	field := func(name, value string) (string, bool, bool, error) {
		return fmt.Sprintf("<%s:%d>%s", name, len(value), value), false, false, nil
	}
	onOff := func(name string, on bool) (string, bool, bool, error) {
		return field(name, map[bool]string{true: "ON", false: "OFF"}[on])
	}
	change := func(cs ...string) (string, bool, bool, error) {
		for _, c := range cs {
			if err := b.change(p, c); err != nil {
				return "", true, errors.Is(err, errLook) || errors.Is(err, ftdx5000.ErrRefused), err
			}
		}
		return "", true, false, nil
	}
	wrong := func(err error) (string, bool, bool, error) { return "", true, true, err }
	split := func() (bool, error) {
		_, err := b.read("FT;", freshFor)
		return b.state().Split, err
	}

	switch strings.ToLower(command) {
	case "cmdgetfreq", "cmdsendfreq":
		if _, err := b.read("IF;", freshFor); err != nil {
			return "", false, false, err
		}
		return field("CmdFreq", dxlabKHz(b.state().Hz))
	case "cmdgettxfreq", "cmdsendtxfreq":
		on, err := split()
		if err != nil {
			return "", false, false, err
		}
		q := "IF;"
		if on {
			q = "OI;"
		}
		if _, err := b.read(q, freshFor); err != nil {
			return "", false, false, err
		}
		if on {
			return field("CmdTXFreq", dxlabKHz(b.state().HzB))
		}
		return field("CmdTXFreq", dxlabKHz(b.state().Hz))
	case "cmdsendmode":
		if _, err := b.read("IF;", freshFor); err != nil {
			return "", false, false, err
		}
		return field("CmdMode", dxlabModes[b.state().Mode])
	case "cmdsendsplit":
		on, err := split()
		if err != nil {
			return "", false, false, err
		}
		return onOff("CmdSplit", on)
	case "cmdsendtx":
		if _, err := b.read("TX;", freshFor); err != nil {
			return "", false, false, err
		}
		return onOff("CmdTX", b.state().TX)

	case "cmdsetfreq", "cmdsetfreqmode", "cmdsettxfreq", "cmdqsxsplit":
		hz, err := dxlabHz(with["xcvrfreq"])
		if err == nil && hz > b.top() {
			err = fmt.Errorf("%q isn't a frequency for this radio", with["xcvrfreq"])
		}
		if err != nil {
			return wrong(err)
		}
		a, b8 := fmt.Sprintf("FA%08d;", hz), fmt.Sprintf("FB%08d;", hz)
		switch strings.ToLower(command) {
		case "cmdsetfreq":
			return change(a)
		case "cmdsettxfreq":
			on, err := split()
			if err != nil {
				return "", true, false, err
			}
			if on {
				return change(b8)
			}
			return change(a)
		case "cmdsetfreqmode":
			code := dxlabCodes[strings.ToUpper(with["xcvrmode"])]
			if code == 0 {
				return wrong(fmt.Errorf("the radio has no mode %q", with["xcvrmode"]))
			}
			cs := []string{a, fmt.Sprintf("MD0%c;", code)}
			if !yes("preservesplitanddual") {
				cs = append(cs, "FT2;")
			}
			return change(cs...)
		}
		// Where it will transmit is set before split has it transmit there.
		cs := []string{b8}
		if !yes("suppressmodechange") {
			if _, err := b.read("IF;", freshFor); err != nil {
				return "", true, false, err
			}
			if code := ftdx5000.ModeCode(b.state().Mode); code != 0 {
				cs = append(cs, fmt.Sprintf("MD1%c;", code))
			}
		}
		return change(append(cs, "FT3;")...)
	case "cmdsetmode":
		code := dxlabCodes[strings.ToUpper(with["1"])]
		if code == 0 {
			return wrong(fmt.Errorf("the radio has no mode %q", with["1"]))
		}
		return change(fmt.Sprintf("MD0%c;", code))
	case "cmdsplit":
		switch strings.ToLower(with["1"]) {
		case "on":
			return change("FT3;")
		case "off":
			return change("FT2;")
		}
		return wrong(errMessage)
	case "xcvrcommand":
		text, ok := strings.CutPrefix(with["1"], "'") // without it, Commander takes it for hexadecimal
		if !ok || !strings.HasSuffix(text, ";") {
			return wrong(errMessage)
		}
		cs := strings.SplitAfter(strings.TrimSuffix(text, ";"), ";")
		cs[len(cs)-1] += ";"
		for _, c := range cs { // all or none
			if asks, err := b.check(c); err != nil || asks {
				return wrong(errors.Join(err, ftdx5000.ErrRefused))
			}
		}
		return change(cs...)
	case "cmdreceiverwidth": // not one of Commander's, and not for the radio (width.go)
		hz, err := b.tellWidth(p.Name, with["1"])
		if err != nil {
			return "", false, true, err
		}
		return field("CmdReceiverWidth", strconv.Itoa(hz))
	case "cmdnullcat": // for no radio at all (nullcat.go)
		if b.nulls == nil {
			return "", false, true, ftdx5000.ErrRefused
		}
		a, err := b.nulls.tell(with)
		if err != nil {
			return field("CmdNullCAT", "! "+err.Error())
		}
		return field("CmdNullCAT", a)
	case "cmdbridge": // which ways in this one has, for DeepDX: it isn't Commander
		if b.nulls == nil {
			return "", false, true, ftdx5000.ErrRefused
		}
		return field("CmdBridge", fmt.Sprintf("%d %d %d", b.ways.Commander, b.ways.Hamlib, b.ways.Yaesu))
	case "cmdrx": // never sent to the radio
		return "", true, false, nil
	}
	return wrong(ftdx5000.ErrRefused)
}

// joinShort is join for programs that connect for a moment, over and over: those of one
// name are one in the window, and it stays there in between.
func (b *bridge) joinShort(name, kind string) *program {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.programs, func(p *program) bool { return p.Name == name && p.Kind == kind })
	if i < 0 {
		i = len(b.programs)
		b.add(name, kind)
	}
	b.programs[i].here++
	return b.programs[i]
}

func (b *bridge) leaveShort(p *program) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p.here--
	p.left = time.Now()
	if p.here > 0 {
		return
	}
	left := p.left
	time.AfterFunc(b.linger, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if p.here == 0 && p.left.Equal(left) {
			b.programs = slices.DeleteFunc(b.programs, func(o *program) bool { return o == p })
		}
	})
}
