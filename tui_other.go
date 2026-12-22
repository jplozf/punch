//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package main

import (
	"errors"
	"time"

	"github.com/chzyer/readline"
)

var errNoTUI = errors.New("text screens are not supported on this system")

func readlineIsTerminal(fd int) bool { return readline.IsTerminal(fd) }

func readTTYByte(time.Duration, func() bool) (byte, bool, error) { return 0, false, errNoTUI }
func enterCbreak() (func(), error)                               { return nil, errNoTUI }
func terminalSize() (int, int, error)                            { return 0, 0, errNoTUI }
