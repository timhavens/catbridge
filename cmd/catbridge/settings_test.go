package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"catbridge/internal/ftdx5000"
)

// port is a name as this system has them. None of them is opened.
func port(n int) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprint("COM", n)
	}
	return fmt.Sprint("/dev/no-such-port", n)
}

// No port is opened until one is named, each is tried once, and only the one with the radio is kept.
func TestPort(t *testing.T) {
	file := filepath.Join(t.TempDir(), "catbridge.json")
	sim := ftdx5000.NewSim(0)
	var mu sync.Mutex
	opened := map[string]int{}
	times := func(name string) int { mu.Lock(); defer mu.Unlock(); return opened[name] }
	l := &link{file: file, kept: settings{Radio: ownRadio, Ports: usual}, radio: ownRadio, line: func(_, name string, baud int) (io.ReadWriteCloser, error) {
		mu.Lock()
		defer mu.Unlock()
		opened[name]++
		switch name {
		case port(97):
			return sim.Open()
		case port(98):
			return nil, errors.New("another program has " + port(98))
		}
		return &odd{says: "ID0310;", on: func(f func(*int, *int, *string)) { var a, b int; var s string; f(&a, &b, &s) }}, nil
	}}
	b := newBridge(l.open)
	l.b, b.found = b, l.found
	go b.run()
	t.Cleanup(b.close)
	until(t, "waiting for a port", func() bool { return b.state().Stopped })
	if l.use("other", port(97), 9600) == nil {
		t.Error("took a radio that it doesn't know")
	}
	if err := l.use("ftdx5000", port(97)+";", 9600); err == nil {
		t.Error("took a wrong name")
	}
	time.Sleep(50 * time.Millisecond)
	if len(opened) > 0 {
		t.Error("opened", opened)
	}
	good := false // it was on the radio
	try := func(name, says string) {
		t.Helper()
		if err := l.use("ftdx5000", name, 9600); err != nil {
			t.Fatal(err)
		}
		until(t, says, func() bool { s := b.state(); return s.Stopped && strings.Contains(s.Say, says) })
		time.Sleep(100 * time.Millisecond)
		if n := times(name); n != 1 {
			t.Errorf("%s was opened %d times", name, n)
		}
		if _, err := os.Stat(file); err == nil && !good {
			t.Error("kept", name)
		}
	}
	try(port(98), "another program")
	try(port(99), "isn't an FTDX-5000")
	l.use("ftdx5000", port(97), 38400)
	until(t, "the radio", func() bool { return b.state().OK && b.state().Hz > 0 })
	good = true
	l.look([]string{"odd.exe"})
	check := func() {
		t.Helper()
		if s, err := loadSettings(file); err != nil || s.Port != port(97) || s.Baud != 38400 || len(s.Look) != 1 || s.Look[0] != "odd.exe" {
			t.Errorf("%+v, %v", s, err)
		}
	}
	check()
	// From the radio to a wrong one: that is tried once too, not waited for, and the good one stays kept.
	mu.Lock()
	clear(opened)
	mu.Unlock()
	try(port(98), "another program")
	time.Sleep(reopen + 200*time.Millisecond)
	if n := times(port(98)); n != 1 {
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
