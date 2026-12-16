package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestVM(t *testing.T) *VM {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	vm, err := NewVM(true)
	if err != nil {
		t.Fatal(err)
	}
	return vm
}

// inline renders the whole stack on one line for compact assertions.
func inline(vm *VM) string {
	s := "stack: [ "
	for _, v := range vm.Stack {
		s += v.String() + " "
	}
	return s + "]"
}

func TestPrompt(t *testing.T) {
	vm := newTestVM(t)
	for _, step := range []struct{ in, want string }{
		{``, "[00000]                       ⯈ "},
		{`1.25`, "[00001]              1.250000 ⯈ "},
		{`355`, "[00002]            355.000000 ⯈ "},
		{`113 /`, "[00002]              3.141593 ⯈ "},
		{`"hi"`, `[00003]                  "hi" ⯈ `},
	} {
		if err := vm.Run(step.in); err != nil {
			t.Fatal(err)
		}
		if got := vm.prompt(false); got != step.want {
			t.Errorf("%q: got %q, want %q", step.in, got, step.want)
		}
	}
}

func TestErrorLine(t *testing.T) {
	for in, want := range map[string]string{
		`dummy`:            "[E0001] Unrecognized command",
		`{ dummy } exec`:   "[E0001] Unrecognized command",
		`+`:                "[E0002] Stack underflow",
		`"a" 1 +`:          "[E0003] ",
		`1 0 /`:            "[E0004] Division by zero",
		`'x rcl`:           "[E0005] ",
		`]`:                "[E0006] ",
		`"no-file" import`: "[E0007] ",
		`{ f } 'f sto f`:   "[E0008] ",
	} {
		err := newTestVM(t).Run(in)
		if err == nil {
			t.Error(in, "expected an error")
		} else if got := errorLine(err, in, false); !strings.HasPrefix(got, want) {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestRun(t *testing.T) {
	cases := []struct{ in, want string }{
		{`1 2 +`, `stack: [ 3 ]`},
		{`1 atan 4 * pi ==`, `stack: [ true ]`},
		{`1 1 atan2 1 atan ==`, `stack: [ true ]`},
		{`1000 log 8 log2 1 exp ln`, `stack: [ 3 3 1 ]`},
		{`{ 7 } 'tan sto tan`, `stack: [ 7 ]`},
		{`"  Hi " trim upper`, `stack: [ "HI" ]`},
		{`"a,b,c" "," split "-" join`, `stack: [ "a-b-c" ]`},
		{`"héllo" "l" find`, `stack: [ 2 ]`},
		{`"héllo" 1 -1 substr reverse`, `stack: [ "llé" ]`},
		{`"ab" 3 repeat "ab" "a" "x" replace`, `stack: [ "ababab" "xb" ]`},
		{`"42" >num 1 + >str`, `stack: [ "43" ]`},
		{`version`, `stack: [ "` + version() + `" ]`},
		{`pi`, `stack: [ 3.141592653589793 ]`},
		{`3 'pi sto pi`, `stack: [ 3 ]`},
		{`[ 1 2 3 ] 0 { + } reduce`, `stack: [ 6 ]`},
		{`"a\\" len`, `stack: [ 2 ]`},
		{"\"a\nb\"", `stack: [ "a\nb" ]`},
		{`"x"dup`, `stack: [ "x" "x" ]`},
		{`42 "%v is 100%" format`, `stack: [ "42 is 100%" ]`},
		{`1 "%%v %v" format`, `stack: [ "%v 1" ]`},
		{`{:} len`, `stack: [ 0 ]`},
		{`{ 1 } 'f sto 'f rcl`, `stack: [ { 1 } ]`},
		{`"data" help`, `stack: [ "data" ]`},
	}
	for _, c := range cases {
		vm := newTestVM(t)
		if err := vm.Run(c.in); err != nil {
			t.Errorf("%q: %v", c.in, err)
		} else if got := inline(vm); got != c.want {
			t.Errorf("%q: got %s, want %s", c.in, got, c.want)
		}
	}
}

func TestErrorsRollBack(t *testing.T) {
	for _, in := range []string{
		`+ +`, `1 upper`, `"a" 0 5 substr`, `"a" -1 repeat`, `"x" >num`, `2 asin`, `0 ln`, `-1 log`, `drop drop drop`, `0 /`, `0 mod`, `-1 sqrt`, `5 'dup sto`, `5 'nan sto`,
		`{ f } 'f sto f`, `0 1e12 range`, `1.5 { } times`, `9 'x sto nope`,
	} {
		vm := newTestVM(t)
		if err := vm.Run(`1 2`); err != nil {
			t.Fatal(err)
		}
		if err := vm.Run(in); err == nil {
			t.Errorf("%q: expected an error", in)
		}
		if got := inline(vm); got != `stack: [ 1 2 ]` || len(vm.Env) != 0 {
			t.Errorf("%q: not rolled back: %s %v", in, got, vm.Env)
		}
	}
}

func TestUndoAndInterrupt(t *testing.T) {
	vm := newTestVM(t)
	_ = vm.Run(`1`)
	_ = vm.Run(`2 +`)
	if err := vm.Undo(); err != nil || inline(vm) != `stack: [ 1 ]` {
		t.Fatal(err, inline(vm))
	}
	vm.interrupted.Store(true)
	if err := vm.Run(`1000000000 { } times`); err != errInterrupted {
		t.Fatal(err)
	}
}

func TestPersistence(t *testing.T) {
	vm := newTestVM(t)
	vm.Push(Value{Kind: KindNumber, Num: math.Inf(1)})
	vm.Push(Value{Kind: KindArray, Items: []Value{{Kind: KindNumber, Num: math.NaN()}}})
	if err := vm.SaveState(); err != nil {
		t.Fatal(err)
	}
	again, _ := NewVM(true)
	if got := inline(again); got != `stack: [ +Inf [ NaN ] ]` {
		t.Fatal(got)
	}

	os.WriteFile(vm.StateFile, []byte("{bad"), 0600)
	_, _ = NewVM(true)
	if m, _ := filepath.Glob(vm.StateFile + ".corrupt-*"); len(m) != 1 {
		t.Fatal("corrupt state was not backed up")
	}
}

func TestFlattenForHistory(t *testing.T) {
	got := flattenForHistory("{ 1 # one\n \"a    #b\" }")
	if want := "{ 1   \"a    #b\" }"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
