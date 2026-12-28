package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

const opener = "xdg-open"

// who is the program at the other end of a connection from this computer, by its file's name.
func who(c net.Conn) string {
	far, ok := c.RemoteAddr().(*net.TCPAddr)
	if !ok || far.IP.To4() == nil {
		return ""
	}
	ip := far.IP.To4()
	at := fmt.Sprintf("%02X%02X%02X%02X:%04X", ip[3], ip[2], ip[1], ip[0], far.Port)
	table, _ := os.ReadFile("/proc/net/tcp")
	for line := range strings.Lines(string(table)) {
		if f := strings.Fields(line); len(f) > 9 && f[1] == at && f[9] != "0" {
			return holder("socket:[" + f[9] + "]")
		}
	}
	return ""
}

func holder(socket string) string {
	all, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, fd := range all {
		if to, err := os.Readlink(fd); err != nil || to != socket {
			continue
		}
		dir := filepath.Dir(filepath.Dir(fd))
		if exe, err := os.Readlink(dir + "/exe"); err == nil {
			return filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
		}
		name, _ := os.ReadFile(dir + "/comm")
		return strings.TrimSpace(string(name))
	}
	return ""
}
