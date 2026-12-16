package main

// The REPL's prompt line and error lines.

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	arrow      = "⯈"
	fieldWidth = 22 // width of the top-of-stack field
	maxField   = 40 // longer values are cut

	colorGray  = "\033[37m"
	colorGreen = "\033[32m"
	colorRed   = "\033[31m"
	colorReset = "\033[0m"
)

func paint(color bool, code, s string) string {
	if !color {
		return s
	}
	return code + s + colorReset
}

// formatTop renders the value shown in the prompt.
func formatTop(v Value) string {
	if v.Kind == KindNumber {
		// Very large and very small numbers need an exponent to stay readable.
		if a := math.Abs(v.Num); !math.IsInf(a, 0) && (a >= 1e15 || (a != 0 && a < 1e-6)) {
			return fmt.Sprintf("%.6e", v.Num)
		}
		return fmt.Sprintf("%.6f", v.Num)
	}
	s := flattenForHistory(v.String())
	if utf8.RuneCountInString(s) > maxField {
		s = string([]rune(s)[:maxField-1]) + "…"
	}
	return s
}

// prompt is "[depth]  top ⯈ ".
func (vm *VM) prompt(color bool) string {
	top := ""
	if n := len(vm.Stack); n > 0 {
		top = formatTop(vm.Stack[n-1])
	}
	return fmt.Sprintf("%s%s %s ",
		paint(color, colorGray, fmt.Sprintf("[%05d]", len(vm.Stack))),
		paint(color, colorGreen, fmt.Sprintf("%*s", fieldWidth, top)),
		arrow)
}

// continuationPrompt lines up with prompt while a block or string is open.
func continuationPrompt() string {
	return fmt.Sprintf("[.....]%*s %s ", fieldWidth, "", arrow)
}

type unknownWordError string

func (e unknownWordError) Error() string { return "unknown word: " + string(e) }

// errorCodes is checked in order: the first matching fragment wins.
var errorCodes = []struct {
	code      int
	fragments []string
}{
	{2, []string{"stack underflow"}},
	{6, []string{"unclosed", "unexpected", "unterminated", "bad string"}},
	{8, []string{"limit"}},
	{5, []string{"undefined variable", "not found", "cannot redefine", "cannot be a variable"}},
	{3, []string{"expects", "requires", "must leave", "must return"}},
	{4, []string{"by zero", "negative", "needs", "out of range", "must be", "is not a", "invalid", "empty", "after end"}},
}

// errorCode returns: 1 unrecognized command, 2 stack underflow, 3 wrong type,
// 4 bad value, 5 name, 6 syntax, 7 file, 8 limit, 9 interrupted, 99 other.
func errorCode(err error) int {
	var unknown unknownWordError
	var path *fs.PathError
	switch {
	case errors.As(err, &unknown):
		return 1
	case errors.As(err, &path):
		return 7
	case errors.Is(err, errInterrupted):
		return 9
	}
	for _, e := range errorCodes {
		for _, fragment := range e.fragments {
			if strings.Contains(err.Error(), fragment) {
				return e.code
			}
		}
	}
	return 99
}

// errorLine renders "[E0001] Unrecognized command". input is the line typed:
// an unknown word is named only when it is not visible there.
func errorLine(err error, input string, color bool) string {
	msg := err.Error()
	var unknown unknownWordError
	if errors.As(err, &unknown) {
		msg = "Unrecognized command"
		if tokens, _ := Tokenize(input); !containsToken(tokens, string(unknown)) {
			msg += ": " + string(unknown)
		}
	}
	first, size := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(first)) + msg[size:]
	return paint(color, colorGray, fmt.Sprintf("[E%04d]", errorCode(err))) + " " + paint(color, colorRed, msg)
}

func containsToken(tokens []string, word string) bool {
	for _, t := range tokens {
		if t == word {
			return true
		}
	}
	return false
}
