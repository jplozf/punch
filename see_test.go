package main

import (
	"reflect"
	"strings"
	"testing"
)

// canon flattens tokens so that layout differences don't matter.
func canon(tokens []string) []string {
	out := make([]string, len(tokens))
	for i, t := range tokens {
		out[i] = flat(t)
	}
	return out
}

func TestLayoutRoundTrip(t *testing.T) {
	src := `dup 2 < over 1 mod 0 != or { drop false } { 2 { over over dup * >= { over over mod 0 != } { false } ifelse } { 1 + } while dup * < } ifelse "a { b" [ "new moon" "waxing crescent" "first quarter" "waxing gibbous" "full moon" ] {:} 'x sto`
	tokens, err := Tokenize(src)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(layout(tokens, 0), "\n")
	again, err := Tokenize(text)
	if err != nil {
		t.Fatalf("%v in:\n%s", err, text)
	}
	if !reflect.DeepEqual(canon(tokens), canon(again)) {
		t.Errorf("layout changed the code:\n%s", text)
	}
	for _, line := range strings.Split(text, "\n") {
		if len(line) > seeWidth+20 {
			t.Errorf("line too long: %q", line)
		}
	}
}

func TestLayoutShape(t *testing.T) {
	tokens, _ := Tokenize(`over over < { swap } if drop`)
	if got, want := strings.Join(layout(tokens, 2), "\n"), "  over over <\n  { swap } if\n  drop"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSee(t *testing.T) {
	vm := newTestVM(t)
	if err := vm.Run(`'x see`); err == nil {
		t.Error("expected an error for an undefined word")
	}
	if err := vm.Run(`{ 1 } 'one sto 'one see 'dup see`); err != nil {
		t.Error(err)
	}
}
