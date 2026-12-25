package main

// Text screens in the manner of Clipper: colors, @ SAY, boxes, PROMPT and MENU TO.
// Rows and columns count from 0, like in Clipper.

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ---- colors ----

// attr is a pair of colors, such as W+/B: bright white on blue.
type attr struct {
	fg, bg             int
	fgBright, bgBright bool
}

var colorNames = map[string]int{"N": 0, "R": 1, "G": 2, "GR": 3, "B": 4, "RB": 5, "BG": 6, "W": 7}

// parseAttr reads a Clipper color such as "W+/B" or "N/W". A "+" makes a color
// bright; "*" (blinking in Clipper) makes the background bright.
func parseAttr(spec string) (attr, error) {
	bad := func(why string) (attr, error) { return attr{}, fmt.Errorf("bad color %q: %s", spec, why) }
	parts := strings.Split(strings.ToUpper(strings.TrimSpace(spec)), "/")
	if len(parts) > 2 {
		return bad("write it as foreground/background, such as W+/B")
	}
	var a attr
	for i, part := range parts {
		part = strings.TrimSpace(part)
		name := strings.Trim(part, "+*")
		code, ok := colorNames[name]
		if !ok && !(name == "" && i == 1) { // a missing background is black
			return bad("colors are N, B, G, BG, R, RB, GR and W")
		}
		if i == 0 {
			a.fg, a.fgBright = code, strings.Contains(part, "+")
		} else {
			a.bg, a.bgBright = code, strings.ContainsAny(part, "+*")
		}
	}
	return a, nil
}

func (a attr) sgr() string {
	fg, bg := 30+a.fg, 40+a.bg
	if a.fgBright {
		fg = 90 + a.fg
	}
	if a.bgBright {
		bg = 100 + a.bg
	}
	return fmt.Sprintf("\033[0;%d;%dm", fg, bg)
}

const (
	colStandard = iota // text and menu items
	colEnhanced        // the selected menu item
	colBorder
	colBackground
	colUnselected
)

var defaultColors = [5]string{"W/N", "N/W", "N", "N", "N/W"}

func (vm *VM) initColors() {
	if vm.colorReady {
		return
	}
	vm.colorReady = true
	vm.colorSpec = defaultColors
	for i, spec := range defaultColors {
		vm.colorAttr[i], _ = parseAttr(spec)
	}
}

// setColor changes the colors from a spec such as "W+/B,N/W,,,W+/B", where
// empty fields stay as they are, and returns the previous spec.
func (vm *VM) setColor(spec string) (string, error) {
	vm.initColors()
	old := strings.Join(vm.colorSpec[:], ",")
	if strings.TrimSpace(spec) == "" {
		return old, nil
	}
	fields := strings.Split(spec, ",")
	if len(fields) > 5 {
		return "", fmt.Errorf("bad color %q: there are at most 5 colors (standard, enhanced, border, background, unselected)", spec)
	}
	specs, attrs := vm.colorSpec, vm.colorAttr
	for i, field := range fields {
		if field = strings.TrimSpace(field); field == "" {
			continue
		}
		a, err := parseAttr(field)
		if err != nil {
			return "", err
		}
		specs[i], attrs[i] = strings.ToUpper(field), a
	}
	vm.colorSpec, vm.colorAttr = specs, attrs
	return old, nil
}

// style is the escape sequence for the standard or the enhanced color. Without
// colors (NO_COLOR) the enhanced color becomes inverse video, so that a selection still shows.
func (vm *VM) style(which int) string {
	vm.initColors()
	switch {
	case colorEnabled():
		return vm.colorAttr[which].sgr()
	case which == colEnhanced:
		return "\033[0;7m"
	case which == colUnselected:
		return "\033[0;4m" // the fields of a form are underlined
	}
	return "\033[0m"
}

const resetStyle = "\033[0m"

// ---- the screen ----

// Hooks for the terminal; tests replace them.
var (
	stdinIsTerminal = func() bool { return readlineIsTerminal(0) }
	ttyAvailable    = func() bool { return stdinIsTerminal() && stdoutIsTerminal() }
	ttyByte         = readTTYByte
	ttyCbreak       = enterCbreak
	ttySize         = terminalSize
	screenOut       = func(s string) { fmt.Print(s) }
)

// screenSize is the size of the terminal; 25 by 80 when it is not known.
func screenSize() (rows, cols int) {
	if r, c, err := ttySize(); err == nil && r > 0 && c > 0 {
		return r, c
	}
	return 25, 80
}

func moveTo(row, col int) string { return fmt.Sprintf("\033[%d;%dH", row+1, col+1) }

// printable keeps text from carrying escape codes or line ends onto the screen.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// position checks a row and a column against the screen.
func position(word string, row, col int) error {
	rows, cols := screenSize()
	if row < 0 || col < 0 || row >= rows || col >= cols {
		return fmt.Errorf("%s: row %d, column %d is off the screen (rows 0 to %d, columns 0 to %d)", word, row, col, rows-1, cols-1)
	}
	return nil
}

// clearScreen paints the whole screen in the standard color. It writes the
// spaces itself, with the automatic wrap off so that the last cell can be
// written, instead of relying on the terminal to fill what it erases.
func (vm *VM) clearScreen() {
	if !stdoutIsTerminal() {
		return
	}
	rows, cols := screenSize()
	blank := strings.Repeat(" ", cols)
	var b strings.Builder
	b.WriteString(vm.style(colStandard) + "\033[2J\033[?7l")
	for row := 0; row < rows; row++ {
		b.WriteString(moveTo(row, 0) + blank)
	}
	b.WriteString("\033[?7h\033[H" + resetStyle)
	screenOut(b.String())
}

func (vm *VM) say(row, col int, text string) error {
	if err := position("say", row, col); err != nil {
		return err
	}
	if stdoutIsTerminal() {
		screenOut(vm.style(colStandard) + moveTo(row, col) + printable(text) + resetStyle)
	}
	return nil
}

func (vm *VM) box(top, left, bottom, right int, double bool) error {
	word := "box"
	chars := []rune("┌─┐│└┘")
	if double {
		word, chars = "dbox", []rune("╔═╗║╚╝")
	}
	if top >= bottom || left >= right {
		return fmt.Errorf("%s needs at least two rows and two columns", word)
	}
	if err := position(word, top, left); err != nil {
		return err
	}
	if err := position(word, bottom, right); err != nil {
		return err
	}
	if !stdoutIsTerminal() {
		return nil
	}
	inside := right - left - 1
	var b strings.Builder
	b.WriteString(vm.style(colStandard))
	for row := top; row <= bottom; row++ {
		b.WriteString(moveTo(row, left))
		switch row {
		case top:
			b.WriteString(string(chars[0]) + strings.Repeat(string(chars[1]), inside) + string(chars[2]))
		case bottom:
			b.WriteString(string(chars[4]) + strings.Repeat(string(chars[1]), inside) + string(chars[5]))
		default:
			b.WriteString(string(chars[3]) + strings.Repeat(" ", inside) + string(chars[3]))
		}
	}
	b.WriteString(resetStyle)
	screenOut(b.String())
	return nil
}

// ---- keys ----

// Clipper's key codes.
const (
	keyHome, keyEnd, keyUp, keyDown, keyLeft, keyRight = 1, 6, 5, 24, 19, 4
	keyPgUp, keyPgDn, keyIns, keyDel                   = 18, 3, 22, 7
	keyEnter, keyEsc, keyTab, keyBackspace, keyShTab   = 13, 27, 9, 8, 271
	keyF1                                              = 28
)

// functionKey gives the Clipper code of F1 (28), F2 (-1) ... F10 (-9), F11 (-40), F12 (-41).
func functionKey(n int) int {
	switch {
	case n == 1:
		return keyF1
	case n <= 10:
		return 1 - n
	}
	return -40 - (n - 11)
}

var escapeTilde = map[int]int{
	1: keyHome, 7: keyHome, 4: keyEnd, 8: keyEnd, 2: keyIns, 3: keyDel, 5: keyPgUp, 6: keyPgDn,
	11: functionKey(1), 12: functionKey(2), 13: functionKey(3), 14: functionKey(4), 15: functionKey(5),
	17: functionKey(6), 18: functionKey(7), 19: functionKey(8), 20: functionKey(9), 21: functionKey(10),
	23: functionKey(11), 24: functionKey(12),
}

var escapeLetter = map[byte]int{
	'A': keyUp, 'B': keyDown, 'C': keyRight, 'D': keyLeft, 'H': keyHome, 'F': keyEnd, 'Z': keyShTab,
	'P': functionKey(1), 'Q': functionKey(2), 'R': functionKey(3), 'S': functionKey(4),
}

// decodeKey turns the bytes of a key press into its Clipper code: the code of
// the character for letters and so on, and the K_ codes for the others. next
// reads a following byte, if one arrives soon enough. Keys that mean nothing
// give 0.
func decodeKey(first byte, next func(time.Duration) (byte, bool)) int {
	const soon = 30 * time.Millisecond
	switch {
	case first == 0x1b:
		b, ok := next(soon)
		if !ok {
			return keyEsc
		}
		switch b {
		case '[':
			var params []byte
			for {
				c, ok := next(soon)
				if !ok {
					return 0
				}
				if c >= 0x40 && c <= 0x7e { // the final byte
					number := 0
					fmt.Sscanf(string(params), "%d", &number)
					if c == '~' {
						return escapeTilde[number]
					}
					return escapeLetter[c]
				}
				params = append(params, c)
			}
		case 'O':
			c, ok := next(soon)
			if !ok {
				return 0
			}
			return escapeLetter[c]
		}
		return keyEsc // Alt with a key: only the Esc is kept
	case first == 0x7f || first == 0x08:
		return keyBackspace
	case first == '\r' || first == '\n':
		return keyEnter
	case first < 0x80:
		return int(first)
	}
	// a character of several bytes
	buf := []byte{first}
	for !utf8.FullRune(buf) && len(buf) < utf8.UTFMax {
		c, ok := next(soon)
		if !ok {
			break
		}
		buf = append(buf, c)
	}
	r, _ := utf8.DecodeRune(buf)
	return int(r)
}

// nextKey waits for a key: timeout < 0 for ever, 0 not at all. It gives 0 when no key came.
func (vm *VM) nextKey(timeout time.Duration) (int, error) {
	interrupted := func() bool { return vm.interrupted.Load() }
	b, got, err := ttyByte(timeout, interrupted)
	if err != nil || !got {
		return 0, err
	}
	next := func(d time.Duration) (byte, bool) {
		c, ok, err := ttyByte(d, interrupted)
		return c, ok && err == nil
	}
	return decodeKey(b, next), nil
}

// rawOn puts the terminal in a mode where keys arrive one by one without echo
// (Ctrl+C still interrupts). The REPL puts it back after each line.
func (vm *VM) rawOn() error {
	if vm.rawRestore != nil {
		return nil
	}
	if !ttyAvailable() {
		return errors.New("a terminal is required for keys and menus")
	}
	restore, err := ttyCbreak()
	if err != nil {
		return err
	}
	vm.rawRestore = restore
	return nil
}

func (vm *VM) rawOff() {
	if vm.rawRestore != nil {
		vm.rawRestore()
		vm.rawRestore = nil
	}
}

// ---- menus ----

type menuItem struct {
	row, col  int
	text, msg string
}

func (vm *VM) addMenuItem(row, col int, text, msg string) error {
	if err := position("menu-item", row, col); err != nil {
		return err
	}
	if len(vm.menuItems) >= 1000 {
		return errors.New("a menu has at most 1000 items")
	}
	vm.menuItems = append(vm.menuItems, menuItem{row, col, printable(text), printable(msg)})
	return nil
}

// runMenu lets the user choose among the items given with menu-item, and
// gives the number of the choice from 1, or 0 for Esc. start is the item that
// is selected first. The items are used up.
func (vm *VM) runMenu(start int) (int, error) {
	items := vm.menuItems
	vm.menuItems = nil
	if len(items) == 0 {
		return 0, errors.New("the menu is empty: add items with menu-item")
	}
	if err := vm.rawOn(); err != nil {
		return 0, err
	}
	rows, cols := screenSize()
	msgRow := vm.messageRow
	if msgRow < 0 || msgRow >= rows {
		msgRow = rows - 1
	}
	sel := start - 1
	if sel < 0 || sel >= len(items) {
		sel = 0
	}

	draw := func(i int, which int) string {
		return vm.style(which) + moveTo(items[i].row, items[i].col) + items[i].text + resetStyle
	}
	message := func(i int) string {
		text := items[i].msg
		if r := []rune(text); len(r) > cols {
			text = string(r[:cols])
		}
		return vm.style(colStandard) + moveTo(msgRow, 0) + "\033[2K" + text + resetStyle
	}
	var b strings.Builder
	b.WriteString("\033[?25l") // hide the cursor
	for i := range items {
		b.WriteString(draw(i, colStandard))
	}
	b.WriteString(draw(sel, colEnhanced) + message(sel))
	screenOut(b.String())
	defer screenOut(moveTo(msgRow, 0) + "\033[2K\033[?25h" + resetStyle)

	move := func(to int) {
		if to != sel {
			screenOut(draw(sel, colStandard) + draw(to, colEnhanced) + message(to))
			sel = to
		}
	}
	for {
		key, err := vm.nextKey(-1)
		if err != nil {
			return 0, err
		}
		switch {
		case key == keyUp || key == keyLeft:
			move((sel + len(items) - 1) % len(items))
		case key == keyDown || key == keyRight:
			move((sel + 1) % len(items))
		case key == keyHome || key == keyPgUp:
			move(0)
		case key == keyEnd || key == keyPgDn:
			move(len(items) - 1)
		case key == keyEnter:
			return sel + 1, nil
		case key == keyEsc:
			return 0, nil
		case key >= ' ':
			// The first letter of an item chooses it; if several begin with the
			// same letter, the key moves on to the next of them.
			var hits []int
			for i, item := range items {
				text := []rune(strings.TrimSpace(item.text))
				if len(text) > 0 && unicode.ToLower(text[0]) == unicode.ToLower(rune(key)) {
					hits = append(hits, i)
				}
			}
			switch len(hits) {
			case 0:
			case 1:
				move(hits[0])
				return hits[0] + 1, nil
			default:
				next := hits[0]
				for _, h := range hits {
					if h > sel {
						next = h
						break
					}
				}
				move(next)
			}
		}
	}
}

// ---- the words ----

func init() {
	registerVM("TUI", map[string]vmWord{
		"setcolor": {`( "colors" -- "old" )`, `Set the colors, such as "W+/B,N/W": standard, enhanced (the selection), border, background, unselected; gives the old setting`, "s", func(vm *VM, a []Value) (Value, error) {
			old, err := vm.setColor(a[0].Str)
			return str(old), err
		}},
		"scr-clear": {"( -- )", "Clear the whole screen in the standard color", "", func(vm *VM, _ []Value) (Value, error) {
			vm.clearScreen()
			return nothing, nil
		}},
		"say": {`( row col "text" -- )`, "Write text on the screen at row and column, counted from 0, in the standard color", "nns", func(vm *VM, a []Value) (Value, error) {
			row, col, err := rowCol(a[0], a[1], "say")
			if err != nil {
				return Value{}, err
			}
			return nothing, vm.say(row, col, a[2].Str)
		}},
		"box":  {"( top left bottom right -- )", "Draw a single-line box, clearing its inside", "nnnn", boxWord(false)},
		"dbox": {"( top left bottom right -- )", "Draw a double-line box, clearing its inside", "nnnn", boxWord(true)},
		"maxrow": {"( -- n )", "The last row of the screen", "", func(vm *VM, _ []Value) (Value, error) {
			rows, _ := screenSize()
			return integer(int64(rows - 1)), nil
		}},
		"maxcol": {"( -- n )", "The last column of the screen", "", func(vm *VM, _ []Value) (Value, error) {
			_, cols := screenSize()
			return integer(int64(cols - 1)), nil
		}},
		"message-row": {"( n -- )", "The row for the messages of a menu (default: the last row; -1 to go back to it)", "n", func(vm *VM, a []Value) (Value, error) {
			n, err := wholeInt(a[0], "message-row")
			vm.messageRow = int(n)
			return nothing, err
		}},
		"menu-item": {`( row col "text" "message" -- )`, "Add an item to the menu that menu will show; the message is shown while it is selected", "nnss", func(vm *VM, a []Value) (Value, error) {
			row, col, err := rowCol(a[0], a[1], "menu-item")
			if err != nil {
				return Value{}, err
			}
			return nothing, vm.addMenuItem(row, col, a[2].Str, a[3].Str)
		}},
		"menu": {"( start -- choice )", "Let the user choose among the menu items: arrows, Home, End, a first letter or Enter; gives the number of the item from 1, or 0 for Esc", "n", func(vm *VM, a []Value) (Value, error) {
			start, err := wholeInt(a[0], "menu")
			if err != nil {
				return Value{}, err
			}
			choice, err := vm.runMenu(int(start))
			return integer(int64(choice)), err
		}},
		"inkey": {"( seconds -- code )", "Wait for a key and give its Clipper code (Enter 13, Esc 27, Up 5, Down 24, Left 19, Right 4, F1 28, F2 -1...); 0 waits for ever, a negative number does not wait; 0 if no key came", "n", func(vm *VM, a []Value) (Value, error) {
			if err := vm.rawOn(); err != nil {
				return Value{}, err
			}
			timeout := time.Duration(-1)
			switch {
			case a[0].Num < 0:
				timeout = 0
			case a[0].Num > 0:
				timeout = time.Duration(a[0].Num * float64(time.Second))
			}
			key, err := vm.nextKey(timeout)
			return integer(int64(key)), err
		}},
	})
	register("String", map[string]nativeWord{
		"chr": {"( n -- s )", "The character with the code n", "n", func(a []Value) (Value, error) {
			n, err := wholeInt(a[0], "chr")
			if err != nil {
				return Value{}, err
			}
			if n < 0 || n > unicode.MaxRune || (n >= 0xD800 && n <= 0xDFFF) {
				return Value{}, fmt.Errorf("chr: %d is not a character code", n)
			}
			return str(string(rune(n))), nil
		}},
		"asc": {"( s -- n )", "The code of the first character of s", "s", func(a []Value) (Value, error) {
			r, size := utf8.DecodeRuneInString(a[0].Str)
			if size == 0 {
				return Value{}, errors.New("asc: the string is empty")
			}
			return integer(int64(r)), nil
		}},
	})
}

func rowCol(row, col Value, word string) (int, int, error) {
	r, err := wholeInt(row, word)
	if err != nil {
		return 0, 0, err
	}
	c, err := wholeInt(col, word)
	return int(r), int(c), err
}

func boxWord(double bool) func(*VM, []Value) (Value, error) {
	return func(vm *VM, a []Value) (Value, error) {
		var n [4]int
		for i := range n {
			v, err := wholeInt(a[i], "box")
			if err != nil {
				return Value{}, err
			}
			n[i] = int(v)
		}
		return nothing, vm.box(n[0], n[1], n[2], n[3], double)
	}
}
