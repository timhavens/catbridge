package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"catbridge/internal/hamlib"
)

type fakeSource []hamlib.Reading

func (fakeSource) Name() string                 { return "Acme X-1" }
func (f fakeSource) Readings() []hamlib.Reading { return f }

func TestAnyRadio(t *testing.T) {
	var out bytes.Buffer
	f := fakeSource{{Name: "Frequency", Value: "14074000"}, {Name: "Mode", Value: "USB-D"}, {Name: "Split", Value: "0"}, {Name: "S", Value: "-13"}, {Name: "Power", Value: "42.25"}, {Name: "ALC", Err: errors.New("the radio doesn't know that")}}
	if err := probe(f, &out, 0, 0); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Acme X-1 answers.\n", "  14.074000 MHz  USB-D  Split no  S9-13 dB  42.2 W  ALC -\n", "Highest:  S9-13 dB  42.2 W\n", "SWR: Hamlib can't read it", "Transmits: Hamlib can't", "ALC: at least once, the radio doesn't know that.\n", "1 of 6 answers missed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
}

// With the Hamlib of this computer, if there is one, and its own simulated radio.
func TestDummy(t *testing.T) {
	all, exe, err := known("")
	if err != nil {
		t.Skip(err)
	}
	if got := hamlib.Choose(all, "ftdx5000"); len(got) != 1 || got[0] != own {
		t.Error("CAT Bridge's own radio:", got)
	}
	if got := hamlib.Choose(all, "ic7300"); len(got) != 1 || got[0].Name != "IC-7300" {
		t.Error(got)
	}
	l, err := hamlib.Open(hamlib.Options{Exe: exe, ID: hamlib.Dummy})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var out bytes.Buffer
	if err := probe(l, &out, 300*time.Millisecond, 100*time.Millisecond); err != nil || !strings.Contains(out.String(), " MHz  ") || !strings.Contains(out.String(), "0 of ") {
		t.Error(err, out.String())
	}
}
