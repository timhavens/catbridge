package serial

import (
	"testing"
	"unsafe"
)

// The lines for PTT stay off. No port is opened here.
func TestLinesOff(t *testing.T) {
	const dtr, rts = 3 << 4, 3 << 12
	if dcbFlags(false)&(dtr|rts) != 0 || dcbFlags(true)&dtr != 0 || unsafe.Sizeof(dcb{}) != 28 {
		t.Error("RTS or DTR is on, or Windows' settings have another size")
	}
}

func TestCheck(t *testing.T) {
	for _, n := range []string{"", "COM", "COM0", "com99", "COM99 ", `COM99\..\x`, "LPT1", "COM1000"} {
		if Check(n, 9600) == nil {
			t.Errorf("%q", n)
		}
	}
	if Check("COM99", 9600) != nil || Check("COM99", 9601) == nil {
		t.Error("COM99")
	}
}
