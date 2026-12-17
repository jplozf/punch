package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLib(t *testing.T, dir, name, code string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestForget(t *testing.T) {
	dir := t.TempDir()
	inner := writeLib(t, dir, "inner.rpn", `{ 1 } 'one sto`)
	lib := writeLib(t, dir, "lib.rpn", `
		{ 2 } 'two sto  'two "two doc" doc
		7 'seven sto
		{ 3 } 'three sto
		"`+inner+`" import`)
	vm := newTestVM(t)

	if err := vm.Run(`"` + lib + `" import { 9 } 'mine sto`); err != nil {
		t.Fatal(err)
	}
	if len(vm.Sources) != 5-1 { // two, seven, three, one (mine is not imported)
		t.Fatalf("sources: %v", vm.Sources)
	}
	// Redefining by hand takes the word out of the library's hands.
	if err := vm.Run(`{ 33 } 'three sto`); err != nil {
		t.Fatal(err)
	}

	// The state, including sources, survives a restart.
	if err := vm.SaveState(); err != nil {
		t.Fatal(err)
	}
	vm, _ = NewVM(true)

	// Forgetting by the name alone finds the file by its tail.
	if err := vm.Run(`"lib.rpn" forget`); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"two", "seven"} {
		if _, ok := vm.Env[gone]; ok {
			t.Errorf("%s was not forgotten", gone)
		}
	}
	if _, ok := vm.Docs["two"]; ok {
		t.Error("docstring was not forgotten")
	}
	for _, kept := range []string{"mine", "three", "one"} {
		if _, ok := vm.Env[kept]; !ok {
			t.Errorf("%s should have been kept", kept)
		}
	}

	// A nested import belongs to the innermost file.
	if err := vm.Run(`"` + inner + `" forget`); err != nil {
		t.Fatal(err)
	}
	if _, ok := vm.Env["one"]; ok {
		t.Error("one was not forgotten")
	}

	// Undo brings the definitions back.
	if err := vm.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, ok := vm.Env["one"]; !ok || vm.Sources["one"] != inner {
		t.Error("undo did not restore the definitions and their source")
	}

	// Nothing left to forget, and deleting a word clears its source.
	if err := vm.Run(`"lib.rpn" forget`); err == nil {
		t.Error("expected an error: nothing from lib.rpn is left")
	}
	_ = vm.Run(`'one del`)
	if _, ok := vm.Sources["one"]; ok {
		t.Error("del left a source behind")
	}
}

func TestForgetAmbiguousAndErrors(t *testing.T) {
	dir := t.TempDir()
	a := writeLib(t, filepath.Join(dir, "a"), "same.rpn", `1 'x sto`)
	b := writeLib(t, filepath.Join(dir, "b"), "same.rpn", `2 'y sto`)
	vm := newTestVM(t)
	if err := vm.Run(`"` + a + `" import "` + b + `" import`); err != nil {
		t.Fatal(err)
	}
	if err := vm.Run(`"same.rpn" forget`); err == nil {
		t.Error("expected an ambiguity error")
	}
	if err := vm.Run(`"` + b + `" forget`); err != nil {
		t.Error(err)
	}
	if _, ok := vm.Env["y"]; ok {
		t.Error("y was not forgotten")
	}
	if _, ok := vm.Env["x"]; !ok {
		t.Error("x should be untouched")
	}
	if err := vm.Run(`1 forget`); err == nil {
		t.Error("expected a type error")
	}
}

func TestImports(t *testing.T) {
	dir := t.TempDir()
	lib := writeLib(t, dir, "lib.rpn", `1 'a sto 2 'b sto`)
	vm := newTestVM(t)
	if err := vm.Run(`imports "` + lib + `" import imports "lib.rpn" forget imports`); err != nil {
		t.Fatal(err)
	}
	if len(vm.Sources) != 0 {
		t.Fatal(vm.Sources)
	}
}

func TestHelpShowsSource(t *testing.T) {
	dir := t.TempDir()
	lib := writeLib(t, dir, "mylib.rpn", `{ dup * } 'sq sto 'sq "( x -- x^2 )" doc`)
	vm := newTestVM(t)
	if err := vm.Run(`"` + lib + `" import { 1 } 'mine sto`); err != nil {
		t.Fatal(err)
	}
	src := shortPath(lib)

	out := captureOutput(t, func() { _ = vm.Run(`'sq help`) })
	for _, want := range []string{"sq  (user code)", "( x -- x^2 )", "Source: " + src, "Definition: { dup * }"} {
		if !strings.Contains(out, want) {
			t.Errorf("help for an imported word lacks %q:\n%s", want, out)
		}
	}
	out = captureOutput(t, func() { _ = vm.Run(`'mine help`) })
	if strings.Contains(out, "Source:") {
		t.Errorf("a word typed by hand has no source:\n%s", out)
	}

	out = captureOutput(t, func() { _ = vm.Run(`help`) })
	hand := strings.Index(out, "[User Definitions]")
	from := strings.Index(out, "[From "+src+"]")
	mine, sq := strings.Index(out, "  mine "), strings.Index(out, "  sq ")
	if hand < 0 || from < hand || mine < hand || mine > from || sq < from {
		t.Errorf("user words are not grouped by source:\n%s", out[hand:])
	}

	out = captureOutput(t, func() { _ = vm.Run(`'sq see`) })
	if !strings.Contains(out, "# from "+src+"\n") {
		t.Errorf("see does not name the source:\n%s", out)
	}
	_ = vm.Run(`{ 5 } 'sq sto`) // redefined by hand: no longer from the file
	if out := captureOutput(t, func() { _ = vm.Run(`'sq help`) }); strings.Contains(out, "Source:") {
		t.Error("a redefined word must not keep its source")
	}
}

func TestImportMessage(t *testing.T) {
	dir := t.TempDir()
	inner := writeLib(t, dir, "inner.rpn", `1 'a sto`)
	outer := writeLib(t, dir, "outer.rpn", `"`+inner+`" import 2 'b sto 3 'c sto`)
	empty := writeLib(t, dir, "empty.rpn", `# nothing here`)
	vm := newTestVM(t)

	out := captureOutput(t, func() {
		if err := vm.Run(`"` + outer + `" import`); err != nil {
			t.Error(err)
		}
	})
	if want := "Imported 2 definitions from " + shortPath(outer) + "\n"; out != want {
		t.Errorf("got %q, want exactly %q (the nested import must stay quiet)", out, want)
	}
	out = captureOutput(t, func() { _ = vm.Run(`"` + inner + `" import "` + empty + `" import`) })
	if !strings.Contains(out, "Imported 1 definition from ") || !strings.Contains(out, "Imported 0 definitions from ") {
		t.Errorf("singular and zero: %q", out)
	}
	if out := captureOutput(t, func() { _ = vm.Run(`"` + outer + `" forget`) }); !strings.HasPrefix(out, "Forgot 2 definitions from "+shortPath(outer)) {
		t.Errorf("forget: %q", out)
	}
	// A failing import says nothing but the error.
	bad := writeLib(t, dir, "bad.rpn", `1 'x sto nonsense`)
	if out := captureOutput(t, func() {
		if vm.Run(`"`+bad+`" import`) == nil {
			t.Error("expected an error")
		}
	}); out != "" {
		t.Errorf("a failed import printed %q", out)
	}
}
