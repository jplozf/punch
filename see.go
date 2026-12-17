package main

// The "see" word: shows a definition with indentation.

import (
	"fmt"
	"strings"
)

const seeWidth = 60 // a block this short stays on one line

// controlWords end a line: they consume the blocks just before them.
var controlWords = map[string]bool{
	"if": true, "ifelse": true, "while": true, "times": true,
	"each": true, "map": true, "filter": true, "reduce": true, "exec": true,
}

func isBlockToken(tok string) bool {
	return len(tok) >= 2 && tok[0] == '{' && tok[len(tok)-1] == '}' && tok != "{:}"
}

func isArrayToken(tok string) bool {
	return len(tok) >= 2 && tok[0] == '[' && tok[len(tok)-1] == ']'
}

// inner returns the tokens inside a block or array literal.
func inner(tok string) []string {
	toks, _ := Tokenize(tok[1 : len(tok)-1])
	return toks
}

// flat renders a token on one line with single spaces.
func flat(tok string) string {
	if !isBlockToken(tok) && !isArrayToken(tok) {
		return tok
	}
	parts := []string{string(tok[0])}
	for _, t := range inner(tok) {
		parts = append(parts, flat(t))
	}
	return strings.Join(append(parts, string(tok[len(tok)-1])), " ")
}

// layout arranges tokens in lines. Every block starts a new line, short ones
// stay whole, long ones are opened and indented. Control words stay on the
// line of the block they apply to and end it.
func layout(tokens []string, indent int) []string {
	pad := strings.Repeat(" ", indent)
	var lines []string
	cur := ""
	flush := func() {
		if cur != "" {
			lines = append(lines, pad+cur)
			cur = ""
		}
	}
	for _, tok := range tokens {
		switch {
		case isBlockToken(tok) || isArrayToken(tok):
			flush()
			if text := flat(tok); indent+len(text) <= seeWidth {
				cur = text
				break
			}
			lines = append(lines, pad+tok[:1])
			if isArrayToken(tok) {
				lines = append(lines, wrap(inner(tok), indent+2)...)
			} else {
				lines = append(lines, layout(inner(tok), indent+2)...)
			}
			cur = tok[len(tok)-1:]
		case cur == "":
			cur = tok
		default:
			cur += " " + tok
		}
		if controlWords[tok] {
			flush()
		}
	}
	flush()
	return lines
}

func wrap(tokens []string, indent int) []string { return wrapWidth(tokens, indent, seeWidth) }

// wrapWidth fills lines with tokens up to the given line width.
func wrapWidth(tokens []string, indent, width int) []string {
	pad := strings.Repeat(" ", indent)
	var lines []string
	cur := ""
	for _, tok := range tokens {
		tok = flat(tok)
		if cur != "" && indent+len(cur)+1+len(tok) > width {
			lines = append(lines, pad+cur)
			cur = ""
		}
		if cur != "" {
			cur += " "
		}
		cur += tok
	}
	if cur != "" {
		lines = append(lines, pad+cur)
	}
	return lines
}

// See prints how name is defined. It returns an error if there is no such word.
func (vm *VM) See(name string) error {
	_, overridden := vm.Env[name]
	if doc, ok := builtinDocs[name]; ok && !(overridable(name) && overridden) {
		fmt.Printf("%s  %s  [%s]\n  %s\n  (built-in word, nothing to show)\n", name, doc.Effect, doc.Category, doc.Summary)
		return nil
	}
	val, ok := vm.Env[name]
	if !ok {
		return fmt.Errorf("undefined variable %q", name)
	}
	if desc := vm.Docs[name]; desc != "" {
		fmt.Printf("# %s\n", desc)
	}
	if src, ok := vm.Sources[name]; ok {
		fmt.Printf("# from %s\n", shortPath(src))
	}
	store := " '" + name + " sto"
	if val.Kind != KindBlock {
		fmt.Println(val.String() + store)
		return nil
	}
	if text := flat("{" + strings.Join(val.Tokens, " ") + "}"); len(text)+len(store) <= seeWidth {
		fmt.Println(text + store)
		return nil
	}
	fmt.Println("{")
	for _, line := range layout(val.Tokens, 2) {
		fmt.Println(line)
	}
	fmt.Println("}" + store)
	return nil
}
