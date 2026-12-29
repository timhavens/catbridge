package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The width of the receive filter, as programs by Hamlib are told of it. JTDX can keep its
// decoding to it: with 2400 Hz it decoded next to nothing above that, where the receiver it
// was fed from had signals (2026-12-29).
//
// It comes from the receiver whose sound those programs get, if that tells: DeepDX does, by
// CmdReceiverWidth, which Commander itself doesn't have, and the settings can switch that
// off. Else it is what was typed in the
// settings, and else the usual one for the mode. The radio's own isn't read: an FTDX-5000
// gives a number (SH) that means another width in each mode.

const (
	widthLeast, widthMost = 100, 20000
	widthLasts            = 15 * time.Second // a receiver that is gone, or feeds nobody any more, says so by silence
)

// usualWidth is that of a mode, and whether it is a sideband: only there another one counts.
func usualWidth(mode string) (hz int, sideband bool) {
	switch mode {
	case "CW", "CWR", "RTTY", "RTTYR":
		return 500, false
	case "AM":
		return 9000, false
	case "FM", "PKTFM", "FMN":
		return 16000, false
	}
	return 2400, true
}

// widths is guarded by the bridge's mu.
type widths struct {
	typed int  // in the settings; 0: none
	own   bool // what a receiver tells isn't used
	told  int
	who   string // told it
	at    time.Time
}

func checkWidth(hz int) error {
	if hz != 0 && (hz < widthLeast || hz > widthMost) {
		return fmt.Errorf("%d: want a filter from %d to %d Hz, or nothing for automatic", hz, widthLeast, widthMost)
	}
	return nil
}

// width is what programs are told in that mode, and where it is from: "auto", "typed", or
// the program that told it.
func (b *bridge) width(mode string) (hz int, from string) {
	hz, sideband := usualWidth(mode)
	b.mu.Lock()
	defer b.mu.Unlock()
	switch w := b.widths; {
	case !sideband:
	case w.told != 0 && !w.own && time.Since(w.at) < widthLasts:
		return w.told, w.who
	case w.typed != 0:
		return w.typed, "typed"
	}
	return hz, "auto"
}

func (b *bridge) typeWidth(hz int, own bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.widths.typed, b.widths.own = hz, own
}

func (b *bridge) tellWidth(who, text string) (int, error) {
	hz, err := strconv.Atoi(strings.TrimSpace(text))
	if err == nil {
		err = checkWidth(hz)
	}
	if err != nil || hz == 0 {
		return 0, errors.Join(errMessage, err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.widths.told, b.widths.who, b.widths.at = hz, who, time.Now()
	return hz, nil
}
