//go:build !windows

package serial

import (
	"errors"
	"os"
)

func Open(string, int, bool) (*os.File, error) { return nil, errors.New("only on Windows") }
