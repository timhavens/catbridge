package main

import (
	"bytes"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"catbridge/internal/ftdx5000"
)

// No port is opened until one is named, each is tried once, and only the one with the radio is kept.
func TestPort(t *testing.T) {
	file := filepath.Join(t.TempDir(), "catbridge.json")
	sim := ftdx5000.NewSim(0)
	var mu sync.Mutex
	opened := map[string]int{}
	times := func(port string) int { mu.Lock(); defer mu.Unlock(); return opened[port] }
	l := &link{file: file, kept: settings{Radio: ownRadio, Ports: usual}, radio: ownRadio, line: func(_, port string, baud int) (io.ReadWriteCloser, error) {
		mu.Lock()
		defer mu.Unlock()
		opened[port]++
		switch port {
		case "COM97":
			return sim.Open()
		case "COM98":
			return nil, errors.New("another program has COM98")
		}
		return &odd{says: "ID0310;", on: func(f func(*int, *int, *string)) { var a, b int; var s string; f(&a, &b, &s) }}, nil
	}}
	b := newBridge(l.open)
	l.b, b.found = b, l.found
	go b.run()
	t.Cleanup(b.close)
	until(t, "waiting for a port", func() bool { return b.state().Stopped })
	if l.use("other", "COM97", 9600) == nil {
		t.Error("took a radio that it doesn't know")
	}
	if err := l.use("ftdx5000", "COM97;", 9600); err == nil {
		t.Error("took a wrong name")
	}
	time.Sleep(50 * time.Millisecond)
	if len(opened) > 0 {
		t.Error("opened", opened)
	}
	good := false // it was on the radio
	try := func(port, says string) {
		t.Helper()
		if err := l.use("ftdx5000", port, 9600); err != nil {
			t.Fatal(err)
		}
		until(t, says, func() bool { s := b.state(); return s.Stopped && strings.Contains(s.Say, says) })
		time.Sleep(100 * time.Millisecond)
		if n := times(port); n != 1 {
			t.Errorf("%s was opened %d times", port, n)
		}
		if _, err := os.Stat(file); err == nil && !good {
			t.Error("kept", port)
		}
	}
	try("COM98", "another program")
	try("COM99", "isn't an FTDX-5000")
	l.use("ftdx5000", "COM97", 38400)
	until(t, "the radio", func() bool { return b.state().OK && b.state().Hz > 0 })
	good = true
	l.look([]string{"odd.exe"})
	check := func() {
		t.Helper()
		if s, err := loadSettings(file); err != nil || s.Port != "COM97" || s.Baud != 38400 || len(s.Look) != 1 || s.Look[0] != "odd.exe" {
			t.Errorf("%+v, %v", s, err)
		}
	}
	check()
	// From the radio to a wrong one: that is tried once too, not waited for, and the good one stays kept.
	mu.Lock()
	clear(opened)
	mu.Unlock()
	try("COM98", "another program")
	time.Sleep(reopen + 200*time.Millisecond)
	if n := times("COM98"); n != 1 {
		t.Errorf("opened %d times", n)
	}
	check()
}

// Only what was changed differs from the usual, and a wrong choice changes nothing.
func TestPorts(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.json")
	os.WriteFile(file, []byte(`{"ports":{"hamlib":4999,"yaesu":0}}`), 0o600)
	want := usual
	want.Hamlib, want.Yaesu = 4999, 0
	s, err := loadSettings(file)
	if err != nil || s.Ports != want {
		t.Fatalf("%+v, %v", s, err)
	}
	l := &link{file: file, kept: s}
	bad := want
	bad.Hamlib = want.Commander
	if l.keepPorts(bad) == nil {
		t.Error("took one port twice")
	}
	want.Page = 9000
	if err := l.keepPorts(want); err != nil {
		t.Error(err)
	}
	if s, err := loadSettings(file); err != nil || s.Ports != want {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.json")
	if s, err := loadSettings(file); err != nil || s.Port != "" {
		t.Error(s, err)
	}
	for _, bad := range []string{"{", `{"port":"COM99"}`, `{"port":"LPT1","baud":9600}`, `{"radio":"other"}`, `{"ports":{"page":0}}`, `{"ports":{"hamlib":8098}}`, `{"ports":{"yaesu":80}}`} {
		os.WriteFile(file, []byte(bad), 0o600)
		if s, err := loadSettings(file); err == nil || s.Port != "" {
			t.Error(bad, s, err)
		}
	}
}

func TestIcon(t *testing.T) {
	for _, n := range []int{16, 32, 256} {
		if m, err := png.Decode(bytes.NewReader(iconPNG(n, iconOn))); err != nil || m.Bounds().Dx() != n {
			t.Error(n, err)
		}
	}
}
