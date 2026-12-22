//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"errors"
	"os"
	"time"

	"github.com/chzyer/readline"
	"golang.org/x/sys/unix"
)

func readlineIsTerminal(fd int) bool { return readline.IsTerminal(fd) }

// readTTYByte waits for one byte from the keyboard. timeout < 0 waits for
// ever, 0 only looks. It checks for Ctrl+C about every 50 ms.
func readTTYByte(timeout time.Duration, interrupted func() bool) (byte, bool, error) {
	fd := int(os.Stdin.Fd())
	start := time.Now()
	for {
		if interrupted() {
			return 0, false, errInterrupted
		}
		slice, last := 50*time.Millisecond, false
		if timeout >= 0 {
			if left := timeout - time.Since(start); left <= slice {
				slice, last = max(left, 0), true
			}
		}
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, int(slice.Milliseconds()))
		if err != nil && !errors.Is(err, unix.EINTR) {
			return 0, false, err
		}
		if n > 0 {
			var buf [1]byte
			m, err := unix.Read(fd, buf[:])
			switch {
			case errors.Is(err, unix.EINTR), errors.Is(err, unix.EAGAIN):
				continue
			case err != nil:
				return 0, false, err
			case m == 0:
				return 0, false, errNoInput
			}
			return buf[0], true, nil
		}
		if last {
			return 0, false, nil
		}
	}
}

// enterCbreak makes keys arrive one by one and without echo; Ctrl+C still
// sends an interrupt. The function it returns puts the terminal back.
func enterCbreak() (func(), error) {
	fd := int(os.Stdin.Fd())
	old, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return nil, err
	}
	mode := *old
	mode.Lflag &^= unix.ICANON | unix.ECHO
	mode.Cc[unix.VMIN], mode.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &mode); err != nil {
		return nil, err
	}
	return func() { unix.IoctlSetTermios(fd, ioctlSetTermios, old) }, nil
}

func terminalSize() (rows, cols int, err error) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, err
	}
	return int(ws.Row), int(ws.Col), nil
}
