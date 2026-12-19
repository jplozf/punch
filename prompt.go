package main

// The "prompt" word: ask the user for a line of text and keep it in a variable.

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var errNoInput = errors.New("no input available (end of input)")

// inputPrompt is "[INPUT]    question : ", laid out like the normal prompt so
// that the input starts at the same column.
func inputPrompt(text string, width int, color bool) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	if utf8.RuneCountInString(text) > width {
		text = string([]rune(text)[:width-1]) + "…"
	}
	return paint(color, colorGray, "[INPUT]") + " " +
		paint(color, colorGreen, fmt.Sprintf("%*s", width, text)) + " : "
}

// ask shows the question and returns the line that the user types.
func (vm *VM) ask(text string) (string, error) {
	if vm.midLine {
		fmt.Println()
		vm.midLine = false
	}
	if vm.readLine != nil { // the REPL: full line editing
		return vm.readLine(inputPrompt(text, vm.fieldWidth, colorEnabled()))
	}
	// A script: read standard input byte by byte, so that nothing meant for
	// a later REPL is swallowed.
	fmt.Print(inputPrompt(text, vm.fieldWidth, colorEnabled()))
	var line []byte
	one := make([]byte, 1)
	for {
		n, err := os.Stdin.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return strings.TrimRight(string(line), "\r"), nil
			}
			line = append(line, one[0])
		}
		if err != nil {
			if len(line) > 0 {
				return string(line), nil
			}
			return "", errNoInput
		}
	}
}

// checkVarName says whether a name may be used for a variable.
func checkVarName(name string) error {
	if _, builtin := builtinDocs[name]; builtin && !overridable(name) {
		return fmt.Errorf("cannot redefine built-in word %q", name)
	}
	_, isLiteral, _ := parseIntegerLiteral(name)
	if _, err := strconv.ParseFloat(name, 64); err == nil || isLiteral {
		return fmt.Errorf("%q reads as a number and cannot be a variable name", name)
	}
	return nil
}

// setVar stores a value in a variable, as sto does.
func (vm *VM) setVar(name string, val Value) error {
	if err := checkVarName(name); err != nil {
		return err
	}
	vm.Env[name] = val
	if vm.source != "" {
		vm.Sources[name] = vm.source
	} else {
		delete(vm.Sources, name) // now defined by hand
	}
	return nil
}

func init() {
	builtinDocs["prompt"] = wordDoc{"System", `( "question" 'var -- )`, "Ask for a line of text and keep it, as a string, in a variable"}
}
