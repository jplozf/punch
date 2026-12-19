package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fileVM(t *testing.T) (*VM, string) {
	t.Helper()
	vm := newTestVM(t)
	t.Cleanup(vm.CloseFiles)
	return vm, t.TempDir()
}

func mustRun(t *testing.T, vm *VM, code string) {
	t.Helper()
	if err := vm.Run(code); err != nil {
		t.Fatalf("%s: %v", code, err)
	}
}

func TestParseFileMode(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "read text",
		"read":              "read text",
		"write":             "write text",
		"Write, Binary":     "write binary",
		"append":            "append text",
		"create+binary":     "create binary",
		"update":            "update text",
		"read write":        "read write text",
		"read append  text": "read append text",
	} {
		m, err := parseFileMode(in)
		if err != nil || m.String() != want {
			t.Errorf("%q: got %q, %v; want %q", in, m, err, want)
		}
	}
	for _, bad := range []string{"w", "write append", "create update", "text binary", "read, banana"} {
		if _, err := parseFileMode(bad); err == nil || errorCode(err) != 4 {
			t.Errorf("%q: got %v (E%04d), want E0004", bad, err, errorCode(err))
		}
	}
}

func TestTextFiles(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "a.txt")

	// Write text, with accents and a line end that fwriteln adds.
	mustRun(t, vm, `"`+path+`" "write" fopen 'f sto  f "Héllo, " fwrite  f "wörld" fwriteln  f "second line" fwriteln  f fclose`)
	if data, _ := os.ReadFile(path); string(data) != "Héllo, wörld\nsecond line\n" {
		t.Fatalf("file contains %q", data)
	}

	// Read it back in pieces: n counts characters, not bytes.
	mustRun(t, vm, `clear "`+path+`" "read" fopen 'f sto  f 2 fread  f 3 fread  f ftell  f feof? `)
	if got := inline(vm); got != `stack: [ "Hé" "llo" 6 false ]` {
		t.Errorf("fread: %s", got)
	}
	mustRun(t, vm, `clear f freadln f freadln f feof?`)
	if got := inline(vm); got != `stack: [ ", wörld" "second line" true ]` {
		t.Errorf("freadln: %s", got)
	}
	if err := vm.Run(`f freadln`); err == nil || errorCode(err) != 7 {
		t.Errorf("freadln at the end: %v", err)
	}
	mustRun(t, vm, `clear f 100 fread f -1 fread`)
	if inline(vm) != `stack: [ "" "" ]` {
		t.Errorf("fread at the end: %s", inline(vm))
	}

	// Rewind and read everything; the loop idiom with feof?.
	mustRun(t, vm, `clear f 0 fseek f -1 fread f fsize`)
	if inline(vm) != `stack: [ "Héllo, wörld\nsecond line\n" 27 ]` {
		t.Errorf("read all: %s", inline(vm))
	}
	mustRun(t, vm, `clear f 0 fseek 0 'n sto
	      { f feof? not } { f freadln drop n 1 + 'n sto } while  n`)
	if inline(vm) != `stack: [ 2 ]` {
		t.Errorf("loop: %s", inline(vm))
	}
	mustRun(t, vm, `f fclose`)
}

func TestLineEndsAndLastLine(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "crlf.txt")
	os.WriteFile(path, []byte("one\r\ntwo\n\nlast without end"), 0o644)
	mustRun(t, vm, `"`+path+`" "read" fopen 'f sto  f freadln f freadln f freadln f freadln f feof?`)
	if got := inline(vm); got != `stack: [ "one" "two" "" "last without end" true ]` {
		t.Errorf("got %s", got)
	}
}

func TestBinaryFiles(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "all.bin")
	// Every byte value survives a write.
	mustRun(t, vm, `"`+path+`" "write binary" fopen 'f sto  0 256 range 'bytes sto  f bytes fwrite  f fclose`)
	data, _ := os.ReadFile(path)
	if len(data) != 256 || data[0] != 0 || data[255] != 255 || data[200] != 200 {
		t.Fatalf("file has %d bytes", len(data))
	}
}

func TestBinaryReadBack(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "all.bin")
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	os.WriteFile(path, all, 0o644)

	mustRun(t, vm, `"`+path+`" "read binary" fopen 'g sto  g 3 fread  g 250 fseek  g -1 fread  g 5 fread  g feof?`)
	if got := inline(vm); got != `stack: [ [ 0 1 2 ] [ 250 251 252 253 254 255 ] [  ] true ]` {
		t.Errorf("got %s", got)
	}
	// Text words refuse a binary file, and bytes are checked on the way out.
	for _, bad := range []string{`g freadln`} {
		if err := vm.Run(bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
	out := filepath.Join(dir, "out.bin")
	mustRun(t, vm, `clear "`+out+`" "write binary" fopen 'w sto  w [ 72 105 ] fwrite  w "é" fwrite`)
	if data, _ := os.ReadFile(out); !bytes.Equal(data, []byte("Hié")) {
		t.Errorf("binary write: %q", data)
	}
	for _, bad := range []string{`w [ 256 ] fwrite`, `w [ 1.5 ] fwrite`, `w [ "a" ] fwrite`, `w [ -1 ] fwrite`, `w 65 fwrite`} {
		if err := vm.Run(bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
	// A text handle takes strings only.
	mustRun(t, vm, `clear "`+filepath.Join(dir, "t.txt")+`" "write" fopen 'x sto`)
	if err := vm.Run(`x [ 65 ] fwrite`); err == nil || !strings.Contains(err.Error(), "text file takes a string") {
		t.Errorf("array into a text file: %v", err)
	}
}

func TestOpenModes(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "m.txt")
	read := func() string { d, _ := os.ReadFile(path); return string(d) }

	mustRun(t, vm, `"`+path+`" "create" fopen 'f sto  f "one\n" fwrite  f fclose`)
	if read() != "one\n" {
		t.Fatalf("create: %q", read())
	}
	// create refuses an existing file; write truncates it; append adds to it.
	if err := vm.Run(`"` + path + `" "create" fopen`); err == nil || errorCode(err) != 7 {
		t.Errorf("create on an existing file: %v", err)
	}
	mustRun(t, vm, `"`+path+`" "append" fopen 'f sto  f "two\n" fwrite  f fclose`)
	if read() != "one\ntwo\n" {
		t.Fatalf("append: %q", read())
	}
	// update changes a file in place, without truncating it.
	mustRun(t, vm, `"`+path+`" "update" fopen 'f sto  f 4 fseek  f "TWO" fwrite  f 0 fseek  f -1 fread  f fclose`)
	if read() != "one\nTWO\n" || vm.Stack[len(vm.Stack)-1].Str != "one\nTWO\n" {
		t.Errorf("update: file %q, read %s", read(), inline(vm))
	}
	// Reading ahead and then writing lands at the right place.
	mustRun(t, vm, `"`+path+`" "update" fopen 'f sto  f 1 fread drop  f "X" fwrite  f ftell  f fclose`)
	if read() != "oXe\nTWO\n" || vm.Stack[len(vm.Stack)-1].Num != 2 {
		t.Errorf("write after read: file %q, position %s", read(), inline(vm))
	}
	mustRun(t, vm, `"`+path+`" "write" fopen 'f sto  f fclose`)
	if read() != "" {
		t.Errorf("write did not truncate: %q", read())
	}
	// read write: both, starting empty (it truncates, like write).
	mustRun(t, vm, `"`+path+`" "read write" fopen 'f sto  f "abc" fwrite  f 0 fseek  f 3 fread  f fclose`)
	if vm.Stack[len(vm.Stack)-1].Str != "abc" {
		t.Errorf("read write: %s", inline(vm))
	}
	mustRun(t, vm, `"`+path+`" "read append" fopen 'f sto  f "def" fwrite  f 0 fseek  f -1 fread  f fclose`)
	if vm.Stack[len(vm.Stack)-1].Str != "abcdef" {
		t.Errorf("read append: %s", inline(vm))
	}
}

func TestFileErrors(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "e.txt")
	os.WriteFile(path, []byte("data"), 0o644)
	mustRun(t, vm, `"`+path+`" "read" fopen 'r sto  "`+filepath.Join(dir, "w.txt")+`" "write" fopen 'w sto`)

	for in, code := range map[string]int{
		`"` + dir + `/missing" "read" fopen`: 7,
		`"` + dir + `" "read" fopen`:         7, // a directory
		`"` + path + `" "banana" fopen`:      4,
		`r "x" fwrite`:                       7, // opened for reading
		`w 1 fread`:                          7, // opened for writing
		`w feof?`:                            7,
		`99 fclose`:                          7,
		`1.5 fclose`:                         7,
		`r -2 fread`:                         4,
		`r 1.5 fread`:                        4,
		`r -1 fseek`:                         4,
		`"x" fclose`:                         3,
		`r freadln drop r freadln`:           7,
	} {
		if err := vm.Run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
	// A closed handle is no longer valid, and numbers are never reused.
	mustRun(t, vm, `clear r fclose`)
	if err := vm.Run(`r fclose`); err == nil || errorCode(err) != 7 {
		t.Errorf("closing twice: %v", err)
	}
	mustRun(t, vm, `clear "`+path+`" "read" fopen`)
	if vm.Stack[0].Num <= 2 {
		t.Errorf("a new handle reused a number: %s", inline(vm))
	}
}

func TestHandlesAndLimits(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "h.txt")
	os.WriteFile(path, []byte("hello"), 0o644)
	if out := captureOutput(t, func() { _ = vm.Run(`handles`) }); !strings.Contains(out, "(no open files)") {
		t.Errorf("handles with nothing open: %q", out)
	}
	mustRun(t, vm, `"`+path+`" "read" fopen 'a sto  "`+path+`" "update binary" fopen 'b sto  a 2 fread drop`)
	out := captureOutput(t, func() { _ = vm.Run(`handles`) })
	for _, want := range []string{"read text", "update binary", filepath.Base(path), "(at byte 2)", "(at byte 0)"} {
		if !strings.Contains(out, want) {
			t.Errorf("handles lacks %q:\n%s", want, out)
		}
	}
	vm.CloseFiles()
	if len(vm.files) != 0 {
		t.Error("CloseFiles left files open")
	}

	// The number of open files is limited, and a failed line closes nothing.
	for i := 0; i < maxOpenFiles; i++ {
		if err := vm.Run(`"` + path + `" "read" fopen drop`); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	if err := vm.Run(`"` + path + `" "read" fopen`); err == nil || errorCode(err) != 8 {
		t.Errorf("too many files: %v", err)
	}
	// Files persist across a line that fails: handles are not part of the rolled-back state.
	if len(vm.files) != maxOpenFiles {
		t.Errorf("%d files open", len(vm.files))
	}
}

func TestReadLimits(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "big.bin")
	os.WriteFile(path, make([]byte, maxBinaryRead+10), 0o644)
	mustRun(t, vm, `"`+path+`" "read binary" fopen 'f sto`)
	if err := vm.Run(`f -1 fread`); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("binary read of everything: %v", err)
	}
	mustRun(t, vm, `clear f 0 fseek f 1000 fread len`)
	if inline(vm) != "stack: [ 1000 ]" {
		t.Error(inline(vm))
	}
	if err := vm.Run(`f 2000000 fread`); err == nil {
		t.Error("expected a limit on one binary read")
	}
	// The same file is fine as text, where the limit is far higher.
	mustRun(t, vm, `clear "`+path+`" "read" fopen 'g sto  g -1 fread len`)
	if inline(vm) != "stack: [ 1048586 ]" {
		t.Error(inline(vm))
	}
}

func TestInvalidUTF8InText(t *testing.T) {
	vm, dir := fileVM(t)
	path := filepath.Join(dir, "bad.txt")
	os.WriteFile(path, []byte("a\xffb\nc\xfe\n"), 0o644)
	mustRun(t, vm, `"`+path+`" "read" fopen 'f sto  f 3 fread f freadln  f freadln`)
	if got := inline(vm); got != "stack: [ \"a\uFFFDb\" \"\" \"c\uFFFD\" ]" {
		t.Errorf("invalid bytes in text should become U+FFFD: %s", got)
	}
}