package main

import (
	"errors"
	"fmt"
)

// ports are where programs find this one, all at 127.0.0.1, as nothing has to be reached
// from outside. 0 leaves one out.
type ports struct {
	Page      int `json:"page"`      // the window's own
	Commander int `json:"commander"` // programs set to DXLab Commander; its DDE link goes with it
	Hamlib    int `json:"hamlib"`    // programs set to Hamlib NET rigctl
	Yaesu     int `json:"yaesu"`     // programs that speak an FTDX-5000's language over TCP
}

// usual are the ports until others are chosen. Commander's and Hamlib's are those that
// programs expect; the other two only have to be free.
var usual = ports{Page: 8098, Commander: 52002, Hamlib: 4532, Yaesu: 14510}

func (p ports) check() error {
	if p.Page == 0 {
		return errors.New("the window needs a port")
	}
	seen := map[int]bool{}
	for _, n := range []int{p.Page, p.Commander, p.Hamlib, p.Yaesu} {
		if n == 0 {
			continue
		}
		if n < 1024 || n > 65535 {
			return fmt.Errorf("%d: want a port from 1024 to 65535, or 0 for none", n)
		}
		if seen[n] {
			return fmt.Errorf("%d is there twice", n)
		}
		seen[n] = true
	}
	return nil
}

func address(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

// way is one of the ways in, as the window shows it.
type way struct {
	Name string `json:"name"`
	Addr string `json:"addr"`
	Say  string `json:"say,omitempty"` // why it isn't there
}
