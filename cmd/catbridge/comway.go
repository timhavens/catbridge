package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"catbridge/internal/serial"
)

// A COM port as a way in (2026-12-31), for programs that know nothing else. It takes virtual COM
// port software, which joins two ports: the program has one, and CAT Bridge the other. The
// program finds a Yaesu FTDX-5000 there, whatever the radio is, or a receiver (nullcat.go).
//
// Only a port that was named in the window is opened, never the radio's own, with RTS and DTR
// off. Nothing is sent there but answers, so that a wrong one hears nothing.

const (
	comMost  = 8
	comAgain = 5 * time.Second
	comBaud  = 38400
)

type comSet struct {
	Port string `json:"port"`
	Baud int    `json:"baud"`
	Null int    `json:"null"` // whose CAT is there, 0: the transceiver's
}

type comWay struct {
	comSet
	say  string
	quit chan struct{}
	over chan struct{}
}

type comWays struct {
	own   *bridge
	n     *nullCATs
	open  func(port string, baud int) (io.ReadWriteCloser, error)
	taken func() string // the radio's own port
	keep  func([]comSet) error
	again time.Duration

	mu  sync.Mutex
	all []*comWay
}

func newComWays(own *bridge, n *nullCATs) *comWays {
	return &comWays{own: own, n: n, again: comAgain, taken: func() string { return "" }, keep: func([]comSet) error { return nil },
		open: func(port string, baud int) (io.ReadWriteCloser, error) {
			p, err := serial.Open(port, baud, false)
			if err != nil {
				return nil, err // not p, which would be there though it is nil
			}
			return p, nil
		}}
}

func (w *comWays) check(s comSet) error {
	if err := serial.Check(s.Port, s.Baud); err != nil {
		return err
	}
	if s.Null < 0 || s.Null > nullMost {
		return errors.New("there is no such receiver")
	}
	if strings.EqualFold(w.taken(), s.Port) {
		return fmt.Errorf("%s is the radio's own port", s.Port)
	}
	return nil
}

func (w *comWays) add(s comSet) error {
	if err := w.check(s); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if slices.ContainsFunc(w.all, func(c *comWay) bool { return c.Port == s.Port }) {
		return fmt.Errorf("%s is there already", s.Port)
	}
	if len(w.all) >= comMost {
		return fmt.Errorf("there are %d already", comMost)
	}
	if err := w.keep(append(w.sets(), s)); err != nil {
		return err
	}
	w.begin(s)
	return nil
}

// begin is with w.mu held.
func (w *comWays) begin(s comSet) {
	c := &comWay{comSet: s, quit: make(chan struct{}), over: make(chan struct{})}
	w.all = append(w.all, c)
	go w.run(c)
}

func (w *comWays) sets() (out []comSet) {
	for _, c := range w.all {
		out = append(out, c.comSet)
	}
	return out
}

func (w *comWays) drop(port string) error {
	w.mu.Lock()
	i := slices.IndexFunc(w.all, func(c *comWay) bool { return c.Port == port })
	if i < 0 {
		w.mu.Unlock()
		return errors.New("that port isn't there")
	}
	c := w.all[i]
	w.all = slices.Delete(w.all, i, i+1)
	err := w.keep(w.sets())
	w.mu.Unlock()
	close(c.quit)
	<-c.over
	return err
}

func (w *comWays) close() {
	w.mu.Lock()
	all := w.all
	w.all = nil
	w.mu.Unlock()
	for _, c := range all {
		close(c.quit)
	}
	for _, c := range all {
		<-c.over
	}
}

// bridge is the one that a program there has now, nil: none.
func (w *comWays) bridge(null int) *bridge {
	if null == 0 {
		return w.own
	}
	w.n.mu.Lock()
	defer w.n.mu.Unlock()
	if c := w.n.all[null]; c != nil && len(c.in) > 0 {
		return c.b
	}
	return nil
}

func (w *comWays) run(c *comWay) {
	defer close(c.over)
	say := func(text string) { w.mu.Lock(); c.say = text; w.mu.Unlock() }
	for wait := time.Duration(0); ; wait = w.again {
		select {
		case <-c.quit:
			return
		case <-time.After(wait):
		}
		b := w.bridge(c.Null)
		if b == nil {
			say("waiting for that receiver")
			continue
		}
		if err := w.check(c.comSet); err != nil { // the radio may have been put on it since
			say(err.Error())
			continue
		}
		p, err := w.open(c.Port, c.Baud)
		if err != nil {
			say(err.Error())
			continue
		}
		say("")
		b.serveCAT(&comLine{p: p, gone: func() bool {
			select {
			case <-c.quit:
				return true
			default:
				return w.bridge(c.Null) != b
			}
		}}, "A program on "+c.Port)
		p.Close()
		say("it was lost")
	}
}

// comLine is a port on which nothing may come for a long time.
type comLine struct {
	p    io.ReadWriteCloser
	gone func() bool
}

func (l *comLine) Read(b []byte) (int, error) {
	for !l.gone() {
		n, err := l.p.Read(b) // it ends after 50 ms with nothing
		if n > 0 {
			return n, nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if err != nil {
			time.Sleep(time.Millisecond) // one that ends at once has no hold of the processor
		}
	}
	return 0, io.ErrClosedPipe
}

func (l *comLine) Write(b []byte) (int, error) { return l.p.Write(b) }

type comState struct {
	comSet
	Say string `json:"say,omitempty"`
}

func (w *comWays) state() []comState {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []comState{}
	for _, c := range w.all {
		out = append(out, comState{c.comSet, c.say})
	}
	return out
}
