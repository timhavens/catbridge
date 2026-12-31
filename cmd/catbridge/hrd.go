package main

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"catbridge/internal/ftdx5000"
)

// Ham Radio Deluxe's DDE link, for HDSDR with a receiver's I/Q (2026-12-31). HDSDR has no way
// in over the network, but it takes its frequency from Ham Radio Deluxe, and tells it where it
// was tuned. The names and commands were looked up in HDSDR 2.81a's program file.
//
// The frequency is that of a null CAT whose receiver said, with <iq:1>1, that the program there
// gets I/Q: it is the middle of that, HDSDR's LO. The name has room for one, so it is the one
// with the lowest number, and that one for as long as it is there.

const (
	hrdName  = "HRD_RADIO_000"
	hrdTopic = "HRD_CAT"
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
			_, _, refused, err = b.dxlab(p, "CmdSetFreq", ddeField("xcvrfreq", fmt.Sprintf("%d.%03d", hz/1000, hz%1000)))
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

// forIQ is the null CAT that HDSDR has, nil: none.
func (n *nullCATs) forIQ(last *bridge) *bridge {
	n.mu.Lock()
	defer n.mu.Unlock()
	var first *nullCAT
	for _, c := range n.all {
		if !c.iq || !c.line.fresh() {
			continue
		}
		if c.b == last {
			return last
		}
		if first == nil || c.id < first.id {
			first = c
		}
	}
	if first == nil {
		return nil
	}
	return first.b
}

// hrdLink is that link, under a name.
func (n *nullCATs) hrdLink(service string) *dde {
	var last *bridge
	return &dde{service: service, topics: []string{hrdTopic}, kind: "Ham Radio Deluxe, DDE", again: "hrd_hertz",
		now: func() (*bridge, map[string]string) {
			b := n.forIQ(last)
			if b == nil {
				return nil, nil
			}
			last = b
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
