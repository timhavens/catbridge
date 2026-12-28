package hamlib

import (
	"errors"
	"strings"
)

// Reading is one thing that a radio was asked, in Hamlib's own words and measures.
type Reading struct {
	Name  string // Frequency, Mode, Split, Transmits, S, Power, SWR or ALC
	Value string
	Err   error
}

// Readings asks for all that CAT Bridge reads of this radio, once. What Hamlib doesn't have
// for it is left out. Nothing is set, and no radio has to switch its VFOs for it.
func (l *Line) Readings() (all []Reading) {
	for _, v := range []struct {
		name, q string
		can     bool
	}{
		{"Frequency", "f", true}, {"Mode", "m", true}, {"Split", "s", l.caps.can["get Split VFO"] == "Y"}, {"Transmits", "t", l.caps.can["get PTT"] == "Y"},
		{"S", "l STRENGTH", l.caps.levels["STRENGTH"]}, {"Power", "l RFPOWER_METER_WATTS", l.caps.levels["RFPOWER_METER_WATTS"]},
		{"SWR", "l SWR", l.caps.levels["SWR"]}, {"ALC", "l ALC", l.caps.levels["ALC"]},
	} {
		if !v.can {
			continue
		}
		r := Reading{Name: v.name}
		var a []string
		if a, r.Err = l.ask(v.q); r.Err == nil {
			r.Value = a[0]
		}
		all = append(all, r)
		if errors.Is(r.Err, errGone) {
			break
		}
	}
	return all
}

// Gone is whether an answer's error is that Hamlib itself has ended.
func Gone(err error) bool { return errors.Is(err, errGone) }

// Choose gives the radios that somebody can mean by a name such as "ic7300" or "Icom IC-7300":
// the one that is just so, or else all that have it in their name.
func Choose(all []Model, name string) (some []Model) {
	plain := func(s string) string {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(" -_/.", r) {
				return -1
			}
			return r
		}, strings.ToLower(s))
	}
	name = plain(name)
	if name == "" {
		return nil
	}
	for _, m := range all {
		if model := plain(m.Name); model == name || plain(m.Maker)+model == name {
			return []Model{m}
		}
	}
	for _, m := range all {
		if strings.Contains(plain(m.Maker+m.Name), name) {
			some = append(some, m)
		}
	}
	return some
}
