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
	if !slices.Contains([]int{1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200}, baud) {
		return errors.New("the speed has to be one from 1200 to 115200 that radios have")
	}
	return nil
}
