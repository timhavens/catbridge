package main

import (
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"

	"catbridge/internal/ftdx5000"
)

// Ham Radio Deluxe's DDE link, for HDSDR with a receiver's I/Q (2026-12-31). HDSDR has no way
// in over the network, but it takes its frequency from Ham Radio Deluxe, and tells it where it
// was tuned. The names and commands were looked up in HDSDR 2.81a's program file.
//
// The frequency is that of a null CAT whose receiver allows it, with <dde:1>1: the middle of the
// I/Q that the program there gets, HDSDR's LO. The name has room for one, so it is the one
// with the lowest number, and that one for as long as it is there. The window can switch it off.

const (
	hrdName  = "HRD_RADIO_000"
	hrdTopic = "HRD_CAT"
	hrdKind  = "Ham Radio Deluxe, DDE"
)

// hrdItems gives all that HDSDR asks. The mode stays empty: with I/Q it is HDSDR's own to choose.
func hrdItems(s radioState) map[string]string {
	tx := "Off"
	if s.TX {
		tx = "On"
	}
	return map[string]string{"hrd_hertz": strconv.Itoa(s.Hz), "hrd_mode": "", "hrd_tx": tx}
}

// hrdDo carries out a command: a frequency, and nothing else.
func (b *bridge) hrdDo(p *program, text string) {
	text = strings.TrimSpace(strings.TrimRight(text, "\x00"))
	name, arg, _ := strings.Cut(text, " ")
	set, refused, say := false, false, ""
	switch strings.ToLower(name) {
	case "freq":
		hz, err := strconv.Atoi(strings.TrimSpace(arg))
		if set = true; err == nil && hz > 0 {
			refused, err = b.setHz(p, hz)
		} else {
			refused, err = true, errMessage
		}
		if err != nil {
			say = err.Error()
		}
	case "mode":
		say = "the receiver keeps its mode"
	default: // "butn tx=on" among them
		refused, say = true, ftdx5000.ErrRefused.Error()
	}
	b.note(p, text, say, set, refused)
}

// forDDE is the null CAT that HDSDR has, nil: none.
func (n *nullCATs) forDDE() *bridge {
	n.mu.Lock()
	defer n.mu.Unlock()
	last := n.dded
	if n.dded = nil; n.noDDE {
		return nil
	}
	var first *nullCAT
	for _, c := range n.all {
		if !c.dde || !c.line.fresh() {
			continue
		}
		if c.b == last {
			n.dded = last
			return last
		}
		if first == nil || c.id < first.id {
			first = c
		}
	}
	if first == nil {
		return nil
	}
	n.dded = first.b
	return first.b
}

func (n *nullCATs) useDDE(on bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.noDDE = !on
}

func (n *nullCATs) usesDDE() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.noDDE
}

// ddeOf is off, on, or taken by another one, and the programs that use it. n.mu is held.
func (n *nullCATs) ddeOf(c *nullCAT) (how string, by []string) {
	switch {
	case !c.dde || n.noDDE || runtime.GOOS != "windows":
		return "off", nil
	case n.dded != nil && n.dded != c.b:
		return "taken", nil
	}
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	for _, p := range c.b.programs {
		if p.Kind == hrdKind && p.here > 0 {
			by = append(by, p.Name)
		}
	}
	return "on", by
}

// hrdLink is that link, under a name.
func (n *nullCATs) hrdLink(service string) *dde {
	return &dde{service: service, topics: []string{hrdTopic}, kind: hrdKind, again: "hrd_hertz",
		now: func() (*bridge, map[string]string) {
			b := n.forDDE()
			if b == nil {
				return nil, nil
			}
			s := b.state()
			if !s.OK || s.Hz <= 0 {
				return nil, nil
			}
			return b, hrdItems(s)
		},
		does: (*bridge).hrdDo}
}

// own is Commander's, for the transceiver.
func (d *dde) own() {
	b := d.b
	d.kind, d.does = "Commander, DDE", (*bridge).ddeDo
	d.now = func() (*bridge, map[string]string) {
		if s := b.state(); s.OK && s.Hz > 0 {
			return b, ddeItems(s)
		}
		return nil, nil
	}
}

// ddeAsked counts what a program asked for, so that it isn't told of a frequency on the way to
// its last one. It has that anew when all is done: it may be where it was, on a locked receiver.
type ddeAsked struct{ asked, done, freq atomic.Int64 }
