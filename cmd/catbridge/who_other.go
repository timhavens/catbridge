//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

// openWindow shows the page in the usual browser.
func openWindow(url, _ string) error {
	c := exec.Command(opener, url)
	if err := c.Start(); err != nil {
		return fmt.Errorf("open %s in a browser", url)
	}
	go c.Wait()
	return nil
}

func tell(err error) { fmt.Fprintln(os.Stderr, err) }

var trayGone = func() {}

func tray(func() (string, bool, bool), func(), func(), <-chan struct{}) error { return nil }

type dde struct {
	b        *bridge
	service  string
	topics   []string
	programs []string

	kind  string
	now   func() (*bridge, map[string]string)
	does  func(b *bridge, p *program, text string)
	again string
}

func serveDDE(*dde, <-chan struct{}) (<-chan struct{}, error) {
	gone := make(chan struct{})
	close(gone)
	return gone, nil
}
