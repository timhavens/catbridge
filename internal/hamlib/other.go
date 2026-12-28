//go:build !windows

package hamlib

import (
	"os"
	"os/exec"
	"runtime"
)

const device, noPort, tail = "", "there is no %s", ""

var getIt = map[bool]string{
	true:  "With Homebrew: brew install hamlib",
	false: "On Debian, Ubuntu and Raspberry Pi OS: sudo apt install libhamlib-utils",
}[runtime.GOOS == "darwin"]

// places are where rigctl can be, the best first.
var places = [][]string{
	{"/usr/local/bin/rigctl", "/opt/homebrew/bin/rigctl", "/opt/local/bin/rigctl"},
	{"/usr/bin/rigctl-*", "/usr/local/bin/rigctl-*"},
	{"/Applications/[Ww][Ss][Jj][Tt]*.app/Contents/MacOS/rigctl-*"},
	{"/Applications/[Jj][Tt][Dd][Xx]*.app/Contents/MacOS/rigctl-*"},
}

func hide(*exec.Cmd) {}

// portThere is whether there is a port of that name. It opens nothing.
func portThere(name string) bool {
	s, err := os.Stat(name)
	return err == nil && s.Mode()&os.ModeCharDevice != 0
}
