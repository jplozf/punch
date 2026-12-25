package main

// The REPL's prompt line and error lines.

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chzyer/readline"
)

const (
	arrow = "⯈"

	colorGray   = "\033[37m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorRed    = "\033[31m"
	colorReset  = "\033[0m"
)

// colorEnabled says whether output may use colors: only on a terminal, and
// not when NO_COLOR is set. Tests replace it.
var colorEnabled = func() bool {
	return readline.IsTerminal(int(os.Stdout.Fd())) && os.Getenv("NO_COLOR") == ""
}

// yellowOutput runs f, which prints, and shows what it prints in yellow.
func yellowOutput(f func() error) error {
	if !colorEnabled() {
		return f()
	}
	fmt.Print(colorYellow)
	defer fmt.Print(colorReset)
	return f()
}

func paint(color bool, code, s string) string {
	if !color {
		return s
	}
	return code + s + colorReset
}

const (
	defaultFieldWidth = 30 // width of the top-of-stack field, always the same
	minFieldWidth     = 12
	maxFieldWidth     = 100

	defaultDecimals = 6
	maxDecimals     = 20
)

// formatNumber shows n with the given number of decimals; -1 means as many
// as needed to be exact.
func formatNumber(n float64, decimals int) string {
	if decimals < 0 {
		return showNumber(n)
	}
	// Very large and very small numbers need an exponent to stay readable.
	if a := math.Abs(n); !math.IsInf(a, 0) && (a >= 1e15 || (a != 0 && a < 1e-6)) {
		return fmt.Sprintf("%.*e", decimals, n)
	}
	return fmt.Sprintf("%.*f", decimals, n)
}

// formatTop renders the value shown in the prompt, cut with … if it does not
// fit in width characters.
func formatTop(v Value, decimals, width, base int) string {
	var s string
	if v.Kind == KindNumber && v.Integer {
		s = formatInt(v.Int, base)
	} else if v.Kind == KindNumber {
		s = formatNumber(v.Num, decimals)
	} else {
		s = flattenForHistory(v.String())
	}
	if utf8.RuneCountInString(s) > width {
		s = string([]rune(s)[:width-1]) + "…"
	}
	return s
}

// prompt is "[depth]  top ⯈ ".
func (vm *VM) prompt(color bool) string {
	top := ""
	if n := len(vm.Stack); n > 0 {
		top = formatTop(vm.Stack[n-1], vm.decimals, vm.fieldWidth, vm.base)
	}
	return fmt.Sprintf("%s %s %s ",
		paint(color, colorGray, fmt.Sprintf("[%05d]", len(vm.Stack))),
		paint(color, colorGreen, fmt.Sprintf("%*s", vm.fieldWidth, top)),
		arrow)
}

// continuationPrompt lines up with prompt while a block or string is open.
func continuationPrompt(width int) string {
	return fmt.Sprintf("[.....] %*s %s ", width, "", arrow)
}

type unknownWordError string

func (e unknownWordError) Error() string { return "unknown word: " + string(e) }

// errorCodes is checked in order: the first matching fragment wins.
var errorCodes = []struct {
	code      int
	fragments []string
}{
	{2, []string{"stack underflow"}},
	{6, []string{"unclosed", "unexpected", "unterminated", "bad string", "bad JSON", "bad number"}},
	{8, []string{"limit"}},
	{5, []string{"undefined variable", "not found", "cannot redefine", "cannot be a variable", "ambiguous"}},
	{7, []string{"no editor", "editor failed", "no audio player", "audio player failed", "file handle", "end of file", "not open for", "terminal is required"}},
	{3, []string{"expects", "requires", "must leave", "must return", "cannot store", "cannot bind"}},
	{4, []string{"by zero", "negative", "needs", "out of range", "must be", "is not a", "invalid", "empty", "after end", "bad file mode", "overflow", "bad color", "off the screen", "bad picture", "is not a number", "must be from", "no field yet"}},
}

// errorCode returns: 1 unrecognized command, 2 stack underflow, 3 wrong type,
// 4 bad value, 5 name, 6 syntax, 7 file, 8 limit, 9 interrupted, 99 other.
func errorCode(err error) int {
	var unknown unknownWordError
	var path *fs.PathError
	var link *os.LinkError
	var database dbError
	switch {
	case errors.As(err, &unknown):
		return 1
	case errors.As(err, &database):
		return 10
	case errors.As(err, &path), errors.As(err, &link):
		return 7
	case errors.Is(err, errInterrupted), errors.Is(err, errNoInput):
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

const (
	copyright = "© JPL 2027"
	homepage  = "https://github.com/jplozf/punch"
)

// farewell is shown when the REPL ends.
func farewell() string {
	return " ⛃ Punch " + version() + " - " + homepage
}

// banner is shown when the REPL starts.
func banner() string {
	return `                        _
 _ __  _   _ _ __   ___| |__
| '_ \| | | | '_ \ / __| '_ \
| |_) | |_| | | | | (__| | | |
| .__/ \__,_|_| |_|\___|_| |_|
|_| ` + copyright + " - " + version() + `

Punch, a RPN REPL.
Type 'help' for words, Tab to complete, Ctrl+D or 'exit' to quit.
`
}
