package main

import (
	"encoding/json"
	"net/http"
	"runtime"
	"runtime/debug"

	"catbridge/internal/hamlib"
)

const home = "https://github.com/timhavens/catbridge"

// build is which version this is. Go puts it into a program that is built from its git
// folder; with go run, or without git, there is none.
type build struct {
	Commit  string `json:"commit,omitempty"`
	When    string `json:"when,omitempty"`    // the commit's, UTC
	Changed bool   `json:"changed,omitempty"` // built with changes that aren't in the commit
}

var version = func() (v build) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return v
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			v.Commit = s.Value
		case "vcs.time":
			v.When = s.Value
		case "vcs.modified":
			v.Changed = s.Value == "true"
		}
	}
	return v
}()

// short is what the window always shows: the commit, with a + if there is more than that in it.
func (v build) short() string {
	if v.Commit == "" {
		return "no commit"
	}
	s := v.Commit[:min(7, len(v.Commit))]
	if v.Changed {
		s += "+"
	}
	return s
}

func (s *server) about(w http.ResponseWriter, r *http.Request) {
	out := struct {
		build
		Home   string `json:"home"`
		Hamlib string `json:"hamlib"`
		System string `json:"system"`
	}{version, home, "not on this PC", runtime.Version() + ", " + runtime.GOOS + "/" + runtime.GOARCH}
	if exe, err := s.hamlib(); err == nil {
		out.Hamlib = hamlib.Version(exe) + ", " + exe
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
