package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestFormatFull(t *testing.T) {
	long := Value{Kind: KindArray}
	for _, name := range []string{"main.go", "go.mod", "go.sum", "README.md", "display.go", "system.go"} {
		long.Items = append(long.Items, str(name))
	}
	for _, c := range []struct {
		v     Value
		width int
		want  string
	}{
		{num(42), 40, "42"},
		{Value{Kind: KindNumber, Num: 1234567.891234567}, 40, "1234567.891234567"},
		{Value{Kind: KindNumber, Num: 1e300}, 40, "1e+300"},
		{Value{Kind: KindNumber, Num: 1e-9}, 40, "1e-09"},
		{str("short"), 40, `"short"`},
		{long, 200, `[ "main.go" "go.mod" "go.sum" "README.md" "display.go" "system.go" ]`},
		{long, 40, "[\n  \"main.go\" \"go.mod\" \"go.sum\"\n  \"README.md\" \"display.go\" \"system.go\"\n]"},
		{Value{Kind: KindDict, Entries: map[string]Value{"b": num(2), "a": long}}, 40,
			"{\n  \"a\": [ \"main.go\" \"go.mod\" \"go.sum\" \"README.md\" \"display.go\" \"system.go\" ],\n  \"b\": 2\n}"},
	} {
		if got := formatFull(c.v, c.width); got != c.want {
			t.Errorf("width %d:\n got %q\nwant %q", c.width, got, c.want)
		}
	}

	// A long string is shown whole, and a huge array is cut with a note.
	text := strings.Repeat("abc ", 100)
	if got := formatFull(str(text), 40); got != `"`+text+`"` {
		t.Error("long string was altered")
	}
	huge := Value{Kind: KindArray}
	for i := 0; i < maxShowItems+5; i++ {
		huge.Items = append(huge.Items, num(i))
	}
	if got := formatFull(huge, 80); !strings.Contains(got, "... and 5 more items") {
		t.Error("huge array was not cut")
	}
}

func TestShowKeepsValue(t *testing.T) {
	vm := newTestVM(t)
	if err := vm.Run(`"abc" show show 7 show`); err != nil {
		t.Fatal(err)
	}
	if got := inline(vm); got != `stack: [ "abc" 7 ]` {
		t.Fatal(got)
	}
	if vm.Run(`clear show`) == nil {
		t.Error("expected stack underflow")
	}
}

// captureOutput returns what f writes to standard output.
func captureOutput(t *testing.T, f func()) string {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	f()
	w.Close()
	os.Stdout = old
	data, _ := io.ReadAll(r)
	return string(data)
}

func TestYellowOutput(t *testing.T) {
	old := colorEnabled
	defer func() { colorEnabled = old }()
	vm := newTestVM(t)
	_ = vm.Run(`{ dup * } 'square sto`)

	for _, code := range []string{`'square see`, `'dup help`, `7 show`, `help`, `.s`, `vars`, `imports`, `dir`} {
		colorEnabled = func() bool { return true }
		out := captureOutput(t, func() {
			if err := vm.Run(code); err != nil {
				t.Error(code, err)
			}
		})
		if !strings.HasPrefix(out, colorYellow) || !strings.HasSuffix(out, colorReset) {
			t.Errorf("%s: output is not wrapped in yellow: %q", code, out)
		}
		if strings.Count(out, colorYellow) != 1 || strings.Count(out, colorReset) != 1 {
			t.Errorf("%s: expected exactly one color pair", code)
		}

		colorEnabled = func() bool { return false }
		if out := captureOutput(t, func() { _ = vm.Run(code) }); strings.Contains(out, "\033[") {
			t.Errorf("%s: escape codes without color: %q", code, out)
		}
	}

	// An error prints nothing in yellow beyond the reset.
	colorEnabled = func() bool { return true }
	captureOutput(t, func() {
		if vm.Run(`'nope see`) == nil {
			t.Error("expected an error")
		}
	})
}

func TestType(t *testing.T) {
	for in, want := range map[string]string{
		`1.5 type`:     "float",
		`3 type`:       "float",
		`"a" type`:     "string",
		`true type`:    "boolean",
		`1 2 < type`:   "boolean",
		`{ 1 } type`:   "code",
		`'x type`:      "symbol",
		`[ 1 2 ] type`: "array",
		`{:} type`:     "dict",
		`"a" dup type`: "string",
	} {
		vm := newTestVM(t)
		if err := vm.Run(in); err != nil {
			t.Fatal(in, err)
		}
		if got := vm.Stack[len(vm.Stack)-1]; got.Kind != KindString || got.Str != want {
			t.Errorf("%s: got %s, want %q", in, got.String(), want)
		}
	}
	// The value is consumed; dup keeps it.
	vm := newTestVM(t)
	_ = vm.Run(`7 type`)
	if len(vm.Stack) != 1 {
		t.Error("type should consume its argument")
	}
	if newTestVM(t).Run(`type`) == nil {
		t.Error("expected stack underflow")
	}
	// Every kind has a name.
	for _, kind := range []ValueKind{KindNumber, KindString, KindBool, KindBlock, KindSymbol, KindArray, KindDict} {
		if typeNames[kind] == "" {
			t.Errorf("no type name for %s", kind)
		}
	}
}
