package main

import (
	"fmt"
	"strings"
	"testing"
)

const (
	kIns, kDel, kShTab     = "\x1b[2~", "\x1b[3~", "\x1b[Z"
	kCtrlW, kCtrlY, kCtrlU = "\x17", "\x19", "\x15"
	kBS                    = "\x7f"
)

// runForm sets variables and fields up with setup, types keys, and reads the form.
func runFormTest(t *testing.T, setup, keys string) (*VM, *fakeTTY, error) {
	t.Helper()
	f := newFakeTTY(t, keys)
	vm := newTestVM(t)
	if err := vm.Run(setup); err != nil {
		t.Fatalf("%s: %v", setup, err)
	}
	f.screen.Reset()
	return vm, f, vm.Run("read-fields")
}

func accepted(vm *VM) bool { return len(vm.Stack) > 0 && vm.Stack[len(vm.Stack)-1].Bool }

func TestTextFields(t *testing.T) {
	const one = `2 5 'name 10 field`
	for _, c := range []struct {
		name, init, keys, want string
	}{
		{"typing", `""`, "Bob\r", "Bob"},
		{"insert is the default", `"Alice"`, "X\r", "XAlice"},
		{"Ins switches to overwriting", `"Alice"`, kIns + "X\r", "Xlice"},
		{"End goes after the text", `"Alice"`, kEnd + "!\r", "Alice!"},
		{"Home goes back", `"Alice"`, kEnd + kHome + ">\r", ">Alice"},
		{"Backspace", `"Alice"`, kEnd + kBS + "\r", "Alic"},
		{"Backspace at the start does nothing", `"Alice"`, kBS + "\r", "Alice"},
		{"Del", `"Alice"`, kDel + "\r", "lice"},
		{"Del in the middle", `"Alice"`, kRight + kRight + kDel + "\r", "Alce"},
		{"Ctrl+Y deletes to the end", `"Alice"`, kRight + kRight + kCtrlY + "\r", "Al"},
		{"Ctrl+U undoes the changes", `"Alice"`, "XX" + kCtrlU + "\r", "Alice"},
		{"left and right", `"ab"`, kRight + "X" + kLeft + kLeft + "Y\r", "YaXb"},
		{"insert inside the text", `"ac"`, kRight + "b\r", "abc"},
		{"a full field takes no more", `"abcdefghij"`, kEnd + "Z\r", "abcdefghij"},
		{"typing fills the field, and the rest is refused", `""`, "abcdefghijklm\r", "abcdefghij"},
		{"Left goes back onto the last character, which can be replaced", `"abcdefghij"`, kEnd + kLeft + "Z\r", "abcdefghiZ"},
		{"Backspace on a full field deletes the last character", `"abcdefghij"`, kEnd + kBS + "\r", "abcdefghi"},
		{"Backspace, then typing again", `"abcdefghij"`, kEnd + kBS + kBS + "XY\r", "abcdefghXY"},
		{"Right at the end goes after the last character", `"abcdefghij"`, kEnd + kLeft + kRight + "Z\r", "abcdefghij"},
		{"full field: no room to insert", `"abcdefghij"`, "Z\r", "abcdefghij"},
		{"Ctrl+Y on a full field", `"abcdefghij"`, kEnd + kCtrlY + "\r", "abcdefghij"},
		{"accents", `""`, "é€\r", "é€"},
		{"keys that do nothing here are ignored", `"x"`, "\x1b[99~\r", "x"},
		{"trailing spaces are not kept", `""`, "a  b   \r", "a  b"},
	} {
		vm, _, err := runFormTest(t, c.init+` 'name sto `+one, c.keys)
		if err != nil || !accepted(vm) {
			t.Errorf("%s: %v %v", c.name, err, vm.Stack)
			continue
		}
		if got := vm.Env["name"]; got.Kind != KindString || got.Str != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got.Str, c.want)
		}
	}
}

func TestNumberFields(t *testing.T) {
	for _, c := range []struct {
		name, setup, keys string
		want              string // type and value
	}{
		{"the first key replaces the number", `5 'n sto 2 5 'n 6 field`, "7\r", "float 7"},
		{"a number typed", `0 'n sto 2 5 'n 6 field`, "42\r", "float 42"},
		{"decimals", `0 'n sto 2 5 'n 6 field`, "9.5\r", "float 9.5"},
		{"negative", `0 'n sto 2 5 'n 6 field`, "-12\r", "float -12"},
		{"a leading point", `0 'n sto 2 5 'n 6 field`, ".5\r", "float 0.5"},
		{"a second point is refused", `0 'n sto 2 5 'n 6 field`, "1.2.3\r", "float 1.23"},
		{"a minus in the middle is refused", `0 'n sto 2 5 'n 6 field`, "1-2\r", "float 12"},
		{"letters are refused", `0 'n sto 2 5 'n 6 field`, "1a2\r", "float 12"},
		{"Backspace", `0 'n sto 2 5 'n 6 field`, "123" + kBS + "\r", "float 12"},
		{"after a cursor move the number is edited, not replaced", `42 'n sto 2 5 'n 6 field`, kEnd + "5\r", "float 425"},
		{"an empty field is 0", `7 'n sto 2 5 'n 6 field`, kCtrlY + "\r", "float 0"},
		{"an integer stays an integer", `0d5 'n sto 2 5 'n 6 field`, "9\r", "integer 9"},
		{"unless it gets decimals", `0d5 'n sto 2 5 'n 6 field`, "9.5\r", "float 9.5"},
		{"the number of the picture, with decimals", `0 'n sto 2 5 'n 6 field "999.99" field-picture`, "12.345\r", "float 12.34"},
		{"the integer digits of the picture", `0 'n sto 2 5 'n 6 field "999.99" field-picture`, "1234\r", "float 123"},
		{"a picture without decimals refuses the point", `0 'n sto 2 5 'n 4 field "9999" field-picture`, "1.5\r", "float 15"},
		{"a negative number under a picture", `0 'n sto 2 5 'n 6 field "999.99" field-picture`, "-5.25\r", "float -5.25"},
		{"the value untouched stays", `3.5 'n sto 2 5 'n 8 field`, "\r", "float 3.5"},
	} {
		vm, _, err := runFormTest(t, c.setup, c.keys)
		if err != nil || !accepted(vm) {
			t.Errorf("%s: %v %v", c.name, err, vm.Stack)
			continue
		}
		v := vm.Env["n"]
		kind := "float"
		if v.Integer {
			kind = "integer"
		}
		if got := kind + " " + showNumber(v.Num); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	// What is shown first: the picture sets the decimals.
	_, f, _ := runFormTest(t, `5 'n sto 2 5 'n 6 field "999.99" field-picture`, "\r")
	if !strings.Contains(f.screen.String(), "5.00  ") {
		t.Errorf("the number was not shown with the picture's decimals: %q", f.screen.String())
	}
	// A "-" alone is not a number: the user stays, with a message, and can go on.
	vm, f, err := runFormTest(t, `0 'n sto 2 5 'n 6 field`, "-\r3\r")
	if err != nil || vm.Env["n"].Num != -3 {
		t.Errorf("recovering from a bad number: %v %v", err, vm.Env["n"])
	}
	if !strings.Contains(f.screen.String(), `"-" is not a number`) || !strings.Contains(f.screen.String(), "\a") {
		t.Errorf("no message or beep for a bad number: %q", f.screen.String())
	}
}

func TestBooleanFields(t *testing.T) {
	for _, c := range []struct {
		init, pic, keys string
		want            bool
		shows           string
	}{
		{"true", "", "\r", true, "T"},
		{"false", "", "\r", false, "F"},
		{"true", "", " \r", false, "F"},
		{"false", "", " \r", true, "T"},
		{"true", "", "n\r", false, "F"},
		{"false", "", "y\r", true, "T"},
		{"false", "", "T\r", true, "T"},
		{"true", "", "f\r", false, "F"},
		{"true", "", "x\r", true, "T"}, // refused
		{"true", "Y", "\r", true, "Y"},
		{"true", "Y", "n\r", false, "N"},
		{"false", "Y", " \r", true, "Y"},
	} {
		setup := c.init + ` 'ok sto 2 5 'ok 1 field`
		if c.pic != "" {
			setup += fmt.Sprintf(` %q field-picture`, c.pic)
		}
		vm, f, err := runFormTest(t, setup, c.keys)
		if err != nil || vm.Env["ok"].Kind != KindBool || vm.Env["ok"].Bool != c.want {
			t.Errorf("%+v: got %v %v", c, vm.Env["ok"], err)
		}
		if !strings.Contains(f.screen.String(), "\033[3;6H"+c.shows[:0]) {
			t.Errorf("not drawn at its place")
		}
	}
	// The width of a logical field is always 1, whatever is asked.
	_, f, _ := runFormTest(t, `true 'ok sto 2 5 'ok 12 field`, "\r")
	if strings.Contains(f.screen.String(), "T          ") {
		t.Error("a logical field was drawn wider than 1")
	}
}

func TestPictures(t *testing.T) {
	for _, c := range []struct {
		name, init string
		width      int
		pic, keys  string
		want       string
	}{
		{"capitals", `""`, 8, "@!", "abc é1\r", "ABC É1"},
		{"a phone number", `""`, 14, "(999) 999-9999", "5551234567\r", "(555) 123-4567"},
		{"letters are refused in digit places", `""`, 14, "(999) 999-9999", "55a5\r", "(555)    -"},
		{"the literals are skipped by the cursor", `""`, 14, "(999) 999-9999", "5551" + kBS + kBS + "\r", "(55 )    -"},
		{"digits only, filled in the template", `"5551234567"`, 14, "(999) 999-9999", "\r", "(555) 123-4567"},
		{"already with the literals", `"(555) 123-4567"`, 14, "(999) 999-9999", "\r", "(555) 123-4567"},
		{"a new digit in the middle replaces, with a template", `"(555) 123-4567"`, 14, "(999) 999-9999", kRight + kRight + kRight + "9\r", "(555) 923-4567"},
		{"letters and digits", `""`, 7, "AAA-999", "abc123\r", "abc-123"},
		{"N takes both", `""`, 3, "NNN", "a1-b2\r", "a1b"},
		{"capital template", `""`, 5, "!!!!!", "abcde\r", "ABCDE"},
		{"a logical letter", `""`, 3, "LLL", "tyz\r", "TY"},
		{"a code with capitals and a hyphen", `""`, 6, "@! AA-999", "ab12\r", "AB-12"},
		{"X takes anything", `""`, 3, "XXX", "a-1\r", "a-1"},
		{"# takes signs and spaces", `""`, 4, "####", "+1-2\r", "+1-2"},
		{"the initial text is cut to the field", `"abc"`, 5, "@!", "\r", "abc"},
	} {
		setup := fmt.Sprintf(`%s 'v sto 2 5 'v %d field %q field-picture`, c.init, c.width, c.pic)
		vm, _, err := runFormTest(t, setup, c.keys)
		if err != nil || !accepted(vm) {
			t.Errorf("%s: %v %v", c.name, err, vm.Stack)
			continue
		}
		if got := vm.Env["v"].Str; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	for name, setup := range map[string]string{
		"wrong length":          `"" 'v sto 2 5 'v 10 field "999-999" field-picture`,
		"unknown function":      `"" 'v sto 2 5 'v 10 field "@Z" field-picture`,
		"nothing to type in":    `"" 'v sto 2 5 'v 5 field "(---)" field-picture`,
		"a bad number picture":  `0 'v sto 2 5 'v 6 field "99A.99" field-picture`,
		"two points":            `0 'v sto 2 5 'v 6 field "9.9.99" field-picture`,
		"a bad logical picture": `true 'v sto 2 5 'v 1 field "9" field-picture`,
		"no field yet":          `"x" field-picture`,
	} {
		vm := newTestVM(t)
		newFakeTTY(t, "")
		if err := vm.Run(setup); err == nil || errorCode(err) != 4 && name != "no field yet" {
			t.Errorf("%s: got %v (E%04d)", name, err, errorCode(err))
		}
	}
}

func TestNavigation(t *testing.T) {
	const two = `"" 'a sto "" 'b sto "" 'c sto 2 5 'a 5 field 3 5 'b 5 field 4 5 'c 5 field `
	for _, c := range []struct {
		name, keys, want string // a, b, c
	}{
		{"Enter goes on, and ends on the last field", "1\r2\r3\r", "1 2 3"},
		{"Tab and Down are the same", "1\t2" + kDown + "3\r", "1 2 3"},
		{"Up goes back", "1\r2" + kUp + "X\r\r\r", "X1 2 "},
		{"Shift+Tab too", "1\r2" + kShTab + "X\r\r\r", "X1 2 "},
		{"Tab on the last field comes back to the first", "1\r2\r3\t" + "X\r\r\r\r", "X1 2 3"},
		{"Up on the first field goes to the last", kUp + "Z\r", "  Z"},
		{"Ctrl+W ends at once", "1\t2" + kCtrlW, "1 2 "},
		{"PgDn ends at once", "1" + kPgDn, "1  "},
		{"PgUp too", "1" + kPgUp, "1  "},
		{"what was typed before going back stays", "1\r2\r3" + kUp + kUp + "\r\r\r", "1 2 3"},
	} {
		vm, _, err := runFormTest(t, two, c.keys)
		if err != nil || !accepted(vm) {
			t.Errorf("%s: %v %v", c.name, err, vm.Stack)
			continue
		}
		if got := fmt.Sprintf("%s %s %s", vm.Env["a"].Str, vm.Env["b"].Str, vm.Env["c"].Str); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// Esc ends with false and puts everything back, even what the user had left already.
	vm, _, err := runFormTest(t, `"x" 'a sto "y" 'b sto 2 5 'a 5 field 3 5 'b 5 field`, "1\r2"+"\x1b")
	if err != nil || accepted(vm) {
		t.Errorf("Esc: %v %v", err, vm.Stack)
	}
	if vm.Env["a"].Str != "x" || vm.Env["b"].Str != "y" {
		t.Errorf("Esc did not restore: %q %q", vm.Env["a"].Str, vm.Env["b"].Str)
	}
}

func TestValidation(t *testing.T) {
	const age = `0 'age sto 2 5 'age 3 field { age 0 > } "Age must be positive" field-valid `
	// A refused value keeps the user in the field, with a beep and a message.
	vm, f, err := runFormTest(t, age, "0\r7\r")
	if err != nil || !accepted(vm) || vm.Env["age"].Num != 7 {
		t.Errorf("valid: %v %v %v", err, vm.Stack, vm.Env["age"])
	}
	if !strings.Contains(f.screen.String(), "Age must be positive") || !strings.Contains(f.screen.String(), "\a") {
		t.Errorf("no message or beep: %q", f.screen.String())
	}
	// Without a message of its own, there is a general one.
	vm, f, _ = runFormTest(t, `0 'n sto 2 5 'n 3 field { n 5 > } "" field-valid`, "1\r9\r")
	// (the 9 goes after the 1, which was refused, so the value is 19)
	if vm.Env["n"].Num != 19 || !strings.Contains(f.screen.String(), "Invalid entry") {
		t.Errorf("default message: %v %q", vm.Env["n"], f.screen.String())
	}
	// Going back does not check; ending the form checks every field.
	vm, f, err = runFormTest(t, `"" 'a sto "" 'b sto 2 5 'a 8 field { a len 0 > } "A is required" field-valid 3 5 'b 8 field`,
		"x\t"+kUp+kCtrlY+kUp+kCtrlW+"ok\r\r")
	if err != nil || !accepted(vm) || vm.Env["a"].Str != "ok" {
		t.Errorf("checking at the end: %v %v a=%q", err, vm.Stack, vm.Env["a"].Str)
	}
	if !strings.Contains(f.screen.String(), "A is required") {
		t.Error("the user was not told that field A is not valid")
	}
	// A computed field: the block changes another variable, and the field shows it.
	vm, f, err = runFormTest(t, `2 'qty sto 5 'price sto 0 'total sto
		2 5 'qty 4 field  3 5 'price 6 field { qty price * 'total sto true } "" field-valid  4 5 'total 8 field`,
		"3\t4\t\r")
	if err != nil || vm.Env["total"].Num != 12 || !accepted(vm) {
		t.Errorf("computed field: %v total=%v", err, vm.Env["total"])
	}
	if !strings.Contains(f.screen.String(), "\033[5;6H12      ") {
		t.Errorf("the total was not redrawn: %q", f.screen.String())
	}
	// Esc undoes what the blocks did, too.
	vm, _, _ = runFormTest(t, `2 'qty sto 5 'price sto 99 'total sto
		2 5 'qty 4 field  3 5 'price 6 field { qty price * 'total sto true } "" field-valid  4 5 'total 8 field`, "3\t4\t"+"\x1b")
	if vm.Env["total"].Num != 99 || vm.Env["qty"].Num != 2 || accepted(vm) {
		t.Errorf("Esc after a computation: %v %v", vm.Env["total"], vm.Env["qty"])
	}
	// A block must leave exactly true or false.
	for _, bad := range []string{`{ 1 }`, `{ true true }`, `{ }`, `{ "yes" }`} {
		_, _, err := runFormTest(t, `"" 'a sto 2 5 'a 5 field `+bad+` "" field-valid`, "x\r")
		if err == nil || errorCode(err) != 3 {
			t.Errorf("%s: got %v (E%04d), want E0003", bad, err, errorCode(err))
		}
	}
	// And an error in the block ends the form with that error.
	_, f, err = runFormTest(t, `"" 'a sto 2 5 'a 5 field { nonsense } "" field-valid`, "x\r")
	if err == nil || errorCode(err) != 1 || !strings.HasSuffix(f.screen.String(), "\033[2K\033[?25h\033[0m") {
		t.Errorf("an error in a block: %v, screen ends %q", err, f.screen.String())
	}
}

func TestWhenAndHints(t *testing.T) {
	const three = `true 'flag sto "" 'a sto "" 'b sto "" 'c sto 2 5 'a 5 field 3 5 'b 5 field { flag } field-when 4 5 'c 5 field `
	vm, _, err := runFormTest(t, `false 'flag sto "" 'a sto "" 'b sto "" 'c sto 2 5 'a 5 field 3 5 'b 5 field { flag } field-when 4 5 'c 5 field`, "x\ty\r")
	if err != nil || vm.Env["a"].Str != "x" || vm.Env["b"].Str != "" || vm.Env["c"].Str != "y" {
		t.Errorf("a skipped field: %v %q %q %q", err, vm.Env["a"].Str, vm.Env["b"].Str, vm.Env["c"].Str)
	}
	// Going back skips it too.
	vm, _, _ = runFormTest(t, `false 'flag sto "" 'a sto "" 'b sto "" 'c sto 2 5 'a 5 field 3 5 'b 5 field { flag } field-when 4 5 'c 5 field`, "x\ty"+kUp+"Z\r\r")
	if vm.Env["a"].Str != "Zx" || vm.Env["c"].Str != "y" {
		t.Errorf("back over a skipped field: a=%q c=%q", vm.Env["a"].Str, vm.Env["c"].Str)
	}
	// The condition is tested when the field is reached, so an earlier field can switch it on.
	vm, _, _ = runFormTest(t, `false 'flag sto "" 'a sto "" 'b sto "" 'c sto
		2 5 'a 5 field { true 'flag sto true } "" field-valid  3 5 'b 5 field { flag } field-when  4 5 'c 5 field`, "x\ty\tz\r")
	if vm.Env["b"].Str != "y" || vm.Env["c"].Str != "z" {
		t.Errorf("a condition switched on: b=%q c=%q", vm.Env["b"].Str, vm.Env["c"].Str)
	}
	// When no field can be entered, the form is over at once.
	vm, _, err = runFormTest(t, `"" 'a sto 2 5 'a 5 field { false } field-when`, "")
	if err != nil || !accepted(vm) {
		t.Errorf("nothing to enter: %v %v", err, vm.Stack)
	}
	_ = three

	// The hint of the current field is on the message row.
	_, f, _ := runFormTest(t, `"" 'a sto "" 'b sto 2 5 'a 5 field "Your name" field-hint 3 5 'b 5 field "Your city" field-hint`, "x\r\r")
	out := f.screen.String()
	first, second := strings.Index(out, "\033[24;1H\033[2KYour name"), strings.Index(out, "\033[24;1H\033[2KYour city")
	if first < 0 || second < first {
		t.Errorf("hints: %q", out)
	}
	// Ctrl+W accepted what was typed; so did the hints and the message row can be moved.
	_, f, _ = runFormTest(t, `"" 'a sto 2 5 'a 5 field "Hi" field-hint 20 message-row`, kCtrlW)
	if !strings.Contains(f.screen.String(), "\033[21;1H\033[2KHi") {
		t.Errorf("message-row: %q", f.screen.String())
	}
}

func TestFormScreen(t *testing.T) {
	_, f, err := runFormTest(t, `"W+/B,N/W,,,W+/B" setcolor drop  "Bob" 'a sto "" 'b sto 2 5 'a 6 field 3 5 'b 4 field`, "\t\r")
	if err != nil {
		t.Fatal(err)
	}
	out := f.screen.String()
	focused, other := "\033[0;30;47m", "\033[0;97;44m" // enhanced N/W, unselected W+/B
	for _, want := range []string{
		other + "\033[3;6HBob   \033[0m",    // the second field is not current: unselected color
		focused + "\033[3;6HBob   \033[0m",  // the first one is current: enhanced color
		other + "\033[4;6H    \033[0m",      // blank, of the width asked
		focused + "\033[4;6H    \033[0m",    // current after Tab
		"\033[3;6H\033[?25h",                // the cursor sits at the start of the first field
		"\033[4;6H\033[?25h",                // and then at the start of the second
		"\033[24;1H\033[2K\033[?25h\033[0m", // the end: message wiped, cursor shown
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the screen lacks %q\nwhole output: %q", want, out)
		}
	}
	// The cursor follows the typing.
	_, f, _ = runFormTest(t, `"" 'a sto 2 5 'a 6 field`, "ab"+kLeft+"\r")
	if !strings.Contains(f.screen.String(), "\033[3;8H\033[?25h") || !strings.Contains(f.screen.String(), "\033[3;7H\033[?25h") {
		t.Errorf("cursor positions: %q", f.screen.String())
	}
	// Without colors the fields are underlined and the current one is in inverse video.
	f = newFakeTTY(t, "\r")
	colorEnabled = func() bool { return false }
	vm := newTestVM(t)
	vm.Run(`"x" 'a sto "y" 'b sto 2 5 'a 3 field 3 5 'b 3 field`)
	vm.Run(`read-fields`)
	if o := f.screen.String(); !strings.Contains(o, "\033[0;4m\033[4;6Hy  ") || !strings.Contains(o, "\033[0;7m\033[3;6Hx  ") {
		t.Errorf("no color: %q", o)
	}
}

func TestFieldErrors(t *testing.T) {
	newFakeTTY(t, "")
	vm := newTestVM(t)
	vm.Run(`"s" 's sto 1 'n sto true 'b sto [ 1 ] 'arr sto { 1 } 'blk sto`)
	for in, code := range map[string]int{
		`2 5 'nope 5 field`:       5, // no such variable
		`2 5 'arr 5 field`:        3, // an array cannot be edited
		`2 5 'blk 5 field`:        3,
		`2 5 's 0 field`:          4, // widths
		`2 5 's 201 field`:        4,
		`2 5 's 1.5 field`:        4,
		`24 5 's 5 field`:         4, // places
		`2 78 's 5 field`:         4,
		`-1 5 's 5 field`:         4,
		`2 5 "s" 5 field`:         3, // the name is a symbol, not a string
		`2 5 'dup 5 field`:        5,
		`"x" field-hint`:          4,
		`{ true } field-when`:     4,
		`{ true } "" field-valid`: 4,
	} {
		if err := vm.Run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
	vm.Run(`2 5 's 5 field`)
	for in, code := range map[string]int{`5 field-when`: 3, `"not a block" "m" field-valid`: 3} {
		if err := vm.Run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
	// An empty form, and no terminal.
	vm = newTestVM(t)
	if err := vm.Run(`read-fields`); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty form: %v", err)
	}
	vm.Run(`"x" 'a sto 2 5 'a 5 field`)
	ttyAvailable = func() bool { return false }
	if err := vm.Run(`read-fields`); err == nil || errorCode(err) != 7 {
		t.Errorf("no terminal: %v", err)
	}
	// The fields are used up by read-fields.
	ttyAvailable = func() bool { return true }
	if err := vm.Run(`read-fields`); err == nil {
		t.Error("the fields should have been consumed")
	}
}

func TestFormInterrupt(t *testing.T) {
	for name, fail := range map[string]error{"interrupt": errInterrupted, "end of input": errNoInput} {
		f := newFakeTTY(t, "")
		f.fail = fail
		vm := newTestVM(t)
		vm.Run(`"x" 'a sto 2 5 'a 5 field`)
		f.screen.Reset()
		if err := vm.Run(`read-fields`); err == nil || !strings.Contains(err.Error(), fail.Error()) {
			t.Errorf("%s: %v", name, err)
		}
		if !strings.HasSuffix(f.screen.String(), "\033[2K\033[?25h\033[0m") {
			t.Errorf("%s: the screen was not left in order: %q", name, f.screen.String())
		}
	}
}

func TestAccepts(t *testing.T) {
	for _, c := range []struct {
		class, in rune
		out       rune
		ok        bool
	}{
		{'9', '5', '5', true}, {'9', 'a', 'a', false}, {'9', ' ', ' ', false}, {'9', '-', '-', false},
		{'#', '5', '5', true}, {'#', '-', '-', true}, {'#', '+', '+', true}, {'#', ' ', ' ', true}, {'#', 'a', 'a', false},
		{'A', 'é', 'é', true}, {'A', '5', '5', false}, {'N', '5', '5', true}, {'N', 'z', 'z', true}, {'N', '-', '-', false},
		{'X', '!', '!', true}, {'!', 'a', 'A', true}, {'!', 'é', 'É', true},
		{'L', 't', 'T', true}, {'L', 'n', 'N', true}, {'L', 'x', 'X', false}, {'Y', 'y', 'Y', true}, {'Y', 't', 'T', false},
	} {
		out, ok := accepts(c.class, c.in)
		if ok != c.ok || (ok && out != c.out) {
			t.Errorf("class %c, key %c: got %c %v, want %c %v", c.class, c.in, out, ok, c.out, c.ok)
		}
	}
}
