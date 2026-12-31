package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"catbridge/internal/serial"
)

// The FTDX-5000 has a driver of its own. All others are Hamlib's, as "hamlib:" and its number for them.
const (
	ownRadio = "ftdx5000"
	byHamlib = "hamlib:"
)

func knows(radio string) error {
	if n, err := strconv.Atoi(strings.TrimPrefix(radio, byHamlib)); radio == ownRadio || strings.HasPrefix(radio, byHamlib) && err == nil && n >= 1000 {
		return nil
	}
	return fmt.Errorf("%q isn't a radio that this version knows", radio)
}

// settings are kept beside the program. A port gets in only once the radio answered on it.
type settings struct {
	Radio  string   `json:"radio"`
	Port   string   `json:"port,omitempty"`
	Baud   int      `json:"baud,omitempty"`
	Look   []string `json:"look_only,omitempty"` // programs that may look only
	Ports  ports    `json:"ports"`
	Filter int      `json:"filter,omitempty"` // Hz: what programs are told of the receive filter; 0: automatic (width.go)
	Own    bool     `json:"ignore_sdr,omitempty"` // not what an SDR tells of it
	Hamlib string   `json:"hamlib,omitempty"` // where its rigctl is; "": it is looked for
	COM    []comSet `json:"com,omitempty"`          // COM ports for programs (comway.go)
	NoDDE  bool     `json:"no_hdsdr_dde,omitempty"` // HDSDR's link is off (hrd.go)
}

func settingsFile() string {
	exe, err := os.Executable()
	if err != nil {
		return "catbridge.json"
	}
	return filepath.Join(filepath.Dir(exe), "catbridge.json")
}

func loadSettings(file string) (settings, error) {
	s := settings{Radio: ownRadio, Ports: usual}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err == nil && s.Port != "" {
		err = serial.Check(s.Port, s.Baud)
	}
	if err == nil {
		err = errors.Join(knows(s.Radio), s.Ports.check(), checkWidth(s.Filter))
	}
	if err != nil { // as it can't be told what port was meant, none is opened
		return settings{}, fmt.Errorf("the settings in %s can't be used: %w", file, err)
	}
	return s, nil
}

// link is the radio's port, and what of it is kept.
type link struct {
	b    *bridge
	file string                                                         // "": nothing is kept
	line func(radio, port string, baud int) (io.ReadWriteCloser, error) // opens one

	mu    sync.Mutex
	kept  settings
	began ports // kept as it was at the start
	radio string
	port  string
	baud  int
	asked bool // it was named in the window, so it is kept once the radio answers on it
}

func (l *link) at() (radio, port string, baud int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.radio, l.port, l.baud
}

func (l *link) open() (io.ReadWriteCloser, error) {
	radio, port, baud := l.at()
	if port == "" {
		return nil, errors.New("no port is chosen yet")
	}
	return l.line(radio, port, baud)
}

// use goes over to a port that was named in the window.
func (l *link) use(radio, port string, baud int) error {
	if err := errors.Join(knows(radio), serial.Check(port, baud)); err != nil {
		return err
	}
	l.b.reopen(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.radio, l.port, l.baud, l.asked = radio, port, baud, true
	})
	return nil
}

// found is told that the radio answers.
func (l *link) found() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.asked {
		l.asked = false
		l.kept.Radio, l.kept.Port, l.kept.Baud = l.radio, l.port, l.baud
		l.save()
	}
}

func (l *link) look(names []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept.Look = names
	l.save()
}

func (l *link) ports() ports {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.kept.Ports
}

// keepPorts is for the next start.
func (l *link) keepPorts(p ports) error {
	if err := p.check(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept.Ports = p
	l.save()
	return nil
}

func (l *link) keepWidth(hz int, own bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept.Filter, l.kept.Own = hz, own
	l.save()
}

func (l *link) keepCOM(s []comSet) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept.COM = s
	l.save()
	return nil
}

func (l *link) keepDDE(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept.NoDDE = !on
	l.save()
}

// save is with l.mu held.
func (l *link) save() {
	if l.file == "" {
		return
	}
	b, err := json.MarshalIndent(l.kept, "", "  ")
	if err == nil {
		if err = os.WriteFile(l.file+".tmp", b, 0o644); err == nil {
			err = os.Rename(l.file+".tmp", l.file)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "The settings couldn't be kept:", err)
	}
}
