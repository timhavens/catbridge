// Package serial opens a COM port for a radio's CAT. The lines that can key a transmitter,
// RTS and DTR, are off, unless RTS is asked for.
package serial

import (
	"errors"
	"regexp"
	"slices"
)

var portName = regexp.MustCompile(`^COM[1-9][0-9]{0,2}$`)

// Check opens nothing.
func Check(name string, baud int) error {
	if !portName.MatchString(name) {
		return errors.New("the port has to be as Windows names it, COM and a number")
	}
	if !slices.Contains([]int{4800, 9600, 19200, 38400}, baud) {
		return errors.New("the speed has to be 4800, 9600, 19200 or 38400")
	}
	return nil
}
