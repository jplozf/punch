package main

import (
	"strings"
	"testing"
)

func TestFarewell(t *testing.T) {
	oldCount, oldHash := commitCount, commitHash
	defer func() { commitCount, commitHash = oldCount, oldHash }()
	commitCount, commitHash = "7", "4256fa"
	if got, want := farewell(), " ⛃ Punch v0.7-4256fa - https://github.com/jplozf/punch"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBanner(t *testing.T) {
	oldCount, oldHash := commitCount, commitHash
	defer func() { commitCount, commitHash = oldCount, oldHash }()
	commitCount, commitHash = "7", "4256fa"

	want := strings.Join([]string{
		"                        _",
		" _ __  _   _ _ __   ___| |__",
		"| '_ \\| | | | '_ \\ / __| '_ \\",
		"| |_) | |_| | | | | (__| | | |",
		"| .__/ \\__,_|_| |_|\\___|_| |_|",
		"|_| © JPL 2027 - v0.7-4256fa",
		"",
		"Punch, a RPN REPL.",
		"Type 'help' for words, Tab to complete, Ctrl+D or 'exit' to quit.",
		"",
	}, "\n")
	if got := banner(); got != want {
		t.Errorf("banner:\n%s\nwant:\n%s", got, want)
	}
}
