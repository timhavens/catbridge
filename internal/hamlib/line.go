package hamlib

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"catbridge/internal/ftdx5000"
)

// requests is all that Hamlib is ever asked. None of it makes a radio transmit: T, which
// does, isn't there, nor are the tuner, Morse, voice memories, power on and off, and raw commands.
var requests = regexp.MustCompile(`^(f|m|t|s|i|x|l (STRENGTH|SWR|ALC|RFPOWER_METER_WATTS)|[FI] [0-9]{5,11}|[MX] [A-Z]{2,6} -1|S (0 (VFOA|Main)|1 (VFOB|Sub)))$`)

// mark goes after each request. rigctl answers it out of its own settings and the radio hears
// nothing of it, so its answer is where the request's own ends. The prompt can't tell that:
// a rigctl made with libedit, as Homebrew's is, writes none to another program.
const (
	mark   = `\chk_vfo`
	prompt = "Rig command: "
)

var marked = regexp.MustCompile(`(?i)chkvfo:? *[0-9]+\r?\n`)

var (
	openWait = 15 * time.Second // Hamlib tries several times itself
	askWait  = 6 * time.Second
	quitWait = 2 * time.Second

	errKnows  = errors.New("the radio doesn't know that")
	errSilent = errors.New("the radio doesn't answer")
	errGone   = errors.New("Hamlib has ended")
)

// Options are how a radio is reached.
type Options struct {
	Exe      string
	ID       int
	Port     string // "" for Dummy
	Baud     int
	RTS, DTR bool // off, as either can key a radio
}

// Line is a radio by way of Hamlib. It takes and gives an FTDX-5000's commands, as a COM
// port with one does. One goroutine at a time uses it.
type Line struct {
	caps caps
	cmd  *exec.Cmd
	in   io.WriteCloser
	from chan string // Hamlib's answers
	over chan struct{}
	out  []byte

	split  bool
	hzB    int    // where it sends in split, as last read or set
	modeB  string //
	setB   bool   // to be set when split goes on
	setMB  bool
	mu     sync.Mutex
	values map[string]float64 // meters as Hamlib has them
}

// Open starts Hamlib with one radio, and makes sure that the radio answers.
func Open(o Options) (*Line, error) {
	c, err := dump(o.Exe, o.ID)
	if err != nil {
		return nil, err
	}
	args := []string{"-m", strconv.Itoa(o.ID)}
	if c.can["get PTT"] == "Y" {
		args = append(args, "-P", "RIG") // whether it transmits is read from the radio, and no line of the port has to do with it
	}
	if o.ID != Dummy {
		if !c.com {
			return nil, fmt.Errorf("Hamlib doesn't reach the %s by a serial port", c.name)
		}
		if !portThere(o.Port) {
			return nil, fmt.Errorf(noPort, o.Port)
		}
		on := map[bool]string{true: "ON", false: "OFF"}
		args = append(args, "-r", device+o.Port, "-s", strconv.Itoa(o.Baud), "-C", "serial_handshake=None,rts_state="+on[o.RTS]+",dtr_state="+on[o.DTR])
	}
	l := &Line{caps: c, cmd: exec.Command(o.Exe, args...), from: make(chan string, 1), over: make(chan struct{}), values: map[string]float64{}}
	hide(l.cmd)
	if l.in, err = l.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := l.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := l.cmd.Start(); err != nil {
		return nil, fmt.Errorf("Hamlib can't be started: %w", err)
	}
	go l.listen(out)
	if _, err = io.WriteString(l.in, mark+"\n"); err == nil {
		_, err = l.answer(openWait)
	}
	if err == nil {
		_, err = l.ask("f")
	}
	if err != nil {
		l.Close()
		why := fmt.Sprintf("no %s answers on %s at %d baud, or another program has the port", c.name, o.Port, o.Baud)
		if c.handshake && !o.RTS {
			why += ". This model can wait for RTS, which CAT Bridge leaves off: see -rts"
		}
		return nil, errors.New(why)
	}
	return l, nil
}

// listen gives each answer: what comes before the next mark's.
func (l *Line) listen(out io.Reader) {
	defer func() { l.cmd.Wait(); close(l.over) }()
	defer close(l.from)
	text, buf := "", make([]byte, 4096)
	for {
		n, err := out.Read(buf)
		text += string(buf[:n])
		for {
			at := marked.FindStringIndex(text)
			if at == nil {
				break
			}
			one := strings.ReplaceAll(text[:at[0]], prompt, "")
			text = text[at[1]:]
			l.from <- strings.ReplaceAll(one, "\r", "")
		}
		if err != nil {
			return
		}
		if len(text) > 1<<20 {
			text = ""
		}
	}
}

func (l *Line) answer(wait time.Duration) (string, error) {
	select {
	case a, ok := <-l.from:
		if !ok {
			return "", errGone
		}
		return a, nil
	case <-time.After(wait): // a late answer would be taken for the next one's
		l.cmd.Process.Kill()
		return "", errGone
	}
}

// ask is one request, and the values of its answer in order.
func (l *Line) ask(q string) ([]string, error) {
	if !requests.MatchString(q) {
		return nil, fmt.Errorf("%q: %w", q, ftdx5000.ErrRefused)
	}
	if _, err := io.WriteString(l.in, q+"\n"+mark+"\n"); err != nil {
		return nil, errGone
	}
	a, err := l.answer(askWait)
	if err != nil {
		return nil, err
	}
	if strings.Contains(a, "error = ") {
		for _, known := range []string{"Invalid parameter", "not implemented", "not available", "rejected", "VFO not targetable", "Argument out of domain", "Invalid VFO"} {
			if strings.Contains(a, known) {
				return nil, errKnows
			}
		}
		return nil, errSilent
	}
	var values []string
	for line := range strings.Lines(a) {
		if _, v, ok := strings.Cut(strings.TrimSpace(line), ": "); ok {
			values = append(values, strings.TrimSpace(v))
		}
	}
	if len(values) == 0 && strings.Contains("fmtsixl", q[:1]) {
		return nil, errSilent
	}
	return values, nil
}

// Name is the radio's.
func (l *Line) Name() string { return l.caps.name }

// Lacks is what can't be read: tx, s, power, swr, alc.
func (l *Line) Lacks() []string {
	lacks := []string{}
	if l.caps.can["get PTT"] != "Y" {
		lacks = append(lacks, "tx")
	}
	for _, v := range [][2]string{{"s", "STRENGTH"}, {"power", "RFPOWER_METER_WATTS"}, {"swr", "SWR"}, {"alc", "ALC"}} {
		if !l.caps.levels[v[1]] {
			lacks = append(lacks, v[0])
		}
	}
	return lacks
}

// Value is the meter that was last read by q, such as "SM0;", in Hamlib's own measure: dB
// over S9, watts, SWR and 0 to 1.
func (l *Line) Value(q string) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.values[q]
}

var settings = regexp.MustCompile(`^(F[AB][0-9]{8,11}|MD[01][1-9A-C]|FT[23]|VS0);$`)

// Check is ftdx5000.Check for what such a radio takes.
func (l *Line) Check(c string) (asks bool, err error) {
	switch c {
	case "ID;", "IF;", "OI;", "TX;", "FT;", "FA;", "FB;", "MD0;", "MD1;", "SM0;", "RM4;", "RM5;", "RM6;", "VS;":
		return true, nil
	}
	if settings.MatchString(c) {
		return false, nil
	}
	return false, fmt.Errorf("%s: %w", strings.TrimSuffix(c, ";"), ftdx5000.ErrRefused)
}

// Write takes one or more commands. What is asked waits for Read.
func (l *Line) Write(p []byte) (int, error) {
	for c := range strings.SplitAfterSeq(string(p), ";") {
		if c == "" {
			continue
		}
		a, err := "", error(nil)
		if _, err = l.Check(c); err == nil {
			a, err = l.do(c)
		}
		switch {
		case errors.Is(err, errGone):
			return 0, err
		case errors.Is(err, errSilent): // nor to what comes after
			return len(p), nil
		case err != nil:
			a = "?;"
		}
		l.out = append(l.out, a...)
	}
	return len(p), nil
}

func (l *Line) Read(p []byte) (int, error) {
	if len(l.out) == 0 {
		time.Sleep(20 * time.Millisecond)
		return 0, nil
	}
	n := copy(p, l.out)
	l.out = l.out[n:]
	return n, nil
}

// do is one command, and its answer if it has one.
func (l *Line) do(c string) (string, error) {
	switch c {
	case "ID;":
		return "ID" + ftdx5000.ID + ";", nil
	case "IF;", "FA;", "MD0;":
		return l.tuned(c, func() (int, string, error) { return l.vfo("f", "m") })
	case "OI;", "FB;", "MD1;":
		return l.tuned(c, l.other)
	case "TX;":
		if l.caps.can["get PTT"] != "Y" {
			return "", errKnows
		}
		v, err := l.ask("t")
		if err != nil {
			return "", err
		}
		if v[0] == "0" {
			return "TX0;", nil
		}
		return "TX2;", nil
	case "FT;":
		if l.caps.can["get Split VFO"] == "Y" {
			v, err := l.ask("s")
			if err != nil {
				return "", err
			}
			l.split = v[0] != "0"
		}
		return map[bool]string{true: "FT1;", false: "FT0;"}[l.split], nil
	case "VS;":
		return "VS0;", nil
	case "VS0;":
		return "", nil
	case "SM0;":
		return l.meter(c, "STRENGTH", ftdx5000.OverS9)
	case "RM5;":
		return l.meter(c, "RFPOWER_METER_WATTS", ftdx5000.Watts)
	case "RM6;":
		return l.meter(c, "SWR", ftdx5000.SWR)
	case "RM4;":
		return l.meter(c, "ALC", func(raw int) float64 { return float64(raw) / 255 })
	case "FT2;":
		_, err := l.ask("S 0 " + l.caps.a)
		if err == nil {
			l.split = false
		}
		return "", err
	case "FT3;":
		return "", l.splitOn()
	}
	kind, value := c[:2], strings.TrimSuffix(c[2:], ";")
	if kind == "MD" {
		kind, value = c[:3], ftdx5000.Modes[c[3]]
	} else {
		value = strings.TrimLeft(value, "0")
	}
	switch kind {
	case "FA":
		_, err := l.ask("F " + value)
		return "", err
	case "MD0":
		_, err := l.ask("M " + value + " -1")
		return "", err
	case "FB":
		l.hzB, _ = strconv.Atoi(value)
		if l.setB = true; l.split {
			return "", l.sendB()
		}
	case "MD1":
		l.modeB = value
		if l.setMB = true; l.split {
			return "", l.sendB()
		}
	}
	return "", nil
}

// splitOn has the radio send where hzB says. Until split is on, Hamlib can take a frequency
// for the other VFO as one for the dial, so it is set right after.
func (l *Line) splitOn() error {
	if _, err := l.ask("S 1 " + l.caps.b); err != nil {
		return err
	}
	l.split = true
	if err := l.sendB(); err != nil { // it would send where it was before
		if _, back := l.ask("S 0 " + l.caps.a); back == nil {
			l.split = false
		}
		return err
	}
	return nil
}

func (l *Line) sendB() error {
	if l.setB {
		if _, err := l.ask(fmt.Sprintf("I %d", l.hzB)); err != nil {
			return err
		}
		l.setB = false
	}
	if l.setMB {
		if _, err := l.ask("X " + l.modeB + " -1"); err != nil {
			return err
		}
		l.setMB = false
	}
	return nil
}

func (l *Line) vfo(f, m string) (int, string, error) {
	v, err := l.ask(f)
	if err != nil {
		return 0, "", err
	}
	hz, err := strconv.ParseFloat(v[0], 64)
	if err != nil || !(hz >= 0 && hz < 1e11) {
		return 0, "", errSilent
	}
	if v, err = l.ask(m); err != nil {
		return 0, "", err
	}
	return int(hz), v[0], nil
}

// other is where it sends in split. Some radios have to switch to the other VFO and back to
// tell, which is no way to look every second: of those only what was set is known.
func (l *Line) other() (int, string, error) {
	if l.split && !l.setB && l.caps.can["get Split Freq"] == "Y" && l.caps.can["get Split Mode"] == "Y" {
		hz, mode, err := l.vfo("i", "x")
		if err != nil {
			return 0, "", err
		}
		l.hzB, l.modeB = hz, mode
	}
	if l.hzB == 0 {
		return 0, "", errKnows
	}
	return l.hzB, l.modeB, nil
}

// tuned writes a VFO as the FTDX-5000 does, with more digits from 100 MHz up.
func (l *Line) tuned(c string, read func() (int, string, error)) (string, error) {
	hz, mode, err := read()
	if err != nil {
		return "", err
	}
	code := ftdx5000.ModeCode(mode)
	if code == 0 {
		code = '0' // one that the FTDX-5000 hasn't
	}
	switch c = strings.TrimSuffix(c, ";"); c {
	case "FA", "FB":
		return fmt.Sprintf("%s%08d;", c, hz), nil
	case "MD0", "MD1":
		return fmt.Sprintf("%s%c;", c, code), nil
	}
	return fmt.Sprintf("%s001%08d+000000%c00000;", c, hz, code), nil
}

func (l *Line) meter(c, level string, scale func(int) float64) (string, error) {
	if !l.caps.levels[level] {
		return "", errKnows
	}
	v, err := l.ask("l " + level)
	if err != nil {
		return "", err
	}
	x, err := strconv.ParseFloat(v[0], 64)
	if err != nil {
		return "", errSilent
	}
	l.mu.Lock()
	l.values[c] = x
	l.mu.Unlock()
	raw := 0 // the nearest that the FTDX-5000 would give
	for i := range 256 {
		if d, best := scale(i)-x, scale(raw)-x; d*d < best*best {
			raw = i
		}
	}
	return fmt.Sprintf("%s%03d;", strings.TrimSuffix(c, ";"), raw), nil
}

// Close ends Hamlib, which gives the port back.
func (l *Line) Close() error {
	l.in.Close()
	go func() { // so that it is never held up by an answer that nobody waits for
		for range l.from {
		}
	}()
	select {
	case <-l.over:
	case <-time.After(quitWait):
		l.cmd.Process.Kill()
		<-l.over
	}
	return nil
}
