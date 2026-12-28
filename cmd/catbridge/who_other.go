//go:build !windows

package main

import (
	"errors"
	"fmt"
	"net"
	"os"
)

func who(net.Conn) string             { return "" }
func openWindow(string, string) error { return errors.New("open the page in a browser") }
func tell(err error)                  { fmt.Fprintln(os.Stderr, err) }

var trayGone = func() {}

func tray(func() (string, bool, bool), func(), func(), <-chan struct{}) error { return nil }

type dde struct {
	b        *bridge
	service  string
	topics   []string
	programs []string
}

func serveDDE(*dde, <-chan struct{}) (<-chan struct{}, error) {
	gone := make(chan struct{})
	close(gone)
	return gone, nil
}
