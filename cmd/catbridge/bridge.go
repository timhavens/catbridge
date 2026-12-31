package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"catbridge/internal/ftdx5000"
)

const (
	answerWait = 700 * time.Millisecond // for one answer
	freshFor   = 150 * time.Millisecond // an answer that old does for another program's same question
	reopen     = 2 * time.Second
	trafficMax = 1000
)

var (
	errUnknown = errors.New("the radio doesn't know that")
	errSilent  = errors.New("the radio doesn't answer")
	errOther   = errors.New("this isn't an FTDX-5000")
	errLook    = errors.New("this program may look only")
)

// bridge holds the radio's one line, and is the only one that writes to it.
type bridge struct {
	open  func() (io.ReadWriteCloser, error)
	found func() // the radio answers, after it was opened; nil: nobody wants to know

	again chan bool // try the port again, after it stopped

	line  sync.Mutex // one question or setting at a time
	port  io.ReadWriteCloser
	rest  string // came after the last answer
	cache map[string]answer
	other bool // it is another port now

	mu       sync.Mutex
	drive    driver // nil: an FTDX-5000 on the line itself
	at       radioState
	widths   widths
	ways     ports     // where programs reach this one
	nulls    *nullCATs // nil: this is one itself, or none are given
	programs []*program
	lookOnly map[string]bool // by name, so it holds when the program connects again
	last     int
	traffic  []traffic // the programs'
	own      []traffic // the bridge's own questions
	quit     chan struct{}
	linger   time.Duration // (joinShort)
	once     sync.Once
}

// driver is a line that has another radio at its end, and gives it as an FTDX-5000.
type driver interface {
	Name() string
	Lacks() []string
	Check(c string) (asks bool, err error)
	Value(q string) float64 // the meter last read by q, better than the FTDX-5000's 0 to 255
}

func (b *bridge) driver() driver {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.drive
}

// check is whether c may be sent to the radio there is, and whether it asks.
func (b *bridge) check(c string) (asks bool, err error) {
	if d := b.driver(); d != nil {
		return d.Check(c)
	}
	return ftdx5000.Check(c)
}

// top is the highest frequency that is worth a try.
func (b *bridge) top() int {
	if b.driver() != nil {
		return highest
	}
	return 60_000_000
}

const highest = 10_500_000_000

type answer struct {
	a  string
	at time.Time
}

// radioState is what was last read.
type radioState struct {
	Name    string   `json:"name"`
	Lacks   []string `json:"lacks,omitempty"` // what this radio doesn't tell: tx, s, power, swr, alc
	OK      bool     `json:"ok"`
	Say     string   `json:"say,omitempty"` // why not
	Stopped bool     `json:"stopped"`       // it won't try by itself
	Hz      int      `json:"hz"`
	Mode    string   `json:"mode"`
	Width   int      `json:"width,omitempty"`      // Hz: what programs by Hamlib are told of the filter
	From    string   `json:"width_from,omitempty"` // (bridge.width)
	HzB     int      `json:"hz_b"`
	ModeB   string   `json:"mode_b"`
	Split   bool     `json:"split"`
	TX      bool     `json:"tx"`
	S       int      `json:"s"`  // 0 to 255, as the radio gives it, and so are the others
	DB      float64  `json:"db"` // over S9
	Power   int      `json:"power"`
	Watts   float64  `json:"watts"`
	SWR     int      `json:"swr"`
	Ratio   float64  `json:"ratio"`
	ALC     int      `json:"alc"`
	Antenna [2]int   `json:"antenna"`
	Rate    float64  `json:"rate"` // answers a second
}

type traffic struct {
	N       int    `json:"n"`
	At      string `json:"at"`
	Who     string `json:"who"`
	Out     string `json:"out"`
	In      string `json:"in,omitempty"`
	Refused bool   `json:"refused,omitempty"`
}

// program is one that is connected.
type program struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Since   string `json:"since"`
	Asked   int    `json:"asked"`
	Set     int    `json:"set"`
	Refused int    `json:"refused"`
	Last    string `json:"last"`
	Look    bool   `json:"look"`
	here    int    // its connections, and when the last one ended: joinShort's
	left    time.Time
	tell    func(string) // what changed, for one that asked to be told (AI1); nil: not. It never waits
}

func newBridge(open func() (io.ReadWriteCloser, error)) *bridge {
	return &bridge{open: open, cache: map[string]answer{}, lookOnly: map[string]bool{}, linger: dxlabLinger, quit: make(chan struct{}), again: make(chan bool, 1)}
}

func (b *bridge) close() {
	b.once.Do(func() { close(b.quit) })
	b.line.Lock()
	defer b.line.Unlock()
	if b.port != nil {
		b.port.Close()
		b.port = nil
	}
}

// send writes c and waits for the answer that begins with want. b.line is held.
func (b *bridge) send(c, want string) (string, error) {
	if b.port == nil {
		return "", errSilent
	}
	lost := func(err error) (string, error) {
		b.port.Close()
		b.port, b.rest = nil, ""
		return "", fmt.Errorf("the line to the radio broke: %w", err)
	}
	if _, err := b.port.Write([]byte(c)); err != nil {
		return lost(err)
	}
	unknown, buf := false, make([]byte, 256)
	for end := time.Now().Add(answerWait); ; {
		for {
			one, rest, ok := strings.Cut(b.rest, ";")
			if !ok {
				break
			}
			b.rest = rest
			if strings.HasPrefix(one, want) {
				if unknown {
					return "", errUnknown
				}
				return one, nil
			}
			if strings.HasSuffix(one, "?") {
				if unknown = true; want != "ID" || c == "ID;" {
					return "", errUnknown
				}
			}
		}
		if time.Now().After(end) {
			b.rest = ""
			return "", errSilent
		}
		n, err := b.port.Read(buf)
		if err != nil && !errors.Is(err, io.EOF) {
			return lost(err)
		}
		b.rest += string(buf[:n])
	}
}

// ask gives the answer to q without its semicolon, one no older than age if there is.
func (b *bridge) ask(q string, age time.Duration) (string, error) {
	asks, err := b.check(q)
	if err != nil {
		return "", err
	}
	if !asks {
		return "", fmt.Errorf("%s asks nothing", q)
	}
	b.line.Lock()
	defer b.line.Unlock()
	if a, ok := b.cache[q]; ok && time.Since(a.at) < age {
		return a.a, nil
	}
	a, err := b.send(q, strings.TrimSuffix(q, ";"))
	if err == nil {
		b.cache[q] = answer{a, time.Now()}
	}
	return a, err
}

// set changes something. The radio says nothing to that, so it is asked who it is right
// after: by then it has taken it, or said that it doesn't know it.
func (b *bridge) set(c string) error {
	asks, err := b.check(c)
	if err != nil {
		return err
	}
	if asks {
		return fmt.Errorf("%s sets nothing", c)
	}
	b.line.Lock()
	defer b.line.Unlock()
	clear(b.cache)
	_, err = b.send(c+"ID;", "ID")
	return err
}

// ---- The programs

func (b *bridge) join(name, kind string) *program {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.add(name, kind)
}

// add is join with b.mu held.
func (b *bridge) add(name, kind string) *program {
	b.last++
	p := &program{ID: b.last, Name: name, Kind: kind, Since: time.Now().Format("15:04:05"), Look: b.lookOnly[name]}
	b.programs = append(b.programs, p)
	return p
}

func (b *bridge) leave(p *program) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.programs = slices.DeleteFunc(b.programs, func(o *program) bool { return o == p })
}

// look lets the programs of that name only look, or change things again. It gives all that may only look.
func (b *bridge) look(name string, only bool) (all []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lookOnly[name] = only
	for _, p := range b.programs {
		if p.Name == name {
			p.Look = only
		}
	}
	for n, on := range b.lookOnly {
		if on {
			all = append(all, n)
		}
	}
	slices.Sort(all)
	return all
}

func (b *bridge) note(p *program, out, in string, set, refused bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.last++
	t := traffic{N: b.last, At: time.Now().Format("15:04:05.000"), Who: "CAT Bridge", Out: out, In: in, Refused: refused}
	if p == nil {
		b.own = append(b.own, t)
		b.own = b.own[max(0, len(b.own)-trafficMax):]
		return
	}
	switch t.Who, p.Last = p.Name, out; {
	case refused:
		p.Refused++
	case set:
		p.Set++
	default:
		p.Asked++
	}
	b.traffic = append(b.traffic, t)
	b.traffic = b.traffic[max(0, len(b.traffic)-trafficMax):]
}

// change is set for a program, which may be one that only looks.
func (b *bridge) change(p *program, c string) error {
	b.mu.Lock()
	look := p.Look
	b.mu.Unlock()
	if look {
		return errLook
	}
	err := b.set(c)
	if err == nil {
		b.read("IF;", 0) // so that the window and the other programs have it at once
	}
	return err
}

// ---- Reading the radio

// read takes one answer into the state.
func (b *bridge) read(q string, age time.Duration) (string, error) {
	a, err := b.ask(q, age)
	if err != nil {
		return a, err
	}
	b.mu.Lock()
	was, d := b.at, b.drive
	s := &b.at
	num := func(skip int, to *int) {
		if n, e := ftdx5000.Number(a, skip); e == nil {
			*to = n
		} else {
			err = e
		}
	}
	switch q {
	case "IF;", "OI;":
		if len(a) < 26 { // longer from 100 MHz up
			err = fmt.Errorf("the radio gave %q", a)
			break
		}
		mode := ftdx5000.Modes[a[len(a)-6]]
		hz, e := strconv.Atoi(a[5 : len(a)-13])
		if e != nil {
			err = fmt.Errorf("the radio gave %q", a)
			break
		}
		if q == "IF;" {
			s.Hz, s.Mode = hz, mode
		} else {
			s.HzB, s.ModeB = hz, mode
		}
	case "TX;":
		if s.TX = a != "TX0"; !s.TX {
			s.Power, s.Watts, s.SWR, s.Ratio, s.ALC = 0, 0, 0, 0, 0
		}
	case "FT;":
		s.Split = a != "FT0"
	case "SM0;":
		num(3, &s.S)
		if s.DB = ftdx5000.OverS9(s.S); d != nil {
			s.DB = d.Value(q)
		}
	case "RM5;":
		num(3, &s.Power)
		if s.Watts = ftdx5000.Watts(s.Power); d != nil {
			s.Watts = d.Value(q)
		}
	case "RM6;":
		num(3, &s.SWR)
		s.Ratio = 0 // the radio has no reading: at 28 W it gave 0 with 1.22 on a wattmeter
		switch {
		case d != nil && d.Value(q) >= 1:
			s.Ratio = d.Value(q)
		case d == nil && s.SWR > 0:
			s.Ratio = ftdx5000.SWR(s.SWR)
		}
	case "RM4;":
		num(3, &s.ALC)
	case "AN0;", "AN1;":
		if len(a) >= 4 {
			s.Antenna[a[2]-'0'] = int(a[3] - '0')
		}
	}
	defer b.mu.Unlock()
	news := ""
	if s.Hz != was.Hz {
		news += fmt.Sprintf("FA%08d;", s.Hz)
	}
	if code := ftdx5000.ModeCode(s.Mode); s.Mode != was.Mode && code != 0 {
		news += fmt.Sprintf("MD0%c;", code)
	}
	if s.HzB != was.HzB {
		news += fmt.Sprintf("FB%08d;", s.HzB)
	}
	for _, p := range b.programs {
		if p.tell != nil && news != "" {
			p.tell(news)
		}
	}
	return a, err
}

func (b *bridge) state() radioState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.at
}

func (b *bridge) stop(on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.at.Stopped = on
}

func (b *bridge) say(ok bool, why string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.at.OK, b.at.Say = ok, why
}

// reopen closes the port, and has change say which it is from now on.
func (b *bridge) reopen(change func()) {
	b.line.Lock()
	defer b.line.Unlock()
	if b.port != nil {
		b.port.Close()
		b.port = nil
	}
	change()
	b.other = true
	b.mu.Lock()
	b.at = radioState{} // nothing of the last radio's is this one's
	b.mu.Unlock()
	select {
	case b.again <- true:
	default:
	}
}

// connect opens the line and makes sure of what is at its other end before anything
// else is sent there: on another make of radio TX; transmits.
func (b *bridge) connect() error {
	b.line.Lock()
	defer b.line.Unlock()
	if b.port != nil {
		return nil
	}
	port, err := b.open()
	if err != nil {
		return err
	}
	b.port, b.rest = port, ""
	clear(b.cache)
	d, _ := port.(driver)
	b.mu.Lock()
	if b.drive, b.at.Name, b.at.Lacks = d, "Yaesu FTDX-5000", nil; d != nil {
		b.at.Name, b.at.Lacks = d.Name(), d.Lacks()
	}
	b.mu.Unlock()
	id, err := b.send("ID;", "ID")
	if err == nil && id != "ID"+ftdx5000.ID {
		err = fmt.Errorf("%w: it says %q", errOther, id)
	}
	if err != nil && b.port != nil {
		b.port.Close()
		b.port = nil
	}
	return err
}

// run reads the radio over and over, one question at a time, so that a program's never
// waits for more than one.
func (b *bridge) run() {
	slow, meters := []string{"OI;", "FT;", "AN0;", "AN1;"}, []string{"RM5;", "RM6;", "RM4;"}
	silent, n, since, answers := 0, 0, time.Now(), 0
	found := false // it was the right radio before
	for i := 0; ; i++ {
		select {
		case <-b.quit:
			return
		default:
		}
		b.line.Lock()
		there := b.port != nil
		if b.other { // nothing is known of what is on it, whatever was on the last
			b.other, found = false, false
			select { // this is the time that it asks for
			case <-b.again:
			default:
			}
		}
		b.line.Unlock()
		if !there {
			if err := b.connect(); err != nil {
				// What isn't known to be the radio is asked once and then left alone, as it can be
				// anything. The radio itself is waited for, as when it is switched off.
				wait := time.After(reopen)
				if !found || errors.Is(err, errOther) {
					found, wait = false, nil
				}
				b.say(false, err.Error())
				b.stop(wait == nil)
				select {
				case <-b.quit:
					return
				case <-b.again:
				case <-wait:
				}
				b.stop(false)
				continue
			}
			silent, found = 0, true
			if b.found != nil {
				b.found()
			}
		}
		qs := []string{"IF;", "TX;"}
		if b.state().TX {
			qs = append(qs, meters...)
		} else {
			qs = append(qs, "SM0;", slow[n%len(slow)])
			n++
		}
		for _, q := range qs {
			a, err := b.read(q, 0)
			if err != nil {
				a = err.Error()
			}
			b.note(nil, q, a, false, false)
			switch {
			case err == nil:
				silent, answers = 0, answers+1
				b.say(true, "")
			case errors.Is(err, errUnknown): // it answers
			default:
				if silent++; silent >= 3 {
					b.say(false, err.Error())
					b.line.Lock()
					if b.port != nil { // open it afresh, and make sure again of what is there
						b.port.Close()
						b.port = nil
					}
					b.line.Unlock()
				}
			}
			if silent >= 3 {
				break
			}
			time.Sleep(5 * time.Millisecond) // a program's turn
		}
		if took := time.Since(since); took > 2*time.Second {
			b.mu.Lock()
			b.at.Rate = float64(answers) / took.Seconds()
			b.mu.Unlock()
			since, answers = time.Now(), 0
		}
		select {
		case <-b.quit:
			return
		case <-time.After(60 * time.Millisecond):
		}
	}
}
