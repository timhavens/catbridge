package ftdx5000

import (
	"errors"
	"strings"
	"testing"
)

// What makes the radio transmit, or can, is refused, and so is all that isn't known.
func TestNothingThatKeys(t *testing.T) {
	for _, c := range []string{"TX1;", "TX2;", "TX0;", "MX1;", "MX;", "MX0;", "AC002;", "AC001;", "KY1;", "KY;", "KM1CQ;", "PB01;", "LM01;", "VX1;", "VX;", "BI1;", "VD0100;", "VG100;",
		"EX0341;", "EX;", "CS1;", "PS0;", "PS1;", "ZZ;", "KR1;", "ED01;", "tx1;"} {
		if asks, err := Check(c); asks || !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v %v", c, asks, err)
		}
	}
	// Nor in the clothes of another.
	for _, c := range []string{"", ";", "FA", "F;", "FA;TX1;", "FA5031300;", "FA503130000;", "FATX100000;", "FA-0313000;", "MD0G;", "MD0C\n;", "RC1;", "RM9;", "RM5;;", "FT;TX1;"} {
		if asks, err := Check(c); err == nil {
			t.Errorf("%q may be sent (asks: %v)", c, asks)
		}
	}
	for c := range commands {
		for _, no := range []string{"MX", "KY", "KM", "LM", "PB", "VX", "VD", "VG", "BI", "EX", "CS"} {
			if c == no {
				t.Errorf("%s is on the list", c)
			}
		}
	}
	for _, only := range []string{"TX", "AC", "PS"} {
		if commands[only].set != 0 {
			t.Errorf("%s can be set", only)
		}
	}
}

func TestMayBeSent(t *testing.T) {
	for c, asks := range map[string]bool{"FA;": true, "TX;": true, "AC;": true, "RM5;": true, "MD0;": true, "FA50313000;": false, "MD0C;": false, "FT3;": false, "RC;": false} {
		if got, err := Check(c); err != nil || got != asks {
			t.Errorf("%s: %v %v", c, got, err)
		}
	}
}

func TestScales(t *testing.T) {
	if a := OverS9(0); a != -54 {
		t.Error(a)
	}
	if a := OverS9(128); a < -1 || a > 2 {
		t.Errorf("half way is about S9, not %v", a)
	}
	for v := 1; v <= 255; v++ {
		if OverS9(v) <= OverS9(v-1) || SWR(v) < SWR(v-1) || Watts(v) < Watts(v-1) {
			t.Errorf("a scale goes down at %d", v)
		}
	}
	if Watts(999) != 250 || SWR(-5) != 1 {
		t.Error("beyond the ends")
	}
}

func TestSim(t *testing.T) {
	s := NewSim(0)
	s.Write([]byte("FA50314000;MD02;FT3;I"))
	s.Write([]byte("F;FT;NO;TX;"))
	buf := make([]byte, 200)
	n, _ := s.Read(buf)
	if got := string(buf[:n]); got != "IF00150314000+000000200000;FT1;?;TX0;" {
		t.Error(got)
	}
	s.Write([]byte("TX1;"))
	if k := s.Keyed(); strings.Join(k, "") != "TX1" {
		t.Error(k)
	}
}
