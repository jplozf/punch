package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

func TestInputPromptLayout(t *testing.T) {
	// The question sits in the same field as the top value, and the colon takes the arrow's place.
	got := inputPrompt("Enter a city", 30, false)
	if want := "[INPUT] " + strings.Repeat(" ", 18) + "Enter a city : "; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	normal := newTestVM(t).prompt(false)
	if len([]rune(got)) != len([]rune(normal)) {
		t.Errorf("not aligned with the normal prompt:\n%q\n%q", got, normal)
	}
	if cut := inputPrompt(strings.Repeat("x", 40), 30, false); !strings.Contains(cut, strings.Repeat("x", 29)+"… : ") {
		t.Errorf("long question: %q", cut)
	}
	if clean := inputPrompt("two\nlines\tand\x1b[31m", 30, false); strings.ContainsAny(clean, "\n\t\x1b") {
		t.Errorf("control characters leaked into the prompt: %q", clean)
	}
	if colored := inputPrompt("Q", 30, true); !strings.HasPrefix(colored, colorGray+"[INPUT]"+colorReset) {
		t.Errorf("colors: %q", colored)
	}
}

func TestPromptWord(t *testing.T) {
	vm := newTestVM(t)
	var shown []string
	answers := []string{"Paris", "  42  ", ""}
	vm.readLine = func(p string) (string, error) {
		shown = append(shown, p)
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}
	if err := vm.Run(`"City" 'city prompt "Number" 'n prompt "Empty" 'e prompt 7`); err != nil {
		t.Fatal(err)
	}
	// Answers are kept as typed, as strings, and nothing is left on the stack.
	if got := inline(vm); got != "stack: [ 7 ]" {
		t.Error(got)
	}
	for name, want := range map[string]string{"city": "Paris", "n": "  42  ", "e": ""} {
		if v := vm.Env[name]; v.Kind != KindString || v.Str != want {
			t.Errorf("%s = %v, want %q", name, v, want)
		}
	}
	if len(shown) != 3 || !strings.HasPrefix(shown[0], "[INPUT] ") || !strings.HasSuffix(shown[0], "City : ") {
		t.Errorf("prompts shown: %q", shown)
	}
	if err := vm.Run(`city >upper`); err == nil {
		t.Error("unknown word expected")
	}
	if err := vm.Run(`clear n >num 1 +`); err != nil || inline(vm) != "stack: [ 43 ]" {
		t.Errorf("%v %s", err, inline(vm))
	}

	// The answer is available at once, and a library can use it.
	vm.readLine = func(string) (string, error) { return "Paris", nil }
	if err := vm.Run(`clear "x" 'who prompt "Hello, " who concat`); err != nil || inline(vm) != `stack: [ "Hello, Paris" ]` {
		t.Errorf("%v %s", err, inline(vm))
	}
}

func TestPromptErrors(t *testing.T) {
	vm := newTestVM(t)
	asked := 0
	vm.readLine = func(string) (string, error) { asked++; return "x", nil }
	for in, code := range map[string]int{
		`"Q" 'dup prompt`: 5, // a built-in word
		`"Q" '3 prompt`:   5,
		`'v prompt`:       2, // the question is missing
		`1 'v prompt`:     3,
		`"Q" "v" prompt`:  3,
		`"Q" prompt`:      2, // the variable is missing
	} {
		if err := vm.Run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
	if asked != 0 {
		t.Errorf("a bad variable name must be refused before asking, but %d questions were asked", asked)
	}

	// Cancelling (Ctrl+C or Ctrl+D) leaves everything as it was.
	vm.readLine = func(string) (string, error) { return "", errInterrupted }
	if err := vm.Run(`5 "Q" 'v prompt`); err != errInterrupted || errorCode(err) != 9 {
		t.Errorf("cancel: %v", err)
	}
	if _, set := vm.Env["v"]; set || len(vm.Stack) != 0 {
		t.Errorf("a cancelled prompt must change nothing: %v %v", vm.Env, vm.Stack)
	}
}

func TestPromptFromScript(t *testing.T) {
	r, w, _ := os.Pipe()
	oldStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()
	io.WriteString(w, "first answer\r\nsecond\nlast without newline")
	w.Close()

	vm := newTestVM(t)
	out := captureOutput(t, func() {
		if err := vm.Run(`"One" 'a prompt "Two" 'b prompt "Three" 'c prompt`); err != nil {
			t.Error(err)
		}
	})
	for name, want := range map[string]string{"a": "first answer", "b": "second", "c": "last without newline"} {
		if v := vm.Env[name]; v.Str != want {
			t.Errorf("%s = %q, want %q", name, v.Str, want)
		}
	}
	if !strings.Contains(out, fmt.Sprintf("[INPUT] %*s : ", vm.fieldWidth, "One")) {
		t.Errorf("the question was not shown: %q", out)
	}
	// Input has run out.
	if err := vm.Run(`"Four" 'd prompt`); err != errNoInput || errorCode(err) != 9 {
		t.Errorf("end of input: %v", err)
	}
}
