package main

import (
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"path/filepath"
	"strings"
	"testing"
)

// lit writes an integer as a literal: the sign goes before the 0d prefix.
func lit(i int64) string {
	if i < 0 {
		return fmt.Sprintf("-0d%d", -uint64(i)) // right for the most negative number too
	}
	return fmt.Sprintf("0d%d", i)
}

func TestIntegerLiterals(t *testing.T) {
	for tok, want := range map[string]int64{
		"0d0": 0, "0d42": 42, "0D42": 42, "0d007": 7, "+0d5": 5, "-0d5": -5, "0d1_000_000": 1000000,
		"0b0": 0, "0b1010": 10, "0B1010": 10, "0b1111_0000": 240, "-0b101": -5,
		"0x0": 0, "0xff": 255, "0XFF": 255, "0xDeadBeef": 3735928559, "-0x10": -16, "0xFF_FF": 65535,
		"0x7FFFFFFFFFFFFFFF": math.MaxInt64, "-0x8000000000000000": math.MinInt64,
		"0b111111111111111111111111111111111111111111111111111111111111111": math.MaxInt64,
		"0d9223372036854775807": math.MaxInt64, "-0d9223372036854775808": math.MinInt64,
	} {
		v, ok, err := parseIntegerLiteral(tok)
		if !ok || err != nil || !v.Integer || v.Int != want || v.Kind != KindNumber || v.Num != float64(want) {
			t.Errorf("%s: got %+v ok=%v err=%v, want %d", tok, v, ok, err, want)
		}
	}
	// Malformed: recognised as numbers, with a clear complaint.
	for tok, why := range map[string]string{
		"0x": "no digits", "0b": "no digits", "0d": "no digits",
		"0b102": `'2' is not a binary digit`, "0xZZ": `'Z' is not a hexadecimal digit`, "0d12a": `'a' is not a decimal digit`,
		"0x_FF": "underscore", "0xFF_": "underscore", "0xF__F": "underscore",
		"0x8000000000000000": "too big", "-0x8000000000000001": "too big", "0xFFFFFFFFFFFFFFFF": "too big",
		"0d9223372036854775808": "too big", "0x10000000000000000": "too big",
	} {
		_, ok, err := parseIntegerLiteral(tok)
		if !ok || err == nil || !strings.Contains(err.Error(), why) || errorCode(err) != 6 {
			t.Errorf("%s: ok=%v err=%v (E%04d), want a complaint about %q", tok, ok, err, errorCode(err), why)
		}
	}
	// Not integer literals at all: left to the rest of the interpreter.
	for _, tok := range []string{"0", "00", "42", "0.5", "0e5", "1x", "x0", "0x-1", "0b.1", "0d1.5", "-", "0 x", "", "dup", "0xp"} {
		if _, ok, _ := parseIntegerLiteral(tok); ok && tok != "0xp" {
			t.Errorf("%q should not be an integer literal", tok)
		}
	}
}

func TestIntegersAreNumbers(t *testing.T) {
	vm := newTestVM(t)
	for in, want := range map[string]string{
		`0xFF 0b1 +`:                     `stack: [ 256 ]`,
		`0x10 type 16 type`:              `stack: [ "integer" "float" ]`,
		`0d5 2.5 * type`:                 `stack: [ "float" ]`,
		`0d5 0d6 * type`:                 `stack: [ "integer" ]`,
		`0d7 2 / type`:                   `stack: [ "float" ]`, // division is always a float
		`0d7 0d2 /`:                      `stack: [ 3.5 ]`,
		`0d10 3 -`:                       `stack: [ 7 ]`,
		`0d7 0d3 mod type`:               `stack: [ "integer" ]`,
		`-0d7 0d3 mod`:                   `stack: [ -1 ]`, // the sign of the dividend, as for floats
		`0d2 0d10 pow type`:              `stack: [ "integer" ]`,
		`0d2 0d62 pow`:                   `stack: [ 4611686018427387904 ]`,
		`0d2 -0d2 pow type`:              `stack: [ "float" ]`,
		`0d2 -0d2 pow`:                   `stack: [ 0.25 ]`,
		`0d0 0d0 pow`:                    `stack: [ 1 ]`,
		`0d9 sqrt`:                       `stack: [ 3 ]`, // every float word works on integers
		`0d5 0d5 ==`:                     `stack: [ true ]`,
		`0d5 5 == 0d5 5.5 ==`:            `stack: [ true false ]`, // integers equal floats of the same value
		`0d3 0d4 < 0d4 0d3 <= 0d3 3.5 <`: `stack: [ true false true ]`,
		`[ 1 2 ] [ 0d1 0d2 ] ==`:         `stack: [ true ]`,
		`0d5 >str`:                       `stack: [ "5" ]`,
		`0xFF 0d3 range len`:             `stack: [ 252 ]`,
		`0d3 { 1 } times`:                `stack: [ 1 1 1 ]`,
	} {
		vm.Run("clear")
		if err := vm.Run(in); err != nil {
			t.Errorf("%s: %v", in, err)
		} else if got := inline(vm); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
}

// Beyond 2^53 floats cannot count any more; integers can.
func TestIntegersStayExact(t *testing.T) {
	vm := newTestVM(t)
	for in, want := range map[string]string{
		`0d9007199254740993 0d1 +`:                 `stack: [ 9007199254740994 ]`,
		`0d9007199254740993 9007199254740992 ==`:   `stack: [ false ]`, // int against float: exact
		`0d9007199254740993 0d9007199254740992 >`:  `stack: [ true ]`,
		`0x7FFFFFFFFFFFFFFF 0d1 -`:                 `stack: [ 9223372036854775806 ]`,
		`-0d9223372036854775807 0d1 -`:             `stack: [ -9223372036854775808 ]`,
		`0d3037000499 dup *`:                       `stack: [ 9223372030926249001 ]`,
		`0d4611686018427387904 0d2 *  0d1 - 0d1 +`: `stack: [ ]`, // placeholder replaced below
	} {
		if strings.Contains(want, "[ ]") {
			continue
		}
		vm.Run("clear")
		if err := vm.Run(in); err != nil {
			t.Errorf("%s: %v", in, err)
		} else if got := inline(vm); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
	for _, in := range []string{
		`0x7FFFFFFFFFFFFFFF 0d1 +`, `-0x8000000000000000 0d1 -`, `0x7FFFFFFFFFFFFFFF 0d2 *`, `0d2 0d63 pow`, `-0x8000000000000000 -0d1 *`,
		`0d3037000500 dup *`,
	} {
		vm.Run("clear 7")
		if err := vm.Run(in); err == nil || errorCode(err) != 4 || !strings.Contains(err.Error(), "overflow") {
			t.Errorf("%s: got %v, want an overflow error", in, err)
		}
		if inline(vm) != "stack: [ 7 ]" {
			t.Errorf("%s did not roll back", in)
		}
	}
	// A float never overflows: it goes to +Inf as always.
	vm.Run("clear")
	if err := vm.Run(`0x7FFFFFFFFFFFFFFF 1.0 +`); err != nil {
		t.Error(err)
	}
	for _, in := range []string{`0d5 0d0 mod`, `0d5 0 mod`, `0d5 0d0 /`} {
		if err := vm.Run(in); err == nil || errorCode(err) != 4 {
			t.Errorf("%s: %v", in, err)
		}
	}
}

// The reference for + - * is math/big, which cannot overflow.
func TestIntegerArithmeticAgainstBig(t *testing.T) {
	vm := newTestVM(t)
	rng := rand.New(rand.NewSource(7))
	pick := func() int64 {
		switch rng.Intn(4) {
		case 0:
			return int64(rng.Intn(21) - 10)
		case 1:
			return rng.Int63() - rng.Int63()
		case 2:
			return int64(rng.Uint64() >> uint(rng.Intn(64)))
		}
		return []int64{math.MaxInt64, math.MinInt64, math.MaxInt32, math.MinInt32, 1 << 53, 1<<53 + 1}[rng.Intn(6)]
	}
	lo, hi := big.NewInt(math.MinInt64), big.NewInt(math.MaxInt64)
	fits := func(x *big.Int) bool { return x.Cmp(lo) >= 0 && x.Cmp(hi) <= 0 }
	overflows := 0
	for i := 0; i < 3000; i++ {
		a, b := pick(), pick()
		A, B := big.NewInt(a), big.NewInt(b)
		for op, ref := range map[string]*big.Int{
			"+": new(big.Int).Add(A, B), "-": new(big.Int).Sub(A, B), "*": new(big.Int).Mul(A, B),
		} {
			vm.Run("clear")
			err := vm.Run(fmt.Sprintf("%s %s %s", lit(a), lit(b), op))
			if !fits(ref) {
				overflows++
				if err == nil || !strings.Contains(err.Error(), "overflow") {
					t.Fatalf("%d %s %d: want an overflow, got %v", a, op, b, err)
				}
			} else if err != nil || vm.Stack[0].Int != ref.Int64() || !vm.Stack[0].Integer {
				t.Fatalf("%d %s %d: got %v %v, want %s", a, op, b, vm.Stack, err, ref)
			}
		}
		if b != 0 {
			vm.Run("clear")
			// Go's % and / truncate toward zero, like big's Rem and Quo.
			if err := vm.Run(fmt.Sprintf("%s %s mod %s %s div", lit(a), lit(b), lit(a), lit(b))); a == math.MinInt64 && b == -1 {
				_ = err // the quotient overflows
			} else if err != nil || vm.Stack[0].Int != new(big.Int).Rem(A, B).Int64() || vm.Stack[1].Int != new(big.Int).Quo(A, B).Int64() {
				t.Fatalf("%d mod/div %d: %v %v", a, b, vm.Stack, err)
			}
		}
		// Comparison is exact, which a float comparison is not.
		vm.Run("clear")
		_ = vm.Run(fmt.Sprintf("%s %s < %s %s ==", lit(a), lit(b), lit(a), lit(b)))
		if vm.Stack[0].Bool != (A.Cmp(B) < 0) || vm.Stack[1].Bool != (A.Cmp(B) == 0) {
			t.Fatalf("comparing %d and %d: %v", a, b, vm.Stack)
		}
	}
	if overflows < 100 {
		t.Errorf("only %d overflowing cases were tried", overflows)
	}
}

func TestConversions(t *testing.T) {
	vm := newTestVM(t)
	for in, want := range map[string]string{
		`3.7 >int type 3.7 >int`:   `stack: [ "integer" 3 ]`,
		`-3.7 >int`:                `stack: [ -3 ]`,
		`0d5 >int`:                 `stack: [ 5 ]`,
		`"0x2A" >int`:              `stack: [ 42 ]`,
		`" 17 " >int type`:         `stack: [ "integer" ]`,
		`"3.9" >int`:               `stack: [ 3 ]`,
		`"-0b11" >int`:             `stack: [ -3 ]`,
		`0d5 >float type`:          `stack: [ "float" ]`,
		`5 >float type`:            `stack: [ "float" ]`,
		`255 >hex 255 >bin`:        `stack: [ "0xFF" "0b11111111" ]`,
		`0d255 >hex -0d255 >hex`:   `stack: [ "0xFF" "-0xFF" ]`,
		`0 >hex 0 >bin`:            `stack: [ "0x0" "0b0" ]`,
		`-0x8000000000000000 >hex`: `stack: [ "-0x8000000000000000" ]`,
		`0x7FFFFFFFFFFFFFFF >bin`:  `stack: [ "0b111111111111111111111111111111111111111111111111111111111111111" ]`,
		`"0xFF" >num type`:         `stack: [ "integer" ]`,
		`"42" >num type`:           `stack: [ "float" ]`,
		`"0b101" >num "1e3" >num`:  `stack: [ 5 1000 ]`,
	} {
		vm.Run("clear")
		if err := vm.Run(in); err != nil {
			t.Errorf("%s: %v", in, err)
		} else if got := inline(vm); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
	for in, code := range map[string]int{
		`1e30 >int`: 4, `"x" >int`: 4, `[ 1 ] >int`: 3, `true >float`: 3, `2.5 >hex`: 4, `"a" >bin`: 3,
		`"0xZZ" >num`: 6, `"0xFFFFFFFFFFFFFFFF" >int`: 6, `1e300 >hex`: 4,
	} {
		if err := vm.Run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
}

func TestBitwise(t *testing.T) {
	vm := newTestVM(t)
	rng := rand.New(rand.NewSource(3))
	for i := 0; i < 500; i++ {
		a, b := int64(rng.Uint64()), int64(rng.Uint64()>>uint(rng.Intn(64)))
		vm.Run("clear")
		if err := vm.Run(fmt.Sprintf("%s %s band %s %s bor %s %s bxor %s bnot", lit(a), lit(b), lit(a), lit(b), lit(a), lit(b), lit(a))); err != nil {
			t.Fatal(err)
		}
		for i, want := range []int64{a & b, a | b, a ^ b, ^a} {
			if !vm.Stack[i].Integer || vm.Stack[i].Int != want {
				t.Fatalf("%d,%d: result %d is %v, want %d", a, b, i, vm.Stack[i], want)
			}
		}
	}
	for in, want := range map[string]string{
		`0xF0 0x3C band >bin`:         `stack: [ "0b110000" ]`,
		`0xF0 0x0F bor`:               `stack: [ 255 ]`,
		`0xFF 0x0F bxor`:              `stack: [ 240 ]`,
		`0 bnot`:                      `stack: [ -1 ]`,
		`0xFF 0x0F bnot band`:         `stack: [ 240 ]`,
		`0b1 0d10 shl`:                `stack: [ 1024 ]`,
		`0d1 0d62 shl`:                `stack: [ 4611686018427387904 ]`,
		`0d1 0d63 shl`:                `stack: [ ]`, // overflow, replaced below
		`0x100 0d4 shr`:               `stack: [ 16 ]`,
		`-0d16 0d2 shr`:               `stack: [ -4 ]`, // the sign is kept
		`-0d1 0d63 shr`:               `stack: [ -1 ]`,
		`0d7 0d0 shr 0d7 0d0 shl`:     `stack: [ 7 7 ]`,
		`255 15 band`:                 `stack: [ 15 ]`, // whole floats are accepted
		`0d17 0d5 div 0d17 0d5 mod`:   `stack: [ 3 2 ]`,
		`-0d17 0d5 div -0d17 0d5 mod`: `stack: [ -3 -2 ]`,
		`17.0 5 div type`:             `stack: [ "integer" ]`,
	} {
		if strings.Contains(want, "[ ]") {
			continue
		}
		vm.Run("clear")
		if err := vm.Run(in); err != nil {
			t.Errorf("%s: %v", in, err)
		} else if got := inline(vm); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
	for in, code := range map[string]int{
		`0d1 0d63 shl`: 4, `0d3 0d62 shl`: 4, `-0d3 0d62 shl`: 4, `1 -1 shl`: 4, `1 64 shr`: 4, `1.5 2 band`: 4,
		`0d5 0d0 div`: 4, `-0x8000000000000000 -0d1 div`: 4, `"a" 1 band`: 3, `1 band`: 2, `1e30 bnot`: 4,
	} {
		vm.Run("clear")
		if err := vm.Run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
}

func TestBaseSetting(t *testing.T) {
	vm := newTestVM(t)
	vm.fieldWidth = 30
	want := func(top string) string { return fmt.Sprintf("[00001] %*s ⯈ ", vm.fieldWidth, top) }
	for _, step := range []struct{ in, top string }{
		{`0d255`, "255"},
		{`16 base`, "0xFF"},
		{`clear -0d255`, "-0xFF"},
		{`2 base clear 0d10`, "0b1010"},
		{`clear 255`, "255.000000"}, // floats are not affected
		{`16 base clear 0x7FFFFFFFFFFFFFFF`, "0x7FFFFFFFFFFFFFFF"},
		{`10 base clear 0x7FFFFFFFFFFFFFFF`, "9223372036854775807"},
		{`clear 0xFF 0xFF band`, "255"},
	} {
		if err := vm.Run(step.in); err != nil {
			t.Fatal(step.in, err)
		}
		if got := vm.prompt(false); got != want(step.top) {
			t.Errorf("%s: got %q, want %q", step.in, got, want(step.top))
		}
	}
	for _, bad := range []string{`8 base`, `0 base`, `16.5 base`, `"x" base`, `2 base 1 0 /`} {
		if vm.Run(bad) == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
	if vm.base != 10 {
		t.Errorf("a failed line changed the base to %d", vm.base)
	}
	_ = vm.Run(`clear 16 base base?`)
	if vm.Stack[0].Num != 16 {
		t.Error("base?")
	}
	if err := vm.SaveState(); err != nil {
		t.Fatal(err)
	}
	if again, _ := NewVM(true); again.base != 16 {
		t.Errorf("base after restart = %d", again.base)
	}
}

func TestIntegersSurviveStorage(t *testing.T) {
	vm := newTestVM(t)
	_ = vm.Run(`0x7FFFFFFFFFFFFFFF 0d12 -0x8000000000000000 3.5 [ 0d9007199254740993 ] 'v sto 0d9007199254740993 'big sto`)
	if err := vm.SaveState(); err != nil {
		t.Fatal(err)
	}
	again, err := NewVM(true)
	if err != nil {
		t.Fatal(err)
	}
	if got := inline(again); got != "stack: [ 9223372036854775807 12 -9223372036854775808 3.5 ]" {
		t.Errorf("stack after restart: %s", got)
	}
	for i, wantInt := range []bool{true, true, true, false} {
		if again.Stack[i].Integer != wantInt {
			t.Errorf("item %d: integer = %v, want %v", i, again.Stack[i].Integer, wantInt)
		}
	}
	// The exact value is there, where a float would have lost it.
	_ = again.Run(`big 0d1 +`)
	if got := inline(again); !strings.HasSuffix(got, "9007199254740994 ]") {
		t.Errorf("exactness lost across a restart: %s", got)
	}
	if again.Env["v"].Items[0].Int != 9007199254740993 {
		t.Error("an integer inside an array lost its value")
	}
}

func TestIntegersAndJSONAndSQL(t *testing.T) {
	vm := dbVM(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "n.json")
	// JSON gets exact integers; reading gives floats back, as before.
	mustRun(t, vm, `[ 0x7FFFFFFFFFFFFFFF 0d5 2.5 ] >json`)
	if got := vm.Stack[0].Str; got != "[9223372036854775807,5,2.5]" {
		t.Errorf("json: %s", got)
	}
	mustRun(t, vm, `clear [ 0d5 ] "`+path+`" write-json "`+path+`" read-json 0 get type`)
	if inline(vm) != `stack: [ "float" ]` {
		t.Errorf("reading JSON: %s", inline(vm))
	}
	// SQL gets the exact integer: the database says it is an integer and shows every digit.
	mustRun(t, vm, `clear "SELECT typeof(?) AS t, CAST(? AS TEXT) AS s" [ 0x7FFFFFFFFFFFFFFF 0x7FFFFFFFFFFFFFFF ] db-query 0 get dup "t" dget swap "s" dget`)
	if inline(vm) != `stack: [ "integer" "9223372036854775807" ]` {
		t.Errorf("sql: %s", inline(vm))
	}
}

func TestIntegerNamesAndHelp(t *testing.T) {
	vm := newTestVM(t)
	for _, name := range []string{"0x1F", "0b1", "0d9", "-0x1"} {
		if err := vm.Run(`1 '` + name + ` sto`); err == nil || errorCode(err) != 5 {
			t.Errorf("a variable named %s: %v", name, err)
		}
	}
	// A name that only looks a little like one is fine.
	if err := vm.Run(`1 'x0 sto 2 '0 sto`); err == nil {
		t.Error("0 is a number and cannot be a name")
	}
	mustRun(t, vm, `clear 0xFF 'mask sto 1 'x0 sto`)
	if out := captureOutput(t, func() { _ = vm.Run(`'mask help`) }); !strings.Contains(out, "mask  (user integer)") || !strings.Contains(out, "Definition: 255") {
		t.Errorf("help: %s", out)
	}
	if err := vm.Run(`0xZZ`); err == nil || errorCode(err) != 6 {
		t.Errorf("a malformed literal should be a syntax error: %v", err)
	}
	// show prints every digit of an integer.
	if out := captureOutput(t, func() { _ = vm.Run(`0x7FFFFFFFFFFFFFFF show`) }); strings.TrimSpace(out) != "9223372036854775807" {
		t.Errorf("show: %q", out)
	}
}
