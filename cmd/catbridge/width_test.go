package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The receiver's own width comes first, then the one in the settings, then the usual one.
func TestWidth(t *testing.T) {
	r := start(t)
	c, d := r.join(t, r.b.serveRigctl, "jtdx.exe"), r.join(t, r.b.serveDXLab, "receiver.exe")
	told := func(want string) {
		t.Helper()
		if got := c.rig(t, "m", 2); got != "PKTUSB\n"+want+"\n" {
			t.Errorf("told %q, want %s", got, want)
		}
		if s := r.b.dumpState(); !strings.Contains(s, "\n0xc0c "+want+"\n0x192 2400\n") {
			t.Errorf("as it connects, not %s", want)
		}
	}
	told("2400")
	r.b.typeWidth(3000, false)
	told("3000")
	d.dx(t, "", "CmdSendTX", "<CmdTX:3>OFF")
	d.dx(t, dxMessage("CmdReceiverWidth", "<1:4>4000"), "CmdSendTX", "<CmdReceiverWidth:4>4000<CmdTX:3>OFF")
	told("4000")
	if hz, from := r.b.width("USB"); hz != 4000 || from != "receiver.exe" {
		t.Error(hz, from)
	}
	for mode, want := range map[string]int{"CW": 500, "AM": 9000, "FM": 16000} {
		if hz, from := r.b.width(mode); hz != want || from != "auto" {
			t.Error(mode, hz, from)
		}
	}
	for _, bad := range []string{"", "0", "99", "20001", "-4000", "4000.5", "wide"} {
		if _, err := r.b.tellWidth("receiver.exe", bad); err == nil {
			t.Errorf("took %q", bad)
		}
	}
	told("4000")
	r.b.typeWidth(3000, true)
	told("3000")
	r.b.typeWidth(3000, false)
	told("4000")
	r.b.mu.Lock()
	r.b.widths.at = time.Now().Add(-widthLasts)
	r.b.mu.Unlock()
	told("3000")
	r.b.typeWidth(0, false)
	told("2400")
}

func TestWidthIsKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.json")
	s, _ := loadSettings(file)
	l := &link{file: file, kept: s}
	l.keepWidth(4000, true)
	if s, err := loadSettings(file); err != nil || s.Filter != 4000 || !s.Own {
		t.Error(s, err)
	}
	l.keepWidth(50, false)
	if _, err := loadSettings(file); err == nil {
		t.Error("took 50 Hz")
	}
}
