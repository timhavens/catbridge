// Package ftdx5000 is the CAT language of a Yaesu FTDX-5000: what may be sent to it,
// how its answers read, and a simulated one to try programs on.
//
// Nothing that makes it transmit may be sent. What may is a closed list (Check), so a
// command nobody thought of is refused too.
package ftdx5000

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ID is what it answers to ID;.
const ID = "0362"

// kind is what may be done with a command.
type kind struct {
	ask []string // the questions, without the semicolon
	set int      // how many characters a setting has after the two letters; 0: none may be sent
}

// commands are from Yaesu's CAT manual and from what Hamlib sends. Left out because they
// key the transmitter, or can: TX with anything after it, MX (MOX), AC with anything after it (it tunes), KY, KM and
// LM (the keyers), PB (plays a voice memory), VX, VD, VG and BI (VOX and break-in), EX (the
// menus: what keys the radio is one), CS (CW spot) and MC, MR, MW and QR (memories).
var commands = map[string]kind{
	"ID": {ask: []string{"ID"}},
	"IF": {ask: []string{"IF"}},
	"PS": {ask: []string{"PS"}}, // only asked: PS0 switches it off
	"KS": {ask: []string{"KS"}},
	"AC": {ask: []string{"AC"}}, // only asked: AC002 starts the tuner, which transmits
	"MS": {ask: []string{"MS"}, set: 1},
	"OI": {ask: []string{"OI"}},
	"TX": {ask: []string{"TX"}}, // whether it transmits. On other makes this transmits, so Check has to know the radio
	"FA": {ask: []string{"FA"}, set: 8},
	"FB": {ask: []string{"FB"}, set: 8},
	"MD": {ask: []string{"MD0", "MD1"}, set: 2},
	"VS": {ask: []string{"VS"}, set: 1},
	"FT": {ask: []string{"FT"}, set: 1},
	"FR": {ask: []string{"FR"}, set: 1},
	"AN": {ask: []string{"AN0", "AN1"}, set: 2},
	"SM": {ask: []string{"SM0", "SM1"}},
	"RM": {ask: []string{"RM1", "RM2", "RM3", "RM4", "RM5", "RM6", "RM7", "RM8"}},
	"RT": {ask: []string{"RT"}, set: 1},
	"XT": {ask: []string{"XT"}, set: 1},
	"RC": {set: -1}, // clarifier to zero: nothing after it
	"RU": {set: 4},
	"RD": {set: 4},
	"SH": {ask: []string{"SH0", "SH1"}, set: 3},
	"NA": {ask: []string{"NA0", "NA1"}, set: 2},
	"PA": {ask: []string{"PA0", "PA1"}, set: 2},
	"RA": {ask: []string{"RA0", "RA1"}, set: 3},
	"LK": {ask: []string{"LK"}, set: 1},
	"PC": {ask: []string{"PC"}, set: 3},
	"AG": {ask: []string{"AG0", "AG1"}, set: 4},
	"RG": {ask: []string{"RG0", "RG1"}, set: 4},
}

// ErrRefused is for what may not be sent.
var ErrRefused = errors.New("not on the list of what may be sent")

// Check reports whether c, such as "FA;" or "FA50313000;", may be sent, and whether it
// asks: then an answer comes, which begins with c without its semicolon.
func Check(c string) (asks bool, err error) {
	s, ok := strings.CutSuffix(c, ";")
	if !ok || len(s) < 2 || strings.Contains(s, ";") {
		return false, fmt.Errorf("%q isn't a command", c)
	}
	k, ok := commands[s[:2]]
	if !ok {
		return false, fmt.Errorf("%s: %w", s, ErrRefused)
	}
	for _, q := range k.ask {
		if s == q {
			return true, nil
		}
	}
	rest := s[2:]
	if k.set < 0 && rest == "" || k.set > 0 && len(rest) == k.set && plain(rest) {
		return false, nil
	}
	return false, fmt.Errorf("%s: %w", s, ErrRefused)
}

// plain is digits, and the letters that modes have.
func plain(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// Modes, as the radio codes them, by the names Hamlib has.
var Modes = map[byte]string{'1': "LSB", '2': "USB", '3': "CW", '4': "FM", '5': "AM", '6': "RTTY", '7': "CWR", '8': "PKTLSB", '9': "RTTYR", 'A': "PKTFM", 'B': "FMN", 'C': "PKTUSB"}

// ModeCode is the other way about, 0 with none.
func ModeCode(name string) byte {
	for c, n := range Modes {
		if n == name {
			return c
		}
	}
	return 0
}

// Number is an answer's number, after its first skip characters.
func Number(a string, skip int) (int, error) {
	if len(a) <= skip {
		return 0, fmt.Errorf("the radio gave %q", a)
	}
	n, err := strconv.Atoi(a[skip:])
	if err != nil || n < 0 {
		return 0, fmt.Errorf("the radio gave %q", a)
	}
	return n, nil
}
