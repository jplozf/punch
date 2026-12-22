package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeTTY replaces the keyboard, the screen and the terminal of the TUI words.
type fakeTTY struct {
	keys     []byte
	pos      int
	timeouts []time.Duration // the wait asked for by each byte read
	screen   strings.Builder
	rawOn    int // how many times the terminal was put in key-by-key mode
	rawOff   int
	fail     error
}

func newFakeTTY(t *testing.T, keys string) *fakeTTY {
	t.Helper()
	f := &fakeTTY{keys: []byte(keys)}
	oldOut, oldTerm, oldAvail, oldByte, oldCbreak, oldSize, oldScreen, oldColor := stdoutIsTerminal, stdinIsTerminal, ttyAvailable, ttyByte, ttyCbreak, ttySize, screenOut, colorEnabled
	t.Cleanup(func() {
		stdoutIsTerminal, stdinIsTerminal, ttyAvailable, ttyByte, ttyCbreak, ttySize, screenOut, colorEnabled = oldOut, oldTerm, oldAvail, oldByte, oldCbreak, oldSize, oldScreen, oldColor
	})
	stdoutIsTerminal = func() bool { return true }
	stdinIsTerminal = func() bool { return true }
	ttyAvailable = func() bool { return true }
	colorEnabled = func() bool { return true }
	ttySize = func() (int, int, error) { return 24, 80, nil }
	screenOut = func(s string) { f.screen.WriteString(s) }
	ttyCbreak = func() (func(), error) {
		f.rawOn++
		return func() { f.rawOff++ }, nil
	}
	ttyByte = func(timeout time.Duration, interrupted func() bool) (byte, bool, error) {
		f.timeouts = append(f.timeouts, timeout)
		if f.fail != nil {
			return 0, false, f.fail
		}
		if f.pos < len(f.keys) {
			f.pos++
			return f.keys[f.pos-1], true, nil
		}
		if timeout < 0 {
			return 0, false, errNoInput // waiting for ever would hang the test
		}
		return 0, false, nil
	}
	return f
}

const (
	kUp, kDown, kRight, kLeft = "\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D"
	kHome, kEnd, kPgUp, kPgDn = "\x1b[H", "\x1b[F", "\x1b[5~", "\x1b[6~"
)

func TestColors(t *testing.T) {
	for spec, want := range map[string]attr{
		"W/N": {7, 0, false, false}, "W+/B": {7, 4, true, false}, "N/W": {0, 7, false, false}, "gr+/bg": {3, 6, true, false},
		"R/RB*": {1, 5, false, true}, "W": {7, 0, false, false}, "B+/": {4, 0, true, false}, " w+ / b ": {7, 4, true, false}, "W*/B": {7, 4, false, false},
	} {
		got, err := parseAttr(spec)
		if err != nil || got != want {
			t.Errorf("%q: got %+v, %v; want %+v", spec, got, err, want)
		}
	}
	for _, bad := range []string{"", "Q/B", "W/Q", "W/B/R", "+/B", "WW"} {
		if _, err := parseAttr(bad); err == nil || errorCode(err) != 4 {
			t.Errorf("%q: got %v (E%04d), want E0004", bad, err, errorCode(err))
		}
	}
	for spec, want := range map[string]string{"W+/B": "\033[0;97;44m", "N/W": "\033[0;30;47m", "GR/N": "\033[0;33;40m", "R/RB*": "\033[0;31;105m"} {
		a, _ := parseAttr(spec)
		if a.sgr() != want {
			t.Errorf("%s: sgr %q, want %q", spec, a.sgr(), want)
		}
	}
}

func TestSetColor(t *testing.T) {
	vm := newTestVM(t)
	run := func(code string) string {
		t.Helper()
		vm.Run("clear")
		if err := vm.Run(code); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		return inline(vm)
	}
	if got := run(`"" setcolor`); got != `stack: [ "W/N,N/W,N,N,N/W" ]` {
		t.Errorf("default colors: %s", got)
	}
	// Clipper's own example: empty fields stay as they are, and the old setting comes back.
	if got := run(`"W+/B,N/W,,,W+/B" setcolor "" setcolor`); got != `stack: [ "W/N,N/W,N,N,N/W" "W+/B,N/W,N,N,W+/B" ]` {
		t.Errorf("after setting: %s", got)
	}
	if got := run(`",G+/N" setcolor drop "r/w" setcolor drop "" setcolor`); got != `stack: [ "R/W,G+/N,N,N,W+/B" ]` {
		t.Errorf("partial settings: %s", got)
	}
	// What it gave back can be given again, to restore everything.
	run(`"W+/B,N/W,,,W+/B" setcolor 'old sto  "GR/R" setcolor drop  old setcolor drop`)
	if got := run(`"" setcolor`); got != `stack: [ "R/W,G+/N,N,N,W+/B" ]` { // the state before the first of the three calls
		t.Errorf("restored: %s", got)
	}
	for _, bad := range []string{`"W/Q" setcolor`, `"W/B,N/W,N,N,N/W,W/N" setcolor`, `"W+/B,X/Y" setcolor`, `5 setcolor`} {
		before := run(`"" setcolor`)
		if err := vm.Run(bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
		if after := run(`"" setcolor`); after != before {
			t.Errorf("%s changed the colors: %s -> %s", bad, before, after)
		}
	}
}

func TestSayBoxClear(t *testing.T) {
	f := newFakeTTY(t, "")
	vm := newTestVM(t)
	run := func(code string) error { return vm.Run(code) }

	f.screen.Reset()
	if err := run(`"W+/B" setcolor drop 1 2 "GESTION" say`); err != nil {
		t.Fatal(err)
	}
	if want := "\033[0;97;44m\033[2;3HGESTION\033[0m"; f.screen.String() != want {
		t.Errorf("say wrote %q, want %q", f.screen.String(), want)
	}
	// Control characters never reach the screen.
	f.screen.Reset()
	run("0 0 \"a\\x1b[31mb\\nc\" say")
	if strings.ContainsAny(strings.TrimPrefix(f.screen.String(), "\033[0;97;44m\033[1;1H"), "\n\x1b") && strings.Count(f.screen.String(), "\x1b") != 3 {
		t.Errorf("control characters were written: %q", f.screen.String())
	}
	f.screen.Reset()
	run(`scr-clear`)
	painted := "\033[0;97;44m\033[2J\033[?7l"
	for row := 1; row <= 24; row++ {
		painted += fmt.Sprintf("\033[%d;1H%s", row, strings.Repeat(" ", 80)) // every cell is painted
	}
	painted += "\033[?7h\033[H\033[0m"
	if f.screen.String() != painted {
		t.Errorf("scr-clear wrote %q, want %q", f.screen.String(), painted)
	}

	f.screen.Reset()
	if err := run(`1 1 3 5 box`); err != nil {
		t.Fatal(err)
	}
	want := "\033[0;97;44m\033[2;2H┌───┐\033[3;2H│   │\033[4;2H└───┘\033[0m"
	if f.screen.String() != want {
		t.Errorf("box wrote %q, want %q", f.screen.String(), want)
	}
	f.screen.Reset()
	run(`0 0 2 3 dbox`)
	if want := "\033[0;97;44m\033[1;1H╔══╗\033[2;1H║  ║\033[3;1H╚══╝\033[0m"; f.screen.String() != want {
		t.Errorf("dbox wrote %q, want %q", f.screen.String(), want)
	}

	// Corners are checked, and so are the sizes of the box.
	for in, code := range map[string]int{
		`24 0 "x" say`: 4, `0 80 "x" say`: 4, `-1 0 "x" say`: 4, `0 -1 "x" say`: 4, `1.5 0 "x" say`: 4, `"a" 0 "x" say`: 3,
		`3 3 3 9 box`: 4, `3 3 9 3 box`: 4, `5 5 2 9 box`: 4, `0 0 24 5 box`: 4, `0 0 5 80 dbox`: 4,
	} {
		f.screen.Reset()
		if err := run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
		if f.screen.Len() != 0 {
			t.Errorf("%s wrote %q before failing", in, f.screen.String())
		}
	}
	// The last row and column are fine.
	if err := run(`23 79 "x" say 0 0 23 79 box`); err != nil {
		t.Errorf("the corner of the screen: %v", err)
	}
	// Not on a terminal: nothing is written, nothing fails.
	stdoutIsTerminal = func() bool { return false }
	f.screen.Reset()
	if err := run(`scr-clear 1 1 "x" say 0 0 3 3 box`); err != nil || f.screen.Len() != 0 {
		t.Errorf("not on a terminal: %v, wrote %q", err, f.screen.String())
	}
	// maxrow and maxcol follow the terminal.
	stdoutIsTerminal = func() bool { return true }
	vm.Run("clear")
	run(`maxrow maxcol`)
	if inline(vm) != "stack: [ 23 79 ]" {
		t.Errorf("maxrow maxcol: %s", inline(vm))
	}
	ttySize = func() (int, int, error) { return 0, 0, errors.New("no terminal") }
	vm.Run("clear")
	run(`maxrow maxcol`)
	if inline(vm) != "stack: [ 24 79 ]" {
		t.Errorf("maxrow maxcol without a terminal: %s", inline(vm))
	}
}

func TestDecodeKey(t *testing.T) {
	for in, want := range map[string]int{
		"a": 'a', "Z": 'Z', " ": ' ', "\r": keyEnter, "\n": keyEnter, "\t": keyTab, "\x7f": keyBackspace, "\x08": keyBackspace, "\x01": 1, "\x1a": 26,
		"\x1b": keyEsc, "\x1b[A": keyUp, "\x1b[B": keyDown, "\x1b[C": keyRight, "\x1b[D": keyLeft, "\x1bOA": keyUp, "\x1bOD": keyLeft,
		"\x1b[H": keyHome, "\x1b[F": keyEnd, "\x1b[1~": keyHome, "\x1b[4~": keyEnd, "\x1b[7~": keyHome, "\x1b[8~": keyEnd,
		"\x1b[5~": keyPgUp, "\x1b[6~": keyPgDn, "\x1b[2~": keyIns, "\x1b[3~": keyDel, "\x1b[Z": keyShTab,
		"\x1bOP": 28, "\x1bOQ": -1, "\x1bOR": -2, "\x1bOS": -3, "\x1b[11~": 28, "\x1b[12~": -1, "\x1b[15~": -4, "\x1b[17~": -5, "\x1b[21~": -9,
		"\x1b[23~": -40, "\x1b[24~": -41, "\x1b[1;5A": keyUp, "\x1b[3;2~": keyDel, // a modifier is ignored
		"é": 'é', "€": '€', "😀": 0x1F600,
		"\x1b[99~": 0, "\x1b[": 0, "\x1bx": keyEsc,
	} {
		rest := []byte(in)[1:]
		next := func(time.Duration) (byte, bool) {
			if len(rest) == 0 {
				return 0, false
			}
			b := rest[0]
			rest = rest[1:]
			return b, true
		}
		if got := decodeKey(in[0], next); got != want {
			t.Errorf("%q: got %d, want %d", in, got, want)
		}
		if len(rest) != 0 && in != "\x1bx" {
			t.Errorf("%q: %d bytes were left unread", in, len(rest))
		}
	}
}

func menuVM(t *testing.T, keys string) (*VM, *fakeTTY) {
	t.Helper()
	f := newFakeTTY(t, keys)
	vm := newTestVM(t)
	if err := vm.Run(`3 4 "Clients" "Consulter les clients" menu-item
	                  4 4 "Factures" "Saisie des factures" menu-item
	                  5 4 "Quitter" "Retour au systeme" menu-item`); err != nil {
		t.Fatal(err)
	}
	return vm, f
}

func TestMenuNavigation(t *testing.T) {
	for _, c := range []struct {
		name, keys string
		start      string
		want       string
	}{
		{"Enter at once", "\r", "1", "1"},
		{"down twice", kDown + kDown + "\r", "1", "3"},
		{"down wraps to the top", kDown + kDown + kDown + "\r", "1", "1"},
		{"up wraps to the bottom", kUp + "\r", "1", "3"},
		{"left and right work like up and down", kRight + kRight + kLeft + "\r", "1", "2"},
		{"home and end", kEnd + "\r", "1", "3"},
		{"end then home", kEnd + kHome + "\r", "1", "1"},
		{"page keys", kPgDn + "\r", "2", "3"},
		{"page up", kPgUp + "\r", "3", "1"},
		{"Esc leaves with 0", "\x1b", "1", "0"},
		{"Esc after moving", kDown + "\x1b", "1", "0"},
		{"starts at the given item", "\r", "2", "2"},
		{"starts at the given item, then moves", kDown + "\r", "2", "3"},
		{"a start beyond the end means the first", "\r", "99", "1"},
		{"a start of 0 means the first", "\r", "0", "1"},
		{"a negative start means the first", "\r", "-4", "1"},
		{"the first letter chooses at once", "f", "1", "2"},
		{"in capitals too", "Q", "1", "3"},
		{"a letter that matches nothing is ignored", "z" + kDown + "\r", "1", "2"},
		{"keys that mean nothing are ignored", "\x1b[99~\x1b[3~\t" + kDown + "\r", "1", "2"},
	} {
		vm, _ := menuVM(t, c.keys)
		vm.Run("clear")
		if err := vm.Run(c.start + " menu"); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := vm.Stack[0]; got.Int != mustInt(c.want) || !got.Integer {
			t.Errorf("%s: chose %s, want %s", c.name, got.String(), c.want)
		}
	}
}

func mustInt(s string) int64 { var n int64; fmt.Sscan(s, &n); return n }

func TestMenuLettersShared(t *testing.T) {
	// Two items begin with C. The letter moves on to the next of them without choosing; Enter chooses.
	for keys, want := range map[string]int64{"c\r": 3, "cc\r": 1, "ccc\r": 3, "c" + kDown + "\r": 4, "f": 2, "q": 4} {
		newFakeTTY(t, keys)
		vm := newTestVM(t)
		vm.Run(`0 0 "Clients" "" menu-item  1 0 "Factures" "" menu-item  2 0 "Comptes" "" menu-item  3 0 "Quitter" "" menu-item`)
		if err := vm.Run(`1 menu`); err != nil || vm.Stack[0].Int != want {
			t.Errorf("%q: got %v %v, want %d", keys, vm.Stack, err, want)
		}
	}
}

func TestMenuScreen(t *testing.T) {
	vm, f := menuVM(t, kDown+"\r")
	vm.Run(`"W+/B,N/W" setcolor drop`)
	f.screen.Reset()
	if err := vm.Run(`1 menu`); err != nil || vm.Stack[0].Int != 2 {
		t.Fatalf("got %v %v", vm.Stack, err)
	}
	out := f.screen.String()
	std, enh := "\033[0;97;44m", "\033[0;30;47m"
	for _, want := range []string{
		"\033[?25l",                                                                                        // the cursor is hidden
		std + "\033[4;5HClients\033[0m", std + "\033[5;5HFactures\033[0m", std + "\033[6;5HQuitter\033[0m", // all items, positions from 1
		enh + "\033[4;5HClients\033[0m",                       // the first is selected at the start
		std + "\033[24;1H\033[2KConsulter les clients\033[0m", // its message, on the last row
		enh + "\033[5;5HFactures\033[0m",                      // then the second is
		std + "\033[24;1H\033[2KSaisie des factures\033[0m",
		"\033[24;1H\033[2K\033[?25h\033[0m", // the message is wiped and the cursor comes back
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the screen lacks %q\nwhole output: %q", want, out)
		}
	}
	if strings.Index(out, enh+"\033[4;5HClients") > strings.Index(out, enh+"\033[5;5HFactures") {
		t.Error("the selection did not move in order")
	}
	if strings.Contains(out, "Retour au systeme") {
		t.Error("the message of an item that was never selected was shown")
	}
	// Choosing is done: the items are used up, and a new menu starts empty.
	if err := vm.Run(`1 menu`); err == nil || errorCode(err) != 4 || !strings.Contains(err.Error(), "empty") {
		t.Errorf("second menu: %v", err)
	}
	// Moving the message to another row.
	vm.Run(`3 4 "A" "message A" menu-item  22 message-row`)
	f.keys, f.pos = []byte("\r"), 0
	f.screen.Reset()
	vm.Run(`clear 1 menu`)
	if !strings.Contains(f.screen.String(), "\033[23;1H\033[2Kmessage A") {
		t.Errorf("message-row: %q", f.screen.String())
	}
	vm.Run(`-1 message-row 3 4 "A" "m" menu-item`)
	f.keys, f.pos = []byte("\r"), 0
	f.screen.Reset()
	vm.Run(`clear 1 menu`)
	if !strings.Contains(f.screen.String(), "\033[24;1H\033[2Km") {
		t.Errorf("message-row -1: %q", f.screen.String())
	}
}

func TestMenuWithoutColor(t *testing.T) {
	vm, f := menuVM(t, "\r")
	colorEnabled = func() bool { return false }
	f.screen.Reset()
	if err := vm.Run(`1 menu`); err != nil {
		t.Fatal(err)
	}
	out := f.screen.String()
	if strings.Contains(out, "\033[0;9") || strings.Contains(out, "\033[0;3") {
		t.Errorf("colors were used: %q", out)
	}
	if !strings.Contains(out, "\033[0;7m\033[4;5HClients") { // the selection is shown in inverse video
		t.Errorf("no inverse video for the selection: %q", out)
	}
}

func TestMenuProblems(t *testing.T) {
	// Items must be on the screen.
	newFakeTTY(t, "")
	vm := newTestVM(t)
	for _, bad := range []string{`24 0 "x" "" menu-item`, `0 80 "x" "" menu-item`, `-1 0 "x" "" menu-item`} {
		if err := vm.Run(bad); err == nil || errorCode(err) != 4 {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if err := vm.Run(`1 menu`); err == nil {
		t.Error("a menu with no item must fail")
	}

	// Ctrl+C, and the end of the input, leave the screen in order.
	for name, fail := range map[string]error{"interrupt": errInterrupted, "end of input": errNoInput} {
		vm, f := menuVM(t, "")
		f.fail = fail
		f.screen.Reset()
		if err := vm.Run(`1 menu`); !errors.Is(err, fail) {
			t.Errorf("%s: got %v", name, err)
		}
		if !strings.HasSuffix(f.screen.String(), "\033[2K\033[?25h\033[0m") {
			t.Errorf("%s: the cursor was not brought back: %q", name, f.screen.String())
		}
	}
	// Without a terminal there is nothing to choose with.
	vm, f := menuVM(t, "")
	ttyAvailable = func() bool { return false }
	if err := vm.Run(`1 menu`); err == nil || errorCode(err) != 7 {
		t.Errorf("no terminal: %v (E%04d)", err, errorCode(err))
	}
	if f.rawOn != 0 {
		t.Error("the terminal was changed although it is not one")
	}
	if err := vm.Run(`1 menu 1 menu`); err == nil {
		t.Error("expected an error")
	}
	if err := vm.Run(`"x" menu`); err == nil || errorCode(err) != 3 {
		t.Errorf("wrong type: %v", err)
	}
}

func TestInkey(t *testing.T) {
	f := newFakeTTY(t, "a"+kUp+"\r"+"é"+"\x1b")
	vm := newTestVM(t)
	if err := vm.Run(`0 inkey 0 inkey 0 inkey 0 inkey 0 inkey`); err != nil {
		t.Fatal(err)
	}
	if got := inline(vm); got != "stack: [ 97 5 13 233 27 ]" {
		t.Errorf("codes: %s", got)
	}
	if vm.Stack[0].Kind != KindNumber || !vm.Stack[0].Integer {
		t.Error("a key code is an integer")
	}
	// The waits: a negative number not at all, a positive number that many seconds, 0 for ever.
	vm.Run("clear")
	f.timeouts, f.keys, f.pos = nil, nil, 0
	if err := vm.Run(`-1 inkey 2.5 inkey`); err != nil || inline(vm) != "stack: [ 0 0 ]" {
		t.Errorf("no key gives 0: %v %s", err, inline(vm))
	}
	if f.timeouts[0] != 0 || f.timeouts[1] != 2500*time.Millisecond {
		t.Errorf("timeouts asked for: %v", f.timeouts)
	}
	f.timeouts = nil
	if err := vm.Run(`0 inkey`); !errors.Is(err, errNoInput) || f.timeouts[0] >= 0 { // the fake gives up instead of waiting for ever
		t.Errorf("0 inkey: %v, waited %v", err, f.timeouts)
	}
	// The terminal is put in key-by-key mode once, and back by rawOff.
	if f.rawOn != 1 || f.rawOff != 0 {
		t.Errorf("raw on %d, off %d", f.rawOn, f.rawOff)
	}
	vm.rawOff()
	vm.rawOff()
	if f.rawOff != 1 {
		t.Errorf("rawOff should restore once, did it %d times", f.rawOff)
	}
	f.fail = errInterrupted
	if err := vm.Run(`0 inkey`); !errors.Is(err, errInterrupted) {
		t.Errorf("interrupt: %v", err)
	}
	ttyAvailable = func() bool { return false }
	vm.rawOff()
	if err := vm.Run(`0 inkey`); err == nil || errorCode(err) != 7 {
		t.Errorf("no terminal: %v", err)
	}
}

func TestChrAsc(t *testing.T) {
	vm := newTestVM(t)
	for in, want := range map[string]string{
		`65 chr`: `stack: [ "A" ]`, `233 chr`: `stack: [ "é" ]`, `0x20AC chr`: `stack: [ "€" ]`, `128512 chr`: `stack: [ "😀" ]`,
		`"A" asc`: `stack: [ 65 ]`, `"é" asc`: `stack: [ 233 ]`, `"abc" asc`: `stack: [ 97 ]`, `"😀" asc`: `stack: [ 128512 ]`,
		`97 chr asc`: `stack: [ 97 ]`,
	} {
		vm.Run("clear")
		if err := vm.Run(in); err != nil || inline(vm) != want {
			t.Errorf("%s: %v %s, want %s", in, err, inline(vm), want)
		}
	}
	for _, bad := range []string{`-1 chr`, `0x110000 chr`, `0xD800 chr`, `1.5 chr`, `"" asc`, `65 asc`, `"A" chr`} {
		if err := vm.Run(bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
}

func TestMenuMessageIsCutToTheScreen(t *testing.T) {
	f := newFakeTTY(t, "\r")
	vm := newTestVM(t)
	long := strings.Repeat("é", 100) // 100 characters, more than the 80 columns
	vm.Run(fmt.Sprintf(`3 4 "Item" %q menu-item`, long))
	f.screen.Reset()
	if err := vm.Run(`1 menu`); err != nil {
		t.Fatal(err)
	}
	if out := f.screen.String(); !strings.Contains(out, "\033[2K"+strings.Repeat("é", 80)+"\033[0m") || strings.Contains(out, strings.Repeat("é", 81)) {
		t.Errorf("the message was not cut to 80 columns: %q", out)
	}
	// A message with a line end or an escape code cannot move the cursor.
	f2 := newFakeTTY(t, "\r")
	vm.Run("3 4 \"Item\" \"a\\x1b[2Jb\\nc\" menu-item")
	vm.Run(`1 menu`)
	if strings.Count(f2.screen.String(), "\033[2J") != 0 || strings.Contains(f2.screen.String(), "b\nc") {
		t.Errorf("control characters in a message reached the screen: %q", f2.screen.String())
	}
}
