// Package hamlib has any radio that Hamlib knows answer as an FTDX-5000 does, so that the
// rest of the program needs one language only. It runs Hamlib's rigctl and talks to it over
// a pipe: no network port is opened that another program could transmit by.
//
// Nothing that makes a radio transmit is ever asked of Hamlib: requests is a closed list.
package hamlib

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Dummy is Hamlib's own simulated radio, which has no COM port.
const Dummy = 1

// Model is a radio that Hamlib knows.
type Model struct {
	ID     int    `json:"id"`
	Maker  string `json:"maker"`
	Name   string `json:"name"`
	Status string `json:"status"` // Hamlib's word for how far it is: Stable, Beta, Alpha or Untested
}

var ErrNone = errors.New("Hamlib isn't on this PC. Put it in a folder named hamlib beside CAT Bridge; WSJT-X and JTDX have it too")

// Find gives Hamlib's rigctl: beside this program, on the path, installed by itself, or
// else the newest that came with WSJT-X or JTDX.
func Find() (string, error) {
	var beside string
	if exe, err := os.Executable(); err == nil {
		beside = filepath.Dir(exe)
	}
	if f := newest(filepath.Join(beside, "hamlib", "rigctl.exe"), filepath.Join(beside, "hamlib", "bin", "rigctl.exe"), filepath.Join(beside, "hamlib", "*", "bin", "rigctl.exe")); f != "" {
		return f, nil
	}
	if f, err := exec.LookPath("rigctl"); err == nil {
		return f, nil
	}
	programs := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("SystemDrive") + `\`}
	for _, tail := range []string{`hamlib*\bin\rigctl.exe`, `WSJT*\bin\rigctl-*.exe`, `WSJT*\*\bin\rigctl-*.exe`, `JTDX*\bin\rigctl-*.exe`, `JTDX*\*\bin\rigctl-*.exe`} {
		var at []string
		for _, p := range programs {
			if len(p) > 1 {
				at = append(at, filepath.Join(p, tail))
			}
		}
		if f := newest(at...); f != "" {
			return f, nil
		}
	}
	return "", ErrNone
}

func newest(patterns ...string) (file string) {
	var when int64
	for _, p := range patterns {
		found, _ := filepath.Glob(p)
		for _, f := range found {
			if s, err := os.Stat(f); err == nil && !s.IsDir() && s.ModTime().UnixNano() > when {
				file, when = f, s.ModTime().UnixNano()
			}
		}
	}
	return file
}

func output(exe string, args ...string) (string, error) {
	c := exec.Command(exe, args...)
	hide(c)
	b, err := c.Output()
	return strings.ReplaceAll(string(b), "\r", ""), err
}

// Version is as Hamlib says it: 4.7.2.
func Version(exe string) string {
	s, _ := output(exe, "--version")
	if f := strings.Fields(s); len(f) > 2 {
		return f[2]
	}
	return "unknown"
}

var listed = regexp.MustCompile(`^\s*(\d+)\s\s(.+?)\s+\S+\s+(Stable|Beta|Alpha|Untested|Buggy)\s+RIG_MODEL_\S+\s*$`)

// List gives the radios, without those that are programs rather than radios.
func List(exe string) ([]Model, error) {
	s, err := output(exe, "-l")
	if err != nil {
		return nil, err
	}
	var all []Model
	column := 0
	for line := range strings.Lines(s) {
		if i := strings.Index(line, "Model"); column == 0 && i > 0 && strings.Contains(line, "Mfg") {
			column = i
		}
		m := listed.FindStringSubmatch(line)
		if m == nil || len(line) <= column {
			continue
		}
		id, _ := strconv.Atoi(m[1])
		maker := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line[:column]), m[1]))
		name := strings.TrimSpace(strings.TrimPrefix(m[2], maker))
		if id < 1000 || name == "" { // 1 to 999 are Hamlib's dummies, its network, and other programs
			continue
		}
		all = append(all, Model{id, maker, name, m[3]})
	}
	if len(all) == 0 {
		return nil, errors.New("Hamlib gave no list of radios")
	}
	slices.SortFunc(all, func(a, b Model) int {
		return strings.Compare(strings.ToLower(a.Maker+" "+a.Name), strings.ToLower(b.Maker+" "+b.Name))
	})
	return all, nil
}

// caps are what Hamlib can do with a radio.
type caps struct {
	name      string
	com       bool // it is reached by a COM port
	handshake bool // it usually waits for RTS
	can       map[string]string
	levels    map[string]bool
	a, b      string // its two VFOs
}

func dump(exe string, id int) (c caps, err error) {
	s, err := output(exe, "-m", strconv.Itoa(id), "-u")
	if !strings.Contains(s, "Model name:") {
		return c, errors.Join(errors.New("Hamlib doesn't know that radio"), err)
	}
	c = caps{can: map[string]string{}, levels: map[string]bool{}, a: "VFOA", b: "VFOB"}
	maker := ""
	for line := range strings.Lines(s) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		value = strings.TrimSpace(value)
		switch name {
		case "Model name":
			c.name = value
		case "Mfg name":
			maker = value
		case "Port type":
			c.com = value == "RS-232"
		case "Serial speed":
			c.handshake = strings.Contains(value, "CTS/RTS")
		case "Get level":
			for _, l := range strings.Fields(value) {
				l, _, _ = strings.Cut(l, "(")
				c.levels[l] = true
			}
		case "VFO list":
			if v := strings.Fields(value); !slices.Contains(v, "VFOB") && slices.Contains(v, "Sub") {
				c.a, c.b = "Main", "Sub"
			}
		default:
			if n, ok := strings.CutPrefix(name, "Can "); ok {
				c.can[n] = value
			}
		}
	}
	c.name = strings.TrimSpace(maker + " " + c.name)
	return c, nil
}
