package main

import (
	"os"
	"path/filepath"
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
