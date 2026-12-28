package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// fakeRadio answers as the manual has it, a few bytes at a time.
type fakeRadio struct {
	out  []byte
	sent []string
	id   string
}

func (f *fakeRadio) Write(b []byte) (int, error) {
	q := string(b)
	f.sent = append(f.sent, q)
	a := map[string]string{"ID;": f.id, "AN0;": "AN030;", "AN1;": "AN121;", "IF;": "IF00150313000+000000C00000;", "RM1;": "RM1120;",
		"RM5;": "RM5200;", "RM6;": "RM6015;", "RM4;": "RM4090;", "RM3;": "RM3000;", "RM7;": "?;", "RM8;": "RM8180;"}[q]
	f.out = append(f.out, a...)
	return len(b), nil
}

func (f *fakeRadio) Read(b []byte) (int, error) {
	n := copy(b[:min(3, len(b))], f.out)
	f.out = f.out[n:]
	return n, nil
}

func TestProbe(t *testing.T) {
	f := &fakeRadio{id: "ID0362;"}
	var out bytes.Buffer
	if err := run5000(&radio{port: f, wait: 50 * time.Millisecond}, &out, 30*time.Millisecond, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"VFO A's antenna: ANT 3\n", "VFO B's antenna: ANT 2, and receives on RX ANT\n", "50.313000 MHz PKT-U  S 120  Power 200  SWR 15  ALC 90  Comp 0  Amps -  Volts 180\n", "Highest:  S 120  Power 200"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	// Another radio is asked nothing more, and a silent one gives an error.
	for _, id := range []string{"ID0310;", ""} {
		f = &fakeRadio{id: id}
		if err := run5000(&radio{port: f, wait: 20 * time.Millisecond}, &out, time.Second, time.Second); err == nil || len(f.sent) != 1 {
			t.Errorf("%q: %v, sent %v", id, err, f.sent)
		}
	}
}

// Nothing that sets anything or transmits can be sent.
func TestOnlyReads(t *testing.T) {
	reads := map[string]bool{"ID;": true, "FA;": true, "FB;": true, "IF;": true, "AN0;": true, "AN1;": true}
	for i := '1'; i <= '8'; i++ {
		reads["RM"+string(i)+";"] = true
	}
	for _, q := range questions {
		if !reads[q] {
			t.Errorf("%s isn't only a question", q)
		}
	}
	f := &fakeRadio{}
	for _, q := range []string{"TX1;", "TX;", "MX1;", "AN01;", "FA14074000;", "ID;TX1;"} {
		if _, err := (&radio{port: f}).ask(q); err == nil || len(f.sent) != 0 {
			t.Errorf("%s was sent", q)
		}
	}
}
