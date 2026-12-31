package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"catbridge/internal/ftdx5000"
)

// A null CAT is a CAT with no transceiver: what a receiver listens to, for a program that
// only listens too. The program connects as it would for a radio, on ports of this null
// CAT's own, and has the receiver's frequency and mode (2026-12-31).
//
// The receiver tells them on Commander's port, over and over on one connection:
//
//	CmdNullCAT with <id:n> <name:n> <xcvrfreq:n>kHz <xcvrmode:n>, by Hamlib's names, <width:n>Hz and <done:n>
//
// and gets <CmdNullCAT:n>commander hamlib wish hz: its two ports, and what a program last wished,
// numbered; or why it can't, after a "!". The receiver goes there or doesn't, and says with done, and where it is by then,
// that it saw to it. The program waits for that, so it never has an old frequency for a new one.
//
// It never says that it transmits, and what would is refused as everywhere (line.Check).
//
// After those four the answer has what is with DDE: off, on or taken, and the programs that use it.
// With <dde:1>1 the program there may be HDSDR, by DDE (hrd.go).
//
// With <through:n> a program there has a real transceiver for as long as that is said, on the
// same ports: "own" for this CAT Bridge's, or the Yaesu way in of another one on this computer
// (through.go). So a program keeps its settings when a transceiver comes to it and goes again.
const (
	nullCommand   = "CmdNullCAT"
	nullMost      = 99
	nullCommander = 26100 // and its number: below 32768, as WSL reserves thousands of ports above that on some computers
	nullHamlib    = 26300
	nullFresh     = 3 * time.Second // told no later than that: else it answers nothing
	nullGone      = time.Minute
	nullWait      = 600 * time.Millisecond // for the receiver to see to a wish
)

// nullLine is the made-up radio's end of the line. It takes an FTDX-5000's language.
type nullLine struct {
	mu       sync.Mutex
	name     string
	hz       int
	mode     byte
	told     time.Time
	wish     int // its number
	wishHz   int // 0: seen to
	seen     chan struct{}
	in       string
	out      []byte
	come     chan struct{}
	closed   bool
	nullWait time.Duration
	through  through // nil: no transceiver
	meters   map[string]float64
}

func newNullLine() *nullLine {
	return &nullLine{come: make(chan struct{}, 1), seen: make(chan struct{}), nullWait: nullWait}
}

func (l *nullLine) open() (io.ReadWriteCloser, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed, l.in, l.out = false, "", nil
	return l, nil
}

func (l *nullLine) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return nil
}

func (l *nullLine) Name() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.name
}
func (l *nullLine) Lacks() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.through != nil {
		return nil
	}
	return []string{"s", "power", "swr", "alc"}
}
func (l *nullLine) Value(q string) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.meters[q]
}

// Check is the closed list: what a radio is asked here, and where it listens. TX; only asks.
func (l *nullLine) Check(c string) (asks bool, err error) {
	s, ok := strings.CutSuffix(c, ";")
	if !ok || strings.Contains(s, ";") {
		return false, fmt.Errorf("%q isn't a command", c)
	}
	switch s {
	case "ID", "IF", "OI", "TX", "FT", "FA", "FB", "MD0", "MD1", "SM0", "RM4", "RM5", "RM6", "AN0", "AN1":
		return true, nil
	case "FT0", "FT1", "FT2", "FT3":
		return false, nil
	}
	if v, ok := strings.CutPrefix(s, "MD"); ok && len(v) == 2 && (v[0] == '0' || v[0] == '1') && ftdx5000.Modes[v[1]] != "" {
		return false, nil
	}
	if n := len(s) - 2; (strings.HasPrefix(s, "FA") || strings.HasPrefix(s, "FB")) && n >= 8 && n <= 11 && strings.Trim(s[2:], "0123456789") == "" {
		return false, nil
	}
	return false, fmt.Errorf("%s: %w", s, ftdx5000.ErrRefused)
}

// tell is what the receiver says of itself. done is the wish it saw to.
func (l *nullLine) tell(name string, hz int, mode byte, done int) (wish, wishHz int, back bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	back = time.Since(l.told) > nullFresh
	l.name, l.hz, l.mode, l.told = name, hz, mode, time.Now()
	if l.wishHz != 0 && done == l.wish {
		l.wishHz = 0
		close(l.seen)
		l.seen = make(chan struct{})
	}
	return l.wish, l.wishHz, back
}

func (l *nullLine) fresh() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Since(l.told) <= nullFresh
}

func (l *nullLine) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, net.ErrClosed
	}
	l.in += string(b)
	for {
		c, rest, ok := strings.Cut(l.in, ";")
		if !ok {
			break
		}
		l.in = rest
		if time.Since(l.told) <= nullFresh {
			l.out = append(l.out, l.answer(c)...)
		}
	}
	select {
	case l.come <- struct{}{}:
	default:
	}
	return len(b), nil
}

// answer is what c gives. l.mu is held, and let go of while a wish waits.
func (l *nullLine) answer(c string) string {
	if t := l.through; t != nil && c != "ID" {
		l.mu.Unlock()
		a := t.pass(c + ";")
		l.mu.Lock()
		l.read(c, a)
		return a
	}
	switch c {
	case "ID":
		return "ID" + ftdx5000.ID + ";"
	case "IF", "OI":
		return fmt.Sprintf("%s001%08d+000000%c00000;", c, l.hz, l.mode)
	case "FA", "FB":
		return fmt.Sprintf("%s%08d;", c, l.hz)
	case "MD0", "MD1":
		return fmt.Sprintf("%s%c;", c, l.mode)
	case "TX":
		return "TX0;"
	case "FT":
		return "FT0;"
	case "FT0", "FT2":
		return ""
	}
	if v, ok := strings.CutPrefix(c, "FA"); ok {
		hz, err := strconv.Atoi(v)
		if err != nil || hz == l.hz {
			return ""
		}
		l.wish, l.wishHz = l.wish+1, hz
		seen, long := l.seen, l.nullWait
		l.mu.Unlock()
		select {
		case <-seen:
		case <-time.After(long):
		}
		l.mu.Lock()
		return "" // where it is now is asked for next
	}
	if strings.HasPrefix(c, "MD") { // its mode is the receiver's to choose
		return ""
	}
	return "?;" // meters, antennas and split: there are none
}

// Read gives nothing, and no error, when nothing came for 50 ms, as a serial port here does.
func (l *nullLine) Read(b []byte) (int, error) {
	for end := time.After(50 * time.Millisecond); ; {
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return 0, net.ErrClosed
		}
		n := copy(b, l.out)
		l.out = l.out[n:]
		l.mu.Unlock()
		if n > 0 {
			return n, nil
		}
		select {
		case <-l.come:
		case <-end:
			return 0, nil
		}
	}
}

// nullCAT is one, with its ports.
type nullCAT struct {
	id   int
	line *nullLine
	b    *bridge
	in   []net.Listener
	way  string // through where
	dde  bool   // the program there may have it by DDE (hrd.go)
	far  bool   // it came by the relay
	say  string
}

type nullCATs struct {
	mu     sync.Mutex
	all    map[int]*nullCAT
	listen func(port int, serve func(io.ReadWriter, string)) (net.Listener, error)
	quit   chan struct{}
	once   sync.Once
	own    *bridge // this CAT Bridge's transceiver

	noDDE bool    // switched off in the window
	dded  *bridge // the one that has the DDE link
}

func newNullCATs(own *bridge) *nullCATs {
	n := &nullCATs{all: map[int]*nullCAT{}, quit: make(chan struct{}), own: own}
	n.listen = func(port int, serve func(io.ReadWriter, string)) (net.Listener, error) {
		if err := free(address(port)); err != nil {
			return nil, err
		}
		return listen(address(port), serve)
	}
	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-n.quit:
				return
			case <-tick.C:
				n.drop(nullGone)
			}
		}
	}()
	return n
}

// drop ends those that nobody has told anything for that long.
func (n *nullCATs) drop(after time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for id, c := range n.all {
		c.line.mu.Lock()
		old := time.Since(c.line.told) >= after
		c.line.mu.Unlock()
		if old {
			c.close()
			delete(n.all, id)
		}
	}
}

func (n *nullCATs) close() {
	n.once.Do(func() { close(n.quit) })
	n.drop(0)
}

func (c *nullCAT) close() {
	for _, l := range c.in {
		l.Close()
	}
	c.b.close()
	c.line.use(nil)
}

func (n *nullCATs) get(id int) *nullCAT {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.all[id]
	if c == nil {
		c = &nullCAT{id: id, line: newNullLine()}
		c.b = newBridge(c.line.open)
		n.all[id] = c
	}
	return c
}

// serve opens its ports, those that aren't yet. c.line has been told by then.
func (n *nullCATs) serve(c *nullCAT) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(c.in) > 0 {
		return nil
	}
	var in []net.Listener
	for _, v := range []struct {
		port  int
		serve func(io.ReadWriter, string)
	}{{nullCommander + c.id, c.b.serveDXLab}, {nullHamlib + c.id, c.b.serveRigctl}} {
		l, err := n.listen(v.port, v.serve)
		if err != nil {
			for _, l := range in {
				l.Close()
			}
			c.say = fmt.Sprintf("another program has port %d", v.port)
			return errors.New(c.say)
		}
		in = append(in, l)
	}
	c.in, c.say = in, ""
	go c.b.run()
	return nil
}

// tell is one CmdNullCAT.
func (n *nullCATs) tell(with map[string]string) (string, error) { return n.told(with, false) }

// tellFar is for one that the relay brought.
func (n *nullCATs) tellFar(with map[string]string) (string, error) { return n.told(with, true) }

func (n *nullCATs) told(with map[string]string, far bool) (string, error) {
	id, err := strconv.Atoi(with["id"])
	if err != nil || id < 1 || id > nullMost {
		return "", fmt.Errorf("want a null CAT from 1 to %d", nullMost)
	}
	hz, err := dxlabHz(with["xcvrfreq"])
	if err != nil {
		return "", err
	}
	mode := ftdx5000.ModeCode(strings.ToUpper(with["xcvrmode"]))
	if mode == 0 {
		return "", fmt.Errorf("no mode %q", with["xcvrmode"])
	}
	width, _ := strconv.Atoi(with["width"])
	if err := checkWidth(width); err != nil {
		return "", err
	}
	name := with["name"]
	if name == "" {
		name = "a receiver"
	}
	done, _ := strconv.Atoi(with["done"])
	c := n.get(id)
	n.mu.Lock()
	c.dde, c.far = with["dde"] == "1", far
	n.mu.Unlock()
	if far {
		c.line.mu.Lock()
		c.line.nullWait = relayWait
		c.line.mu.Unlock()
	}
	if err := n.lead(c, with["through"]); err != nil {
		return "", err
	}
	wish, wishHz, back := c.line.tell(name, hz, mode, done)
	c.b.typeWidth(width, true)
	if err := n.serve(c); err != nil {
		return "", err
	}
	if back { // it may be waiting to try again
		select {
		case c.b.again <- true:
		default:
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	how, by := n.ddeOf(c)
	return strings.TrimSpace(fmt.Sprintf("%d %d %d %d %s %s", nullCommander+id, nullHamlib+id, wish, wishHz, how, strings.Join(by, ", "))), nil
}

// nullState is one for the window.
type nullState struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	OK        bool     `json:"ok"`
	Hz        int      `json:"hz"`
	Mode      string   `json:"mode"`
	Commander string   `json:"commander"`
	Hamlib    string   `json:"hamlib"`
	Programs  []string `json:"programs"`
	Say       string   `json:"say,omitempty"`
	Through   string   `json:"through,omitempty"`
	DDE       string   `json:"dde"` // off, on, or taken by another one
	By        []string `json:"dde_programs,omitempty"`
}

func (n *nullCATs) state() []nullState {
	out := []nullState{}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, c := range n.all {
		s := nullState{ID: c.id, OK: c.line.fresh(), Commander: address(nullCommander + c.id), Hamlib: address(nullHamlib + c.id), Programs: []string{}, Say: c.say, Through: c.way}
		s.DDE, s.By = n.ddeOf(c)
		c.line.mu.Lock()
		s.Name, s.Hz, s.Mode = c.line.name, c.line.hz, ftdx5000.Modes[c.line.mode]
		c.line.mu.Unlock()
		c.b.mu.Lock()
		for _, p := range c.b.programs {
			s.Programs = append(s.Programs, p.Name)
		}
		c.b.mu.Unlock()
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b nullState) int { return a.ID - b.ID })
	return out
}
