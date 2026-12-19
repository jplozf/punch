package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxStringLen = 10_000_000 // bytes produced by repeat

// nativeWord is a word that takes a fixed list of arguments and returns one value.
type nativeWord struct {
	effect, summary string
	args            string // one letter per argument: s=string n=number a=array ?=any
	fn              func(a []Value) (Value, error)
}

func str(s string) Value   { return Value{Kind: KindString, Str: s} }
func num(n int) Value      { return Value{Kind: KindNumber, Num: float64(n)} }
func boolean(b bool) Value { return Value{Kind: KindBool, Bool: b} }

var stringWords = map[string]nativeWord{
	"upper": {"( s -- S )", "Convert to upper case", "s", func(a []Value) (Value, error) {
		return str(strings.ToUpper(a[0].Str)), nil
	}},
	"lower": {"( S -- s )", "Convert to lower case", "s", func(a []Value) (Value, error) {
		return str(strings.ToLower(a[0].Str)), nil
	}},
	"trim": {"( s -- s' )", "Remove surrounding white space", "s", func(a []Value) (Value, error) {
		return str(strings.TrimSpace(a[0].Str)), nil
	}},
	"reverse": {"( s -- s' )", "Reverse the characters", "s", func(a []Value) (Value, error) {
		r := []rune(a[0].Str)
		slices.Reverse(r)
		return str(string(r)), nil
	}},
	"split": {"( s sep -- arr )", `Split at sep ("" gives characters)`, "ss", func(a []Value) (Value, error) {
		items := []Value{}
		for _, part := range strings.Split(a[0].Str, a[1].Str) {
			items = append(items, str(part))
		}
		return Value{Kind: KindArray, Items: items}, nil
	}},
	"join": {"( arr sep -- s )", "Join array items with sep", "as", func(a []Value) (Value, error) {
		parts := make([]string, len(a[0].Items))
		for i, item := range a[0].Items {
			parts[i] = item.Display()
		}
		return str(strings.Join(parts, a[1].Str)), nil
	}},
	"replace": {"( s old new -- s' )", "Replace every old with new", "sss", func(a []Value) (Value, error) {
		return str(strings.ReplaceAll(a[0].Str, a[1].Str, a[2].Str)), nil
	}},
	"contains": {"( s sub -- bool )", "True if s contains sub", "ss", func(a []Value) (Value, error) {
		return boolean(strings.Contains(a[0].Str, a[1].Str)), nil
	}},
	"starts": {"( s pre -- bool )", "True if s starts with pre", "ss", func(a []Value) (Value, error) {
		return boolean(strings.HasPrefix(a[0].Str, a[1].Str)), nil
	}},
	"ends": {"( s suf -- bool )", "True if s ends with suf", "ss", func(a []Value) (Value, error) {
		return boolean(strings.HasSuffix(a[0].Str, a[1].Str)), nil
	}},
	"find": {"( s sub -- idx )", "Position of sub in s, or -1", "ss", func(a []Value) (Value, error) {
		i := strings.Index(a[0].Str, a[1].Str)
		if i > 0 {
			i = utf8.RuneCountInString(a[0].Str[:i]) // count characters, not bytes
		}
		return num(i), nil
	}},
	"substr": {"( s start end -- s' )", "Characters from start up to end", "snn", func(a []Value) (Value, error) {
		r := []rune(a[0].Str)
		var bounds [2]int
		for i, v := range a[1:] {
			n := v.Num
			if n < 0 {
				n += float64(len(r)) // negative positions count from the end
			}
			if n != math.Trunc(n) || !(n >= 0 && n <= float64(len(r))) {
				return Value{}, fmt.Errorf("substr position %v is invalid for length %d", v.Num, len(r))
			}
			bounds[i] = int(n)
		}
		if bounds[0] > bounds[1] {
			return Value{}, fmt.Errorf("substr start is after end")
		}
		return str(string(r[bounds[0]:bounds[1]])), nil
	}},
	"repeat": {"( s n -- s' )", "Repeat s n times", "sn", func(a []Value) (Value, error) {
		s, n := a[0].Str, a[1].Num
		if n != math.Trunc(n) || !(n >= 0 && n <= maxStringLen) || float64(len(s))*n > maxStringLen {
			return Value{}, fmt.Errorf("repeat needs a count of 0 or more and a result under %d bytes", maxStringLen)
		}
		return str(strings.Repeat(s, int(n))), nil
	}},
	">str": {"( val -- s )", "Convert any value to a string", "?", func(a []Value) (Value, error) {
		return str(a[0].Display()), nil
	}},
	">num": {"( s -- n )", "Parse a string as a number", "s", func(a []Value) (Value, error) {
		text := strings.TrimSpace(a[0].Str)
		if lit, ok, err := parseIntegerLiteral(text); ok {
			return lit, err
		}
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return Value{}, fmt.Errorf("%q is not a number", a[0].Str)
		}
		return Value{Kind: KindNumber, Num: n}, nil
	}},
}

// nativeWords can be overridden by a user definition of the same name.
var nativeWords = map[string]nativeWord{}

func register(category string, words map[string]nativeWord) {
	for name, w := range words {
		nativeWords[name] = w
		builtinDocs[name] = wordDoc{category, w.effect, w.summary}
	}
}

func init() { register("String", stringWords) }

func (vm *VM) runNativeWord(name string, w nativeWord) error {
	return vm.applyWord(name, w.effect, w.args, w.fn)
}

// applyWord takes the arguments of a word off the stack, checks their types
// (s string, n number, a array, ? anything), calls fn and pushes its result.
func (vm *VM) applyWord(name, effect, argKinds string, fn func([]Value) (Value, error)) error {
	kinds := map[byte]ValueKind{'s': KindString, 'n': KindNumber, 'a': KindArray}
	first := len(vm.Stack) - len(argKinds)
	if first < 0 {
		return fmt.Errorf("stack underflow")
	}
	args := vm.Stack[first:]
	for i, v := range args {
		if want, typed := kinds[argKinds[i]]; typed && v.Kind != want {
			return fmt.Errorf("%s expects %s", name, effect)
		}
	}
	res, err := fn(args)
	if err != nil {
		return err
	}
	vm.Stack = vm.Stack[:first]
	if res.Kind != nothing.Kind {
		vm.Stack = append(vm.Stack, res)
	}
	return nil
}
