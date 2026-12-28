package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const opener = "open"

// who is the program at the other end of a connection from this computer, by its file's name.
func who(c net.Conn) string {
	far, ok := c.RemoteAddr().(*net.TCPAddr)
	if !ok || far.IP.To4() == nil {
		return ""
	}
	ctx, done := context.WithTimeout(context.Background(), 2*time.Second)
	defer done()
	out, _ := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "+c", "0", "-a", "-iTCP@127.0.0.1:"+strconv.Itoa(far.Port), "-sTCP:ESTABLISHED", "-Fpc").Output()
	me := false // this program is at the near end
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSpace(line)
		if pid, ok := strings.CutPrefix(line, "p"); ok {
			me = pid == strconv.Itoa(os.Getpid())
		} else if name, ok := strings.CutPrefix(line, "c"); ok && !me {
			return filepath.Base(name)
		}
	}
	return ""
}
