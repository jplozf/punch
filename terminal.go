package main

// Words that act on the terminal and the program itself: cls and reset.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/chzyer/readline"
)

// errReset ends the REPL like exit does, and asks main to start punch again.
var errReset = fmt.Errorf("reset: %w", errExit)

// stdoutIsTerminal says whether escape codes make sense; tests replace it.
var stdoutIsTerminal = func() bool { return readline.IsTerminal(int(os.Stdout.Fd())) }

// clearScreen empties the screen and puts the cursor at the top, then writes
// keep, the line being executed, so that it stays in view like the prompt does
// after Ctrl+L in a shell. The scrollback is kept. Nothing is written when
// output goes to a file or a pipe.
func clearScreen(keep string) {
	if !stdoutIsTerminal() {
		return
	}
	fmt.Print("\033[H\033[2J")
	if keep != "" {
		fmt.Println(keep)
	}
}

// cleanExecutable undoes what Linux does to the path of a program whose file
// has been replaced since it started, for example by rebuilding it.
func cleanExecutable(path string) string {
	return strings.TrimSuffix(path, " (deleted)")
}

// executablePath finds the file to run again: the program as it is on disk
// now, so that reset picks up a freshly built punch.
func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe = cleanExecutable(exe)
	if _, err := os.Stat(exe); err != nil {
		return "", err
	}
	return exe, nil
}

// relaunch replaces this process with a new punch started with the same
// arguments. It returns only if that fails.
func relaunch() error {
	exe, err := executablePath()
	if err != nil {
		return err
	}
	argv := append([]string{os.Args[0]}, os.Args[1:]...)
	if err := syscall.Exec(exe, argv, os.Environ()); err == nil {
		return nil // not reached: the process has been replaced
	}
	// Windows cannot replace a process: run the new one and stand in for it.
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		return err
	}
	os.Exit(0)
	return nil
}

func init() {
	builtinDocs["cls"] = wordDoc{"System", "( -- )", "Clear the screen"}
	builtinDocs["reset"] = wordDoc{"System", "( -- )", "Quit and start punch again (REPL only)"}
}
