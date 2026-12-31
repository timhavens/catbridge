package main

import (
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"catbridge/internal/ftdx5000"
)

// through is the way from a null CAT to a transceiver. What may be sent is that null CAT's
// closed list first, and then the transceiver's own.
type through interface {
	pass(c string) string // "" for one that sets something, and from one that is silent
	close()
}

// lead has c's programs reach the transceiver at way, "": none.
func (n *nullCATs) lead(c *nullCAT, way string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c.way == way {
		return nil
	}
	var t through
	switch host, port, err := net.SplitHostPort(way); {
	case way == "":
	case way == "own":
		if n.own == nil {
			return errors.New("there is no transceiver here")
		}
		t = &ownThrough{b: n.own, p: n.own.join(c.line.Name(), "DCX")}
	case err == nil && host == "127.0.0.1" && port != "":
		t = &otherThrough{addr: way}
	default:
		return errors.New("a transceiver is reached at own, or at 127.0.0.1 and a port")
	}
	c.way = way
	c.line.use(t)
	c.b.mu.Lock()
	c.b.at.Lacks = c.line.Lacks()
	c.b.mu.Unlock()
	return nil
}

// use has the line lead there from now on.
func (l *nullLine) use(t through) {
	l.mu.Lock()
	was := l.through
	l.through, l.meters = t, nil
	l.mu.Unlock()
	if was != nil {
		was.close()
	}
}

// read keeps a meter's reading. l.mu is held.
func (l *nullLine) read(c, a string) {
	v, err := ftdx5000.Number(strings.TrimSuffix(a, ";"), 3)
	if err != nil {
		return
	}
	if l.meters == nil {
		l.meters = map[string]float64{}
	}
	switch c {
	case "SM0":
		l.meters["SM0;"] = ftdx5000.OverS9(v)
	case "RM5":
		l.meters["RM5;"] = ftdx5000.Watts(v)
	case "RM6":
		l.meters["RM6;"] = 0
		if v > 0 {
			l.meters["RM6;"] = ftdx5000.SWR(v)
		}
	}
}

// ownThrough is to the transceiver of this CAT Bridge.
type ownThrough struct {
	b *bridge
	p *program
}

func (t *ownThrough) pass(c string) string {
	a, set, refused := t.b.pass(t.p, c)
	if set {
		t.b.note(t.p, c, a, set, refused)
	}
	return a
}
func (t *ownThrough) close() { t.b.leave(t.p) }

// otherThrough is to another CAT Bridge's, which speaks an FTDX-5000's language over TCP.
type otherThrough struct {
	addr string
	mu   sync.Mutex
	conn net.Conn
	gone bool
}

func (t *otherThrough) pass(c string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gone {
		return ""
	}
	if t.conn == nil {
		conn, err := net.DialTimeout("tcp4", t.addr, answerWait)
		if err != nil {
			return ""
		}
		t.conn = conn
	}
	drop := func() string {
		t.conn.Close()
		t.conn = nil
		return ""
	}
	want, asks := strings.TrimSuffix(c, ";"), true
	if _, err := ftdx5000.Check(c); err != nil {
		return "?;"
	}
	if asks, _ = ftdx5000.Check(c); !asks { // nothing comes back to that, so it is asked who it is
		c, want = c+"ID;", "ID"
	}
	t.conn.SetDeadline(time.Now().Add(2 * answerWait))
	if _, err := t.conn.Write([]byte(c)); err != nil {
		return drop()
	}
	in, buf := "", make([]byte, 256)
	for {
		n, err := t.conn.Read(buf)
		if err != nil {
			return drop() // what comes later is not for the next question
		}
		in += string(buf[:n])
		for {
			one, rest, ok := strings.Cut(in, ";")
			if !ok {
				break
			}
			switch in = rest; {
			case one == "?" && asks:
				return "?;"
			case strings.HasPrefix(one, want) && asks:
				return one + ";"
			case strings.HasPrefix(one, want):
				return ""
			}
		}
	}
}

func (t *otherThrough) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.gone = true
	if t.conn != nil {
		t.conn.Close()
		t.conn = nil
	}
}
