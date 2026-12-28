// Package serial opens a serial port for a radio's CAT. The lines that can key a transmitter,
// RTS and DTR, are off, unless RTS is asked for.
package serial

import (
	"errors"
	"slices"
)

// Check opens nothing.
func Check(name string, baud int) error {
	if !portName.MatchString(name) {
		return errName
	}
	if !slices.Contains([]int{1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200}, baud) {
		return errors.New("the speed has to be one from 1200 to 115200 that radios have")
	}
	return nil
}
