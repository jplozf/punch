package main

// The "show" word: the top of the stack in full.

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/chzyer/readline"
)

const maxShowItems = 10000 // longer arrays and dicts are cut, with a note

func screenWidth() int {
	if w := readline.GetScreenWidth(); w > 20 {
		return w
	}
	return 80
}

func showNumber(n float64) string {
	if a := math.Abs(n); !math.IsInf(a, 0) && (a >= 1e21 || (a != 0 && a < 1e-6)) {
		return strconv.FormatFloat(n, 'g', -1, 64)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// formatFull renders a value completely. What fits in width stays on one
// line; longer arrays are wrapped and dicts get one entry per line.
func formatFull(v Value, width int) string {
	limit := width - 1 // keep the last column free so the terminal does not wrap early
	switch v.Kind {
	case KindNumber:
		if v.Integer {
			return v.String()
		}
		return showNumber(v.Num)
	case KindBlock:
		if text := v.String(); len(text) <= limit {
			return text
		}
		return "{\n" + strings.Join(layout(v.Tokens, 2), "\n") + "\n}"
	case KindArray:
		if text := v.String(); len(text) <= limit {
			return text
		}
		items, more := make([]string, 0, len(v.Items)), len(v.Items)-maxShowItems
		for i, item := range v.Items {
			if i == maxShowItems {
				break
			}
			items = append(items, item.String())
		}
		lines := append([]string{"["}, wrapWidth(items, 2, limit)...)
		if more > 0 {
			lines = append(lines, fmt.Sprintf("  ... and %d more items", more))
		}
		return strings.Join(append(lines, "]"), "\n")
	case KindDict:
		if text := v.String(); len(text) <= limit {
			return text
		}
		keys := make([]string, 0, len(v.Entries))
		for k := range v.Entries {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		lines := []string{"{"}
		for i, k := range keys {
			if i == maxShowItems {
				lines = append(lines, fmt.Sprintf("  ... and %d more entries", len(keys)-maxShowItems))
				break
			}
			comma := ","
			if i == len(keys)-1 {
				comma = ""
			}
			lines = append(lines, fmt.Sprintf("  %q: %s%s", k, v.Entries[k].String(), comma))
		}
		return strings.Join(append(lines, "}"), "\n")
	}
	return v.String() // strings, booleans and symbols are shown as they are; the terminal wraps them
}

// typeNames are the names `type` returns. All numbers are floating point.
var typeNames = map[ValueKind]string{
	KindNumber: "float",
	KindString: "string",
	KindBool:   "boolean",
	KindBlock:  "code",
	KindSymbol: "symbol",
	KindArray:  "array",
	KindDict:   "dict",
}

func init() {
	register("Data", map[string]nativeWord{
		"type": {"( x -- s )", "Type of the top item: float, integer, string, boolean, code, symbol, array or dict", "?", func(a []Value) (Value, error) {
			return str(typeName(a[0])), nil
		}},
	})
	register("Stack", map[string]nativeWord{
		"show": {"( x -- x )", "Print the top item in full, and keep it", "?", func(a []Value) (Value, error) {
			err := yellowOutput(func() error {
				fmt.Println(formatFull(a[0], screenWidth()))
				return nil
			})
			return a[0], err
		}},
	})
}
