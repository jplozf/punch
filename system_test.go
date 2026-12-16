package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// inTempDir runs the test with a fresh working directory.
func inTempDir(t *testing.T) string {
	t.Helper()
	old, _ := os.Getwd()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
	return dir
}

func TestFileWords(t *testing.T) {
	dir := inTempDir(t)
	vm := newTestVM(t)
	run := func(code string) {
		t.Helper()
		if err := vm.Run(code); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
	run(`pwd`)
	if vm.Stack[0].Str != dir {
		t.Fatalf("pwd = %q, want %q", vm.Stack[0].Str, dir)
	}
	run(`clear "a/b/c" mkdir "a/b/c" mkdir`) // existing directory: no error
	os.WriteFile("a/file.txt", []byte("x"), 0o644)
	run(`clear "a" ls`)
	if got := inline(vm); got != `stack: [ [ "b/" "file.txt" ] ]` {
		t.Fatal(got)
	}
	run(`clear "a" cd pwd "b/c" cd pwd dir`)
	if !strings.HasSuffix(vm.Stack[0].Str, "/a") || !strings.HasSuffix(vm.Stack[1].Str, "/a/b/c") {
		t.Fatal(inline(vm))
	}
	run(`clear "~" cd pwd`)
	if home, _ := os.UserHomeDir(); vm.Stack[0].Str != home {
		t.Fatal("~ was not expanded:", vm.Stack[0].Str)
	}

	os.Chdir(dir)
	for _, bad := range []string{
		`"a" rm`,             // a directory
		`"a/file.txt" rmdir`, // not a directory
		`"a" rmdir`,          // not empty
		`"nope" rm`,          // missing
		`"nope" cd`,          // missing
		`1 rm`,               // wrong type
	} {
		if vm.Run(bad) == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
	run(`"a/file.txt" rm "a/b/c" rmdir "a/b" rmdir`)
	if _, err := os.Stat("a/file.txt"); err == nil {
		t.Error("rm did not delete the file")
	}
	if entries, _ := os.ReadDir("a"); len(entries) != 0 {
		t.Error("rmdir did not delete the directories")
	}
	if vm.Run(`"missing" rmdir`) == nil || errorCode(vm.Run(`"a" rm`)) != 7 {
		t.Error("file errors should be E0007")
	}
}

func TestJSON(t *testing.T) {
	inTempDir(t)
	vm := newTestVM(t)
	run := func(code string) {
		t.Helper()
		if err := vm.Run(code); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
	run(`{:} "n" 1.5 dset "list" [ 1 "two" true [ ] ] dset "s" "é\"" dset 'd sto
	     d "out.json" write-json
	     "out.json" read-json d ==`)
	if inline(vm) != "stack: [ true ]" {
		t.Fatal(inline(vm))
	}
	data, _ := os.ReadFile("out.json")
	if !strings.Contains(string(data), "\n  \"list\": [") || !strings.HasSuffix(string(data), "}\n") {
		t.Errorf("unexpected file layout:\n%s", data)
	}
	run(`clear "[1,2.5,\"a\"]" json> >json`)
	if inline(vm) != `stack: [ "[1,2.5,\"a\"]" ]` {
		t.Fatal(inline(vm))
	}
	run(`clear "{\"big\": 12345678901234567890}" json> "big" dget`)
	if vm.Stack[0].Num != 12345678901234567890 {
		t.Fatal(inline(vm))
	}

	os.WriteFile("bad.json", []byte(`{"a": 1,}`), 0o644)
	os.WriteFile("null.json", []byte(`[1, null]`), 0o644)
	os.WriteFile("two.json", []byte(`1 2`), 0o644)
	for in, code := range map[string]int{
		`"bad.json" read-json`:      6,
		`"null.json" read-json`:     6,
		`"two.json" read-json`:      6,
		`"nothing.json" read-json`:  7,
		`{ 1 } "b.json" write-json`: 3,
		`1 0 / drop`:                4,
	} {
		err := vm.Run(in)
		if err == nil || errorCode(err) != code {
			t.Errorf("%s: got error %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
	if err := vm.Run(`1e308 10 * "x.json" write-json`); err == nil {
		t.Error("expected an error for Inf")
	}
	if _, err := os.Stat("x.json"); err == nil {
		t.Error("a failed write-json must not create the file")
	}
}

func TestEdit(t *testing.T) {
	dir := inTempDir(t)
	script := filepath.Join(dir, "ed.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho edited >> \"$1\"\n"), 0o755)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", script)
	vm := newTestVM(t)
	if err := vm.Run(`"note.txt" edit`); err != nil {
		t.Fatal(err)
	}
	vm.interrupted.Store(true) // Ctrl+C pressed inside the editor must not leak out
	if err := vm.Edit("note.txt"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile("note.txt"); string(data) != "edited\nedited\n" {
		t.Errorf("file contains %q", data)
	}
	if vm.interrupted.Load() {
		t.Error("the interrupt flag was not cleared")
	}
	t.Setenv("EDITOR", "false")
	if err := vm.Run(`"note.txt" edit`); err == nil || errorCode(err) != 7 {
		t.Errorf("failing editor: %v", err)
	}
}
