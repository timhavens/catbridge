//go:build !windows

package hamlib

import "os/exec"

func hide(*exec.Cmd) {}

func portThere(string) bool { return true }
