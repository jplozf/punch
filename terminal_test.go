package main

import (
	"errors"
	"testing"
)

func TestCls(t *testing.T) {
	old := stdoutIsTerminal
	defer func() { stdoutIsTerminal = old }()
	vm := newTestVM(t)
	_ = vm.Run(`1 2`)

	stdoutIsTerminal = func() bool { return true }
	if out := captureOutput(t, func() { _ = vm.Run(`cls`) }); out != "\033[H\033[2J" {
		t.Errorf("cls wrote %q", out)
	}
	// The line being executed, with its prompt, is kept at the top.
	vm.echoLine = "[00002] 2 \u2bc8 1 2 + cls"
	if out := captureOutput(t, func() { _ = vm.Run(`cls`) }); out != "\033[H\033[2J[00002] 2 \u2bc8 1 2 + cls\n" {
		t.Errorf("cls with a line to keep wrote %q", out)
	}
	if inline(vm) != "stack: [ 1 2 ]" {
		t.Errorf("cls must not touch the stack: %s", inline(vm))
	}
	// Redirected to a file or a pipe, nothing is written.
	stdoutIsTerminal = func() bool { return false }
	if out := captureOutput(t, func() { _ = vm.Run(`cls`) }); out != "" {
		t.Errorf("cls wrote %q to a pipe", out)
	}
}

func TestReset(t *testing.T) {
	vm := newTestVM(t)
	// Not at the REPL (a script, init.rpn): no way to restart.
	if err := vm.Run(`1 reset`); err == nil || errors.Is(err, errExit) {
		t.Errorf("reset outside the REPL: %v", err)
	}
	if len(vm.Stack) != 0 {
		t.Error("a refused reset must roll the line back")
	}

	// At the REPL it ends the session like exit, but asks for a restart,
	// and keeps what the line did so that the state can be saved.
	vm.readLine = func(string) (string, error) { return "", nil }
	err := vm.Run(`5 'x sto 7 reset`)
	if !errors.Is(err, errReset) || !errors.Is(err, errExit) {
		t.Fatalf("got %v", err)
	}
	if inline(vm) != "stack: [ 7 ]" || vm.Env["x"].Num != 5 {
		t.Errorf("reset must keep the work of its line: %s %v", inline(vm), vm.Env)
	}
	if errors.Is(errExit, errReset) {
		t.Error("a plain exit must not restart")
	}
}

func TestCleanExecutable(t *testing.T) {
	for in, want := range map[string]string{
		"/home/me/punch":               "/home/me/punch",
		"/home/me/punch (deleted)":     "/home/me/punch",
		"/home/my (deleted) dir/punch": "/home/my (deleted) dir/punch",
	} {
		if got := cleanExecutable(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	exe, err := executablePath()
	if err != nil || exe == "" {
		t.Errorf("executablePath: %q %v", exe, err)
	}
}
