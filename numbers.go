package main

// Integers. A number is a 64-bit float unless it was written with a 0d, 0b or
// 0x prefix (or made by one of the integer words): then it is also a 64-bit
// integer, which stays exact. Integer is only a flag on a number, so every word
// that takes a number takes an integer too.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	defaultBase = 10
	two63       = 9.223372036854775808e18 // 2^63, as a float
)

var (
	errOverflow = errors.New("integer overflow (integers are 64-bit)")
	errUseFloat = errors.New("not an integer operation") // tells arith to do it with floats
)

// integer makes an integer value.
func integer(i int64) Value {
	return Value{Kind: KindNumber, Num: float64(i), Integer: true, Int: i}
}

// typeName is the name that type gives to a value.
func typeName(v Value) string {
	if v.Kind == KindNumber && v.Integer {
		return "integer"
	}
	return typeNames[v.Kind]
}

// ---- literals ----

// parseIntegerLiteral reads 0d (decimal), 0b (binary) and 0x (hexadecimal)
// numbers, with an optional sign and _ between digits: -0xFF, 0b1010_0101.
// ok is false when tok does not look like one; err says what is wrong with a
// number that does.
func parseIntegerLiteral(tok string) (v Value, ok bool, err error) {
	s, neg := tok, false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg, s = s[0] == '-', s[1:]
	}
	if len(s) < 2 || s[0] != '0' {
		return Value{}, false, nil
	}
	base, kind := 0, ""
	switch s[1] {
	case 'x', 'X':
		base, kind = 16, "hexadecimal"
	case 'b', 'B':
		base, kind = 2, "binary"
	case 'd', 'D':
		base, kind = 10, "decimal"
	default:
		return Value{}, false, nil
	}
	digits := s[2:]
	for _, r := range digits {
		if !(r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return Value{}, false, nil // something else entirely, such as a word
		}
	}
	bad := func(why string) (Value, bool, error) {
		return Value{}, true, fmt.Errorf("bad number %s: %s", tok, why)
	}
	if digits == "" {
		return bad("no digits after " + s[:2])
	}
	if digits[0] == '_' || digits[len(digits)-1] == '_' || strings.Contains(digits, "__") {
		return bad("an underscore must separate two digits")
	}
	clean := strings.ReplaceAll(digits, "_", "")
	for _, r := range clean {
		d := digitValue(r)
		if d < 0 || d >= base {
			return bad(fmt.Sprintf("%q is not a %s digit", r, kind))
		}
	}
	mag, perr := strconv.ParseUint(clean, base, 64)
	tooBig := func() (Value, bool, error) {
		return bad("too big, integers are 64-bit signed (from -9223372036854775808 to 9223372036854775807)")
	}
	if perr != nil {
		return tooBig()
	}
	switch {
	case neg && mag > 1<<63, !neg && mag > math.MaxInt64:
		return tooBig()
	case neg:
		return integer(int64(-mag)), true, nil // two's complement: also right for -2^63
	}
	return integer(int64(mag)), true, nil
}

func digitValue(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	case r >= 'A' && r <= 'F':
		return int(r-'A') + 10
	}
	return -1
}

// formatInt writes an integer in base 2, 10 or 16: 255, 0xFF, 0b11111111.
func formatInt(i int64, base int) string {
	prefix := ""
	switch base {
	case 16:
		prefix = "0x"
	case 2:
		prefix = "0b"
	default:
		return strconv.FormatInt(i, 10)
	}
	mag := uint64(i)
	sign := ""
	if i < 0 {
		mag, sign = -mag, "-"
	}
	return sign + prefix + strings.ToUpper(strconv.FormatUint(mag, base))
}

// ---- conversions ----

// wholeInt takes a whole number, integer or float, as an int64.
func wholeInt(v Value, word string) (int64, error) {
	if v.Kind != KindNumber {
		return 0, fmt.Errorf("%s expects a number, not a %s", word, typeName(v))
	}
	if v.Integer {
		return v.Int, nil
	}
	if v.Num != math.Trunc(v.Num) || v.Num < -two63 || v.Num >= two63 {
		return 0, fmt.Errorf("%s needs a whole number, got %s", word, showNumber(v.Num))
	}
	return int64(v.Num), nil
}

func floatToInteger(f float64) (Value, error) {
	t := math.Trunc(f)
	if math.IsNaN(t) || t < -two63 || t >= two63 {
		return Value{}, fmt.Errorf("%s is out of range for an integer", showNumber(f))
	}
	return integer(int64(t)), nil
}

// ---- arithmetic that keeps integers exact ----

func addInt(a, b int64) (int64, error) {
	c := a + b
	if (a > 0 && b > 0 && c < 0) || (a < 0 && b < 0 && c >= 0) {
		return 0, errOverflow
	}
	return c, nil
}

func subInt(a, b int64) (int64, error) {
	c := a - b
	if (b > 0 && c > a) || (b < 0 && c < a) {
		return 0, errOverflow
	}
	return c, nil
}

func mulInt(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	c := a * b
	if c/b != a || (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
		return 0, errOverflow
	}
	return c, nil
}

func modInt(a, b int64) (int64, error) { return a % b, nil } // b is not 0: checked before

// powInt raises to a non-negative power by squaring; a negative power is a float.
func powInt(a, b int64) (int64, error) {
	if b < 0 {
		return 0, errUseFloat
	}
	result := int64(1)
	var err error
	for ; b > 0; b >>= 1 {
		if b&1 == 1 {
			if result, err = mulInt(result, a); err != nil {
				return 0, err
			}
		}
		if b > 1 {
			if a, err = mulInt(a, a); err != nil {
				return 0, err
			}
		}
	}
	return result, nil
}

// arith does an operation on integers if both operands are, and on floats if not.
func (vm *VM) arith(intFn func(a, b int64) (int64, error), floatFn func(a, b float64) float64) error {
	b, err := vm.Pop()
	if err != nil {
		return err
	}
	a, err := vm.Pop()
	if err != nil {
		return err
	}
	if a.Kind != KindNumber || b.Kind != KindNumber {
		return fmt.Errorf("numeric operation requires two numbers")
	}
	if a.Integer && b.Integer {
		r, err := intFn(a.Int, b.Int)
		if err == nil {
			vm.Push(integer(r))
			return nil
		}
		if !errors.Is(err, errUseFloat) {
			return err
		}
	}
	vm.Push(Value{Kind: KindNumber, Num: floatFn(a.Num, b.Num)})
	return nil
}

// numbersEqual compares exactly when integers are involved.
func numbersEqual(a, b Value) bool {
	switch {
	case a.Integer && b.Integer:
		return a.Int == b.Int
	case a.Integer:
		return floatEqualsInt(b.Num, a.Int)
	case b.Integer:
		return floatEqualsInt(a.Num, b.Int)
	}
	return a.Num == b.Num
}

func floatEqualsInt(f float64, i int64) bool {
	return f == math.Trunc(f) && f >= -two63 && f < two63 && int64(f) == i
}

// ---- words ----

func init() {
	register("Math", map[string]nativeWord{
		">int": {"( x -- n )", `Make an integer of a number (cutting off decimals) or of a string such as "0x2A"`, "?", func(a []Value) (Value, error) {
			v := a[0]
			switch v.Kind {
			case KindNumber:
				if v.Integer {
					return v, nil
				}
				return floatToInteger(v.Num)
			case KindString:
				s := strings.TrimSpace(v.Str)
				if lit, ok, err := parseIntegerLiteral(s); ok {
					return lit, err
				}
				if i, err := strconv.ParseInt(s, 10, 64); err == nil {
					return integer(i), nil
				}
				f, err := strconv.ParseFloat(s, 64)
				if err != nil {
					return Value{}, fmt.Errorf("%q is not a number", v.Str)
				}
				return floatToInteger(f)
			}
			return Value{}, fmt.Errorf(">int expects a number or a string, not a %s", typeName(v))
		}},
		">float": {"( n -- x )", "Make a float of an integer", "?", func(a []Value) (Value, error) {
			if a[0].Kind != KindNumber {
				return Value{}, fmt.Errorf(">float expects a number, not a %s", typeName(a[0]))
			}
			return Value{Kind: KindNumber, Num: a[0].Num}, nil
		}},
		">hex": {"( n -- s )", `A whole number as text in hexadecimal, such as "0xFF"`, "?", func(a []Value) (Value, error) {
			i, err := wholeInt(a[0], ">hex")
			return str(formatInt(i, 16)), err
		}},
		">bin": {"( n -- s )", `A whole number as text in binary, such as "0b1010"`, "?", func(a []Value) (Value, error) {
			i, err := wholeInt(a[0], ">bin")
			return str(formatInt(i, 2)), err
		}},
		"band": {"( a b -- a&b )", "Bitwise and", "??", bitwise(func(a, b int64) (int64, error) { return a & b, nil })},
		"bor":  {"( a b -- a|b )", "Bitwise or", "??", bitwise(func(a, b int64) (int64, error) { return a | b, nil })},
		"bxor": {"( a b -- a^b )", "Bitwise exclusive or", "??", bitwise(func(a, b int64) (int64, error) { return a ^ b, nil })},
		"bnot": {"( a -- ~a )", "Bitwise not: every bit flipped", "?", func(a []Value) (Value, error) {
			i, err := wholeInt(a[0], "bnot")
			return integer(^i), err
		}},
		"shl": {"( a n -- a<<n )", "Shift left by n bits (0 to 63); an error if bits would be lost", "??", bitwise(func(a, n int64) (int64, error) {
			if n < 0 || n > 63 {
				return 0, fmt.Errorf("shl: the shift count must be from 0 to 63")
			}
			if r := a << n; r>>n == a {
				return r, nil
			}
			return 0, errOverflow
		})},
		"shr": {"( a n -- a>>n )", "Shift right by n bits (0 to 63), keeping the sign", "??", bitwise(func(a, n int64) (int64, error) {
			if n < 0 || n > 63 {
				return 0, fmt.Errorf("shr: the shift count must be from 0 to 63")
			}
			return a >> n, nil
		})},
		"div": {"( a b -- q )", "Integer division, cutting off the decimals; mod gives the rest", "??", bitwise(func(a, b int64) (int64, error) {
			if b == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			if a == math.MinInt64 && b == -1 {
				return 0, errOverflow
			}
			return a / b, nil
		})},
	})
	registerVM("System", map[string]vmWord{
		"base": {"( n -- )", "Show integers in the prompt in base 2, 10 or 16 (default 10)", "n", func(vm *VM, a []Value) (Value, error) {
			if n := a[0].Num; n != 2 && n != 10 && n != 16 {
				return Value{}, fmt.Errorf("base must be 2, 10 or 16")
			}
			vm.base = int(a[0].Num)
			return nothing, nil
		}},
		"base?": {"( -- n )", "Push the base in which the prompt shows integers", "", func(vm *VM, _ []Value) (Value, error) {
			return num(vm.base), nil
		}},
	})
}

// bitwise makes a word for two whole numbers that gives an integer.
func bitwise(op func(a, b int64) (int64, error)) func([]Value) (Value, error) {
	return func(a []Value) (Value, error) {
		x, err := wholeInt(a[0], "integer operation")
		if err != nil {
			return Value{}, err
		}
		y, err := wholeInt(a[1], "integer operation")
		if err != nil {
			return Value{}, err
		}
		r, err := op(x, y)
		if err != nil {
			return Value{}, err
		}
		return integer(r), nil
	}
}
