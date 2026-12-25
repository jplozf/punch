package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/chzyer/readline"
)

// majorVersion is bumped by hand.
const majorVersion = 0

// Set at build time with -ldflags "-X main.name=value" (see Makefile).
var (
	commitCount = "0"
	commitHash  = "dev"
)

// version returns "vN.n-abcdef": major version, commit count, short commit hash.
func version() string {
	return fmt.Sprintf("v%d.%s-%s", majorVersion, commitCount, commitHash)
}

func init() {
	register("System", map[string]nativeWord{
		"version": {"( -- s )", "Push the version string, such as v0.42-1a2b3c", "", func([]Value) (Value, error) {
			return str(version()), nil
		}},
	})
}

// ValueKind identifies the dynamic type on the stack.
type ValueKind string

const (
	KindNumber ValueKind = "number"
	KindString ValueKind = "string"
	KindBool   ValueKind = "bool"
	KindBlock  ValueKind = "block"
	KindSymbol ValueKind = "symbol"
	KindArray  ValueKind = "array"
	KindDict   ValueKind = "dict"
)

// Value is a JSON-serializable stack item.
type Value struct {
	Kind    ValueKind        `json:"kind"`
	Num     float64          `json:"num,omitempty"`
	Integer bool             `json:"integer,omitempty"` // a number that is also a 64-bit integer
	Int     int64            `json:"int,omitempty"`
	Str     string           `json:"str,omitempty"`
	Bool    bool             `json:"bool,omitempty"`
	Tokens  []string         `json:"tokens,omitempty"`
	Items   []Value          `json:"items,omitempty"`
	Entries map[string]Value `json:"entries,omitempty"`
}

func (v Value) String() string {
	switch v.Kind {
	case KindNumber:
		if v.Integer {
			return strconv.FormatInt(v.Int, 10)
		}
		return strconv.FormatFloat(v.Num, 'f', -1, 64)
	case KindString:
		return fmt.Sprintf("%q", v.Str)
	case KindBool:
		return strconv.FormatBool(v.Bool)
	case KindBlock:
		return "{ " + strings.Join(v.Tokens, " ") + " }"
	case KindSymbol:
		return "'" + v.Str
	case KindArray:
		parts := make([]string, len(v.Items))
		for i, item := range v.Items {
			parts[i] = item.String()
		}
		return "[ " + strings.Join(parts, " ") + " ]"
	case KindDict:
		if len(v.Entries) == 0 {
			return "{:}"
		}
		ks := make([]string, 0, len(v.Entries))
		for k := range v.Entries {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		parts := make([]string, len(ks))
		for i, k := range ks {
			parts[i] = fmt.Sprintf("%q: %s", k, v.Entries[k].String())
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	default:
		return "<unknown>"
	}
}

// Display returns the unquoted representation for print, println, and format.
func (v Value) Display() string {
	if v.Kind == KindString {
		return v.Str
	}
	return v.String()
}

// MarshalJSON stores NaN and ±Inf, which JSON numbers cannot express, as text.
func (v Value) MarshalJSON() ([]byte, error) {
	type plain Value
	out := struct {
		plain
		Special string `json:"special,omitempty"`
	}{plain: plain(v)}
	if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
		out.Special = strconv.FormatFloat(v.Num, 'g', -1, 64)
		out.Num = 0
	}
	return json.Marshal(out)
}

// UnmarshalJSON reverses MarshalJSON.
func (v *Value) UnmarshalJSON(data []byte) error {
	type plain Value
	var in struct {
		plain
		Special string `json:"special"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	*v = Value(in.plain)
	if v.Integer {
		v.Num = float64(v.Int)
	}
	if in.Special != "" {
		n, err := strconv.ParseFloat(in.Special, 64)
		if err != nil {
			return err
		}
		v.Num = n
	}
	return nil
}

const (
	maxDepth    = 10000      // nested blocks / imports
	maxRangeLen = 10_000_000 // elements produced by range
	maxUndo     = 100
)

var (
	errExit        = errors.New("exit")
	errInterrupted = errors.New("interrupted")
	errDepth       = fmt.Errorf("recursion limit exceeded (%d levels)", maxDepth)
)

type wordDoc struct {
	Category string
	Effect   string
	Summary  string
}

// constants are built-in values that a user variable of the same name overrides.
var constants = map[string]float64{"pi": math.Pi, "e": math.E}

// mathFuncs, like constants, can be overridden by a user definition of the same name.
var mathFuncs = map[string]func(float64) float64{
	"tan": math.Tan, "asin": math.Asin, "acos": math.Acos, "atan": math.Atan,
	"exp": math.Exp, "ln": math.Log, "log": math.Log10, "log2": math.Log2,
}

// checkDomain rejects arguments for which a math function has no finite real value.
func checkDomain(name string, x float64) error {
	switch name {
	case "asin", "acos":
		if x < -1 || x > 1 {
			return fmt.Errorf("%s needs a number between -1 and 1", name)
		}
	case "ln", "log", "log2":
		if x <= 0 {
			return fmt.Errorf("%s needs a positive number", name)
		}
	}
	return nil
}

func overridable(name string) bool {
	_, isConst := constants[name]
	_, isFunc := mathFuncs[name]
	_, isNative := nativeWords[name]
	_, isVM := vmWords[name]
	return isConst || isFunc || isNative || isVM || name == "atan2" || name == "edit"
}

var builtinDocs = map[string]wordDoc{
	// Arithmetic & Math
	"+":    {"Math", "( a b -- a+b )", "Add two numbers"},
	"-":    {"Math", "( a b -- a-b )", "Subtract top number from second"},
	"*":    {"Math", "( a b -- a*b )", "Multiply two numbers"},
	"/":    {"Math", "( a b -- a/b )", "Divide second number by top"},
	"mod":  {"Math", "( a b -- a%b )", "Floating-point remainder of a / b"},
	"pow":  {"Math", "( base exp -- base^exp )", "Raise base to exponent"},
	"sqrt": {"Math", "( x -- √x )", "Square root of x"},
	"sin":  {"Math", "( rad -- sin(rad) )", "Sine of angle in radians"},
	"cos":  {"Math", "( rad -- cos(rad) )", "Cosine of angle in radians"},

	"tan":   {"Math", "( rad -- tan(rad) )", "Tangent of angle in radians"},
	"asin":  {"Math", "( x -- rad )", "Arc sine, in radians"},
	"acos":  {"Math", "( x -- rad )", "Arc cosine, in radians"},
	"atan":  {"Math", "( x -- rad )", "Arc tangent, in radians"},
	"atan2": {"Math", "( y x -- rad )", "Angle of the point (x, y), in radians"},
	"exp":   {"Math", "( x -- e^x )", "e raised to x"},
	"ln":    {"Math", "( x -- ln(x) )", "Natural logarithm"},
	"log":   {"Math", "( x -- log10(x) )", "Base-10 logarithm"},
	"log2":  {"Math", "( x -- log2(x) )", "Base-2 logarithm"},
	"pi":    {"Math", "( -- π )", "Push pi (3.14159...)"},
	"e":     {"Math", "( -- e )", "Push Euler's number (2.71828...)"},

	// Comparisons & Logic
	"<":     {"Logic", "( a b -- bool )", "True if a < b"},
	"<=":    {"Logic", "( a b -- bool )", "True if a <= b"},
	">":     {"Logic", "( a b -- bool )", "True if a > b"},
	">=":    {"Logic", "( a b -- bool )", "True if a >= b"},
	"==":    {"Logic", "( a b -- bool )", "True if a and b have equal type and value"},
	"!=":    {"Logic", "( a b -- bool )", "True if a and b differ in type or value"},
	"and":   {"Logic", "( p q -- bool )", "Logical AND of two booleans"},
	"or":    {"Logic", "( p q -- bool )", "Logical OR of two booleans"},
	"not":   {"Logic", "( p -- !p )", "Logical negation of a boolean"},
	"true":  {"Logic", "( -- true )", "Push boolean true"},
	"false": {"Logic", "( -- false )", "Push boolean false"},

	// Stack Manipulation
	"dup":   {"Stack", "( a -- a a )", "Duplicate top stack item"},
	"drop":  {"Stack", "( a -- )", "Discard top stack item"},
	"swap":  {"Stack", "( a b -- b a )", "Swap top two stack items"},
	"over":  {"Stack", "( a b -- a b a )", "Copy second item to top"},
	"rot":   {"Stack", "( a b c -- b c a )", "Rotate top three items"},
	"pick":  {"Stack", "( ... n -- ... item )", "Copy n-th item from top (0 = dup)"},
	"depth": {"Stack", "( -- n )", "Push current number of stack items"},
	"clear": {"Stack", "( ... -- )", "Remove all items from stack"},

	// Arrays, Dicts & Strings
	"concat": {"Data", "( a b -- a+b )", "Concatenate two strings or two arrays"},
	"len":    {"Data", "( x -- n )", "Length of string (runes), array, dict, or block"},
	"get":    {"Data", "( arr idx -- item )", "Get element at 0-based index (supports negative)"},
	"set":    {"Data", "( arr idx val -- arr' )", "Return copy of array with index set to val"},
	"append": {"Data", "( arr val -- arr' )", "Return copy of array with val appended"},
	"head":   {"Data", "( arr -- first )", "Get first element of non-empty array"},
	"tail":   {"Data", "( arr -- rest )", "Return copy of array without first element"},
	"range":  {"Data", "( start end -- arr )", "Generate integer array from start up to end"},
	"dict":   {"Data", "( -- dict )", "Push an empty dictionary"},
	"dget":   {"Data", "( dict key -- val )", "Get value for key (string or 'symbol) in dict"},
	"dset":   {"Data", "( dict key val -- dict' )", "Return copy of dict with key set to val"},
	"keys":   {"Data", "( dict -- arr )", "Push sorted array of dictionary keys"},
	"has":    {"Data", "( dict key -- bool )", "True if dict contains key"},

	// Higher-Order & Control Flow
	"exec":   {"Control", "( {blk} -- ... )", "Execute a block on top of stack"},
	"if":     {"Control", "( bool {blk} -- ... )", "Execute block if bool is true"},
	"ifelse": {"Control", "( bool {t} {f} -- ... )", "Execute {t} if true, else {f}"},
	"times":  {"Control", "( n {blk} -- ... )", "Execute block n times"},
	"while":  {"Control", "( {cond} {body} -- ... )", "Loop body while cond leaves true"},
	"each":   {"Control", "( arr {blk} -- ... )", "Push each array item and execute block"},
	"map":    {"Control", "( arr {blk} -- arr' )", "Transform each array item via block"},
	"filter": {"Control", "( arr {pred} -- arr' )", "Keep array items where pred leaves true"},
	"reduce": {"Control", "( arr init {blk} -- acc )", "Fold array from init using ( acc item -- acc' )"},

	// Variables, I/O & System
	"decimals":    {"System", "( n -- )", "Show n decimals in the prompt (-1 = exact, default 6)"},
	"fieldwidth":  {"System", "( n -- )", "Width of the top-of-stack field in the prompt (12 to 100, default 30)"},
	"fieldwidth?": {"System", "( -- n )", "Push the width of the top-of-stack field"},
	"decimals?":   {"System", "( -- n )", "Push the number of decimals shown in the prompt"},
	"fail":        {"System", `( "message" -- )`, "Stop with an error message"},
	"imports":     {"System", "( -- )", "List the imported files and how many words each defined"},
	"forget":      {"System", "( \"file\" -- )", "Remove all definitions made by an imported file"},
	"see":         {"System", "( 'sym -- )", "Show a definition, indented and readable"},
	"rcl":         {"System", "( 'sym -- val )", "Push a variable's value without executing it"},
	".s":          {"Stack", "( -- )", "Print the whole stack"},
	"undo":        {"System", "( -- )", "Revert the previous line (REPL only, on its own line)"},
	"sto":         {"System", "( val 'sym -- )", "Store val in variable named sym"},
	"del":         {"System", "( 'sym -- )", "Delete variable named sym and its docstring"},
	"doc":         {"System", "( 'sym \"text\" -- )", "Attach a docstring to user variable sym"},
	"vars":        {"System", "( -- )", "List all stored variables and definitions"},
	"print":       {"System", "( val -- )", "Print value without trailing newline"},
	"println":     {"System", "( val -- )", "Print value followed by newline"},
	"format":      {"System", "( a... tmpl -- str )", "Format %v placeholders in tmpl with stack items"},
	"import":      {"System", "( path -- ... )", "Evaluate a script file from path"},
	"help":        {"System", "( ['sym] -- )", "Show all docs, or details for 'sym / \"word\""},
	"exit":        {"System", "( -- )", "Exit the REPL"},
	"quit":        {"System", "( -- )", "Exit the REPL"},
	"bye":         {"System", "( -- )", "Exit the REPL"},
}

// persistedState represents the JSON schema written to ~/.punch/state.json.
type persistedState struct {
	Stack []Value           `json:"stack"`
	Env   map[string]Value  `json:"env"`
	Docs  map[string]string `json:"docs,omitempty"`
	// Sources maps a word to the imported file that defined it.
	Sources map[string]string `json:"sources,omitempty"`
	// Decimals is the number of decimals in the prompt; absent means the default.
	Decimals *int `json:"decimals,omitempty"`
	// FieldWidth is the width of the top-of-stack field in the prompt.
	FieldWidth *int `json:"field_width,omitempty"`
	// Base is the base in which the prompt shows integers.
	Base *int `json:"base,omitempty"`
}

// VM holds the stack, variable dictionary, user docstrings, and persistence paths.
type VM struct {
	Stack       []Value
	Env         map[string]Value
	Docs        map[string]string
	Sources     map[string]string // word -> absolute path of the file that imported it
	source      string            // file being imported right now, if any
	decimals    int               // decimals shown in the prompt, -1 for exact
	base        int               // base in which the prompt shows integers: 2, 10 or 16
	fieldWidth  int               // width of the top-of-stack field in the prompt
	db          *sql.DB           // the open SQLite database, if any
	dbPath      string
	files       map[int]*fileHandle // open files, by the number fopen gave
	colorSpec   [5]string           // the colors of setcolor, as text
	colorAttr   [5]attr
	colorReady  bool
	menuItems   []menuItem   // collected by menu-item, used by menu
	fields      []*formField // collected by field, used by read-fields
	messageRow  int          // row of the menu messages; < 0 for the last row
	rawRestore  func()       // puts the terminal back from key-by-key mode
	scriptMode  atomic.Bool  // a script is running without the REPL: a second Ctrl+C quits
	watchOnce   sync.Once
	nextFile    int
	readLine    func(prompt string) (string, error) // set by the REPL, for prompt
	echoLine    string                              // the prompt and input of the current line, kept by cls
	StateDir    string
	StateFile   string
	InitFile    string
	HistoryFile string
	Persist     bool

	interrupted atomic.Bool // set by Ctrl+C while evaluating
	depth       int         // current EvalTokens nesting
	baseDir     string      // directory of the file being evaluated
	midLine     bool        // print left the cursor mid-line
	undo        []snapshot
}

type snapshot struct {
	stack []Value
	env   map[string]Value
	docs  map[string]string
	src   map[string]string
	dec   int
	width int
	base  int
}

// Values are never mutated in place, so shallow copies are enough.
func (vm *VM) snapshot() snapshot {
	s := snapshot{
		stack: append([]Value{}, vm.Stack...),
		env:   make(map[string]Value, len(vm.Env)),
		docs:  make(map[string]string, len(vm.Docs)),
		src:   make(map[string]string, len(vm.Sources)),
		dec:   vm.decimals,
		width: vm.fieldWidth,
		base:  vm.base,
	}
	for k, v := range vm.Sources {
		s.src[k] = v
	}
	for k, v := range vm.Env {
		s.env[k] = v
	}
	for k, v := range vm.Docs {
		s.docs[k] = v
	}
	return s
}

func (vm *VM) restore(s snapshot) {
	vm.Stack, vm.Env, vm.Docs, vm.Sources, vm.decimals, vm.fieldWidth, vm.base = s.stack, s.env, s.docs, s.src, s.dec, s.width, s.base
}

// Run evaluates code atomically: on error the stack and variables are rolled back.
func (vm *VM) Run(code string) error {
	before := vm.snapshot()
	err := vm.Eval(code)
	if err != nil && !errors.Is(err, errExit) {
		vm.restore(before)
		return err
	}
	vm.undo = append(vm.undo, before)
	if len(vm.undo) > maxUndo {
		vm.undo = vm.undo[1:]
	}
	return err
}

// Undo reverts the most recent successful Run.
func (vm *VM) Undo() error {
	if len(vm.undo) == 0 {
		return errors.New("nothing to undo")
	}
	vm.restore(vm.undo[len(vm.undo)-1])
	vm.undo = vm.undo[:len(vm.undo)-1]
	return nil
}

func NewVM(persist bool) (*VM, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".punch")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	vm := &VM{
		Stack:       make([]Value, 0),
		Env:         make(map[string]Value),
		Docs:        make(map[string]string),
		Sources:     make(map[string]string),
		decimals:    defaultDecimals,
		base:        defaultBase,
		messageRow:  -1,
		fieldWidth:  defaultFieldWidth,
		StateDir:    dir,
		StateFile:   filepath.Join(dir, "state.json"),
		InitFile:    filepath.Join(dir, "init.rpn"),
		HistoryFile: filepath.Join(dir, "history"),
		Persist:     persist,
	}
	if vm.Persist {
		if err := vm.LoadState(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		}
	}
	// A broken init script must not lock you out of the REPL.
	before := vm.snapshot()
	if err := vm.LoadInitScript(); err != nil && !errors.Is(err, errExit) {
		vm.restore(before)
		fmt.Fprintf(os.Stderr, "warning: init script: %v\n", err)
	}
	return vm, nil
}

// LoadInitScript evaluates ~/.punch/init.rpn if it exists, or else the
// init.punch used by earlier versions.
func (vm *VM) LoadInitScript() error {
	for _, path := range []string{vm.InitFile, filepath.Join(vm.StateDir, "init.punch")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			return vm.EvalFile(path)
		}
	}
	return nil
}

// EvalFile reads and executes a script file.
func (vm *VM) EvalFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	prev := vm.baseDir
	vm.baseDir = filepath.Dir(path)
	defer func() { vm.baseDir = prev }()
	return vm.Eval(string(data))
}

// punchCompleter implements readline.AutoCompleter for built-ins and vm.Env keys.
type punchCompleter struct {
	vm *VM
}

func (c *punchCompleter) Do(line []rune, pos int) ([][]rune, int) {
	if pos > len(line) {
		pos = len(line)
	}

	start := pos
	for start > 0 {
		r := line[start-1]
		if r == ' ' || r == '\t' || r == '\n' || r == '{' || r == '}' || r == '[' || r == ']' {
			break
		}
		start--
	}

	word := string(line[start:pos])
	prefix := strings.TrimPrefix(word, "'")

	seen := make(map[string]struct{})
	var candidates []string

	for k := range c.vm.Env {
		if strings.HasPrefix(k, prefix) {
			seen[k] = struct{}{}
			candidates = append(candidates, k)
		}
	}

	for w := range builtinDocs {
		if _, exists := seen[w]; !exists && strings.HasPrefix(w, prefix) {
			seen[w] = struct{}{}
			candidates = append(candidates, w)
		}
	}

	sort.Strings(candidates)

	suggestions := make([][]rune, 0, len(candidates))
	for _, cand := range candidates {
		suffix := strings.TrimPrefix(cand, prefix)
		suggestions = append(suggestions, []rune(suffix))
	}

	return suggestions, len([]rune(prefix))
}

func (vm *VM) Push(v Value) {
	vm.Stack = append(vm.Stack, v)
}

func (vm *VM) Pop() (Value, error) {
	if len(vm.Stack) == 0 {
		return Value{}, fmt.Errorf("stack underflow")
	}
	v := vm.Stack[len(vm.Stack)-1]
	vm.Stack = vm.Stack[:len(vm.Stack)-1]
	return v, nil
}

// PrintHelp prints documentation for a single word or a full reference overview.
func (vm *VM) PrintHelp() {
	if len(vm.Stack) > 0 {
		top := vm.Stack[len(vm.Stack)-1]
		_, isBuiltin := builtinDocs[top.Str]
		_, isUser := vm.Env[top.Str]
		if top.Kind == KindSymbol || (top.Kind == KindString && (isBuiltin || isUser)) {
			vm.Stack = vm.Stack[:len(vm.Stack)-1]
			name := top.Str

			_, overridden := vm.Env[name]
			if doc, ok := builtinDocs[name]; ok && !(overridable(name) && overridden) {
				fmt.Printf("%s  %s  [%s]\n  %s\n", name, doc.Effect, doc.Category, doc.Summary)
				return
			}
			if val, ok := vm.Env[name]; ok {
				fmt.Printf("%s  (user %s)\n", name, typeName(val))
				if desc, hasDoc := vm.Docs[name]; hasDoc && desc != "" {
					fmt.Printf("  %s\n", desc)
				}
				if src, ok := vm.Sources[name]; ok {
					fmt.Printf("  Source: %s\n", shortPath(src))
				}
				fmt.Printf("  Definition: %s\n", val.String())
				return
			}
			fmt.Printf("No help entry found for %q\n", name)
			return
		}
	}

	categories := []string{"Math", "Logic", "Stack", "Data", "String", "Time", "Sound", "Database", "Files", "TUI", "Control", "System"}
	for _, cat := range categories {
		var names []string
		for name, doc := range builtinDocs {
			if doc.Category == cat {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		fmt.Printf("\n[%s]\n", cat)
		for _, name := range names {
			doc := builtinDocs[name]
			fmt.Printf("  %-12s %-28s %s\n", name, doc.Effect, doc.Summary)
		}
	}

	// Words typed by hand first, then those from each imported file.
	groups := map[string][]string{}
	for name := range vm.Env {
		groups[vm.Sources[name]] = append(groups[vm.Sources[name]], name)
	}
	sources := make([]string, 0, len(groups))
	for src := range groups {
		sources = append(sources, src)
	}
	sort.Strings(sources)
	for _, src := range sources { // "" sorts first: the hand-written words
		title := "[User Definitions]"
		if src != "" {
			title = "[From " + shortPath(src) + "]"
		}
		fmt.Println("\n" + title)
		sort.Strings(groups[src])
		for _, name := range groups[src] {
			val := vm.Env[name]
			if desc, hasDoc := vm.Docs[name]; hasDoc && desc != "" {
				fmt.Printf("  %-8s (%s) %s — %s\n", name, typeName(val), val.String(), desc)
			} else {
				fmt.Printf("  %-8s (%s) %s\n", name, typeName(val), val.String())
			}
		}
	}
	fmt.Println("\nTip: run `'word help` (e.g., `'reduce help`) for single-word details.")
}

// delimiterState checks whether braces, brackets, and quotes are balanced, ignoring # comments.
func delimiterState(input string) (int, bool, error) {
	var stack []byte
	inString := false

	for i := 0; i < len(input); i++ {
		ch := input[i]
		if inString {
			if ch == '\\' {
				i++ // skip the escaped byte
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '#':
			for i+1 < len(input) && input[i+1] != '\n' {
				i++
			}
		case '"':
			inString = true
		case '{', '[':
			stack = append(stack, ch)
		case '}':
			if len(stack) == 0 || stack[len(stack)-1] != '{' {
				return 0, false, fmt.Errorf("unexpected '}'")
			}
			stack = stack[:len(stack)-1]
		case ']':
			if len(stack) == 0 || stack[len(stack)-1] != '[' {
				return 0, false, fmt.Errorf("unexpected ']'")
			}
			stack = stack[:len(stack)-1]
		}
	}
	return len(stack), inString, nil
}

// Tokenize splits input into top-level tokens, keeping { ... }, [ ... ], and "..." intact.
func Tokenize(input string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	var delimStack []byte
	inString := false

	for i := 0; i < len(input); i++ {
		ch := input[i]

		if inString {
			cur.WriteByte(ch)
			if ch == '\\' && i+1 < len(input) {
				i++
				cur.WriteByte(input[i])
			} else if ch == '"' {
				inString = false
				if len(delimStack) == 0 {
					tokens = append(tokens, cur.String())
					cur.Reset()
				}
			}
			continue
		}

		switch ch {
		case '#':
			if len(delimStack) == 0 && cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			for i+1 < len(input) && input[i+1] != '\n' {
				i++
			}
			if len(delimStack) > 0 {
				cur.WriteByte(' ')
			}
		case '"':
			if len(delimStack) == 0 && cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			inString = true
			cur.WriteByte(ch)
		case '{', '[':
			if len(delimStack) == 0 && cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			delimStack = append(delimStack, ch)
			cur.WriteByte(ch)
		case '}':
			if len(delimStack) == 0 || delimStack[len(delimStack)-1] != '{' {
				return nil, fmt.Errorf("unexpected '}'")
			}
			cur.WriteByte(ch)
			delimStack = delimStack[:len(delimStack)-1]
			if len(delimStack) == 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		case ']':
			if len(delimStack) == 0 || delimStack[len(delimStack)-1] != '[' {
				return nil, fmt.Errorf("unexpected ']'")
			}
			cur.WriteByte(ch)
			delimStack = delimStack[:len(delimStack)-1]
			if len(delimStack) == 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		case ' ', '\t', '\n', '\r':
			if len(delimStack) > 0 {
				cur.WriteByte(ch)
			} else if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(ch)
		}
	}

	if inString {
		return nil, fmt.Errorf("unterminated string")
	}
	if len(delimStack) != 0 {
		return nil, fmt.Errorf("unclosed '%c'", delimStack[len(delimStack)-1])
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

// Eval parses and executes a string of punch code.
func (vm *VM) Eval(code string) error {
	tokens, err := Tokenize(code)
	if err != nil {
		return err
	}
	return vm.EvalTokens(tokens)
}

func (vm *VM) EvalTokens(tokens []string) error {
	if vm.depth >= maxDepth {
		return errDepth
	}
	vm.depth++
	defer func() { vm.depth-- }()

	// Checked here too so that loops over empty blocks can be interrupted.
	if vm.interrupted.Load() {
		return errInterrupted
	}
	for _, tok := range tokens {
		if vm.interrupted.Load() {
			return errInterrupted
		}
		if err := vm.execToken(tok); err != nil {
			return err
		}
	}
	return nil
}

func resolveArrayIndex(raw float64, length int) (int, error) {
	if math.Trunc(raw) != raw {
		return 0, fmt.Errorf("array index must be an integer, got %v", raw)
	}
	idx := int(raw)
	if idx < 0 {
		idx += length
	}
	if idx < 0 || idx >= length {
		return 0, fmt.Errorf("array index %v out of range (length %d)", raw, length)
	}
	return idx, nil
}

func resolveDictKey(v Value) (string, error) {
	if v.Kind == KindString || v.Kind == KindSymbol {
		return v.Str, nil
	}
	return "", fmt.Errorf("dictionary key must be a string or 'symbol, got %s", v.Kind)
}

func (vm *VM) execToken(tok string) error {
	// Empty dict literal, matching how an empty dict prints
	if tok == "{:}" {
		vm.Push(Value{Kind: KindDict, Entries: make(map[string]Value)})
		return nil
	}

	// 1. Block literal: { ... }
	if strings.HasPrefix(tok, "{") && strings.HasSuffix(tok, "}") {
		inner := strings.TrimSpace(tok[1 : len(tok)-1])
		innerTokens, err := Tokenize(inner)
		if err != nil {
			return err
		}
		vm.Push(Value{Kind: KindBlock, Tokens: innerTokens})
		return nil
	}

	// 2. Array literal: [ ... ]
	if strings.HasPrefix(tok, "[") && strings.HasSuffix(tok, "]") {
		inner := strings.TrimSpace(tok[1 : len(tok)-1])
		innerTokens, err := Tokenize(inner)
		if err != nil {
			return err
		}
		savedStack := vm.Stack
		vm.Stack = make([]Value, 0)
		evalErr := vm.EvalTokens(innerTokens)
		items := vm.Stack
		vm.Stack = savedStack
		if evalErr != nil {
			return evalErr
		}
		vm.Push(Value{Kind: KindArray, Items: items})
		return nil
	}

	// 3. String literal: "..."
	if strings.HasPrefix(tok, "\"") && strings.HasSuffix(tok, "\"") && len(tok) >= 2 {
		// Allow strings that span several lines.
		unquoted, err := strconv.Unquote(strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(tok))
		if err != nil {
			return fmt.Errorf("bad string literal %s", tok)
		}
		vm.Push(Value{Kind: KindString, Str: unquoted})
		return nil
	}

	// 4. Quoted symbol for variable assignment: 'name
	if strings.HasPrefix(tok, "'") && len(tok) > 1 {
		vm.Push(Value{Kind: KindSymbol, Str: tok[1:]})
		return nil
	}

	// 5. Boolean literals
	if tok == "true" {
		vm.Push(Value{Kind: KindBool, Bool: true})
		return nil
	}
	if tok == "false" {
		vm.Push(Value{Kind: KindBool, Bool: false})
		return nil
	}

	// 6a. Integer literals: 0d42, 0b1010, 0x2A
	if v, ok, err := parseIntegerLiteral(tok); ok {
		if err != nil {
			return err
		}
		vm.Push(v)
		return nil
	}

	// 6. Float / Number literals
	if num, err := strconv.ParseFloat(tok, 64); err == nil {
		vm.Push(Value{Kind: KindNumber, Num: num})
		return nil
	}

	// 7. Built-in words
	switch tok {
	// Arithmetic & Math
	case "+":
		return vm.arith(addInt, func(a, b float64) float64 { return a + b })
	case "-":
		return vm.arith(subInt, func(a, b float64) float64 { return a - b })
	case "*":
		return vm.arith(mulInt, func(a, b float64) float64 { return a * b })
	case "/":
		if err := vm.checkTop("division by zero", func(x float64) bool { return x == 0 }); err != nil {
			return err
		}
		return vm.binaryNumOp(func(a, b float64) float64 { return a / b })
	case "mod":
		if err := vm.checkTop("modulo by zero", func(x float64) bool { return x == 0 }); err != nil {
			return err
		}
		return vm.arith(modInt, math.Mod)
	case "pow":
		return vm.arith(powInt, math.Pow)
	case "sqrt":
		if err := vm.checkTop("sqrt of a negative number", func(x float64) bool { return x < 0 }); err != nil {
			return err
		}
		return vm.unaryNumOp(math.Sqrt)
	case "sin":
		return vm.unaryNumOp(math.Sin)
	case "cos":
		return vm.unaryNumOp(math.Cos)

	// String, Array, Dict & I/O operations
	case "concat":
		b, err := vm.Pop()
		if err != nil {
			return err
		}
		a, err := vm.Pop()
		if err != nil {
			return err
		}
		if a.Kind == KindString && b.Kind == KindString {
			vm.Push(Value{Kind: KindString, Str: a.Str + b.Str})
			return nil
		}
		if a.Kind == KindArray && b.Kind == KindArray {
			merged := make([]Value, 0, len(a.Items)+len(b.Items))
			merged = append(merged, a.Items...)
			merged = append(merged, b.Items...)
			vm.Push(Value{Kind: KindArray, Items: merged})
			return nil
		}
		return fmt.Errorf("concat expects two strings or two arrays")
	case "len":
		v, err := vm.Pop()
		if err != nil {
			return err
		}
		switch v.Kind {
		case KindString:
			vm.Push(Value{Kind: KindNumber, Num: float64(utf8.RuneCountInString(v.Str))})
			return nil
		case KindBlock:
			vm.Push(Value{Kind: KindNumber, Num: float64(len(v.Tokens))})
			return nil
		case KindArray:
			vm.Push(Value{Kind: KindNumber, Num: float64(len(v.Items))})
			return nil
		case KindDict:
			vm.Push(Value{Kind: KindNumber, Num: float64(len(v.Entries))})
			return nil
		default:
			return fmt.Errorf("len expects a string, array, dict, or block")
		}
	case "get":
		idxVal, err := vm.Pop()
		if err != nil {
			return err
		}
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray || idxVal.Kind != KindNumber {
			return fmt.Errorf("get expects <array> <index>")
		}
		idx, err := resolveArrayIndex(idxVal.Num, len(arr.Items))
		if err != nil {
			return err
		}
		vm.Push(arr.Items[idx])
		return nil
	case "set":
		val, err := vm.Pop()
		if err != nil {
			return err
		}
		idxVal, err := vm.Pop()
		if err != nil {
			return err
		}
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray || idxVal.Kind != KindNumber {
			return fmt.Errorf("set expects <array> <index> <value>")
		}
		idx, err := resolveArrayIndex(idxVal.Num, len(arr.Items))
		if err != nil {
			return err
		}
		updated := make([]Value, len(arr.Items))
		copy(updated, arr.Items)
		updated[idx] = val
		vm.Push(Value{Kind: KindArray, Items: updated})
		return nil
	case "append":
		val, err := vm.Pop()
		if err != nil {
			return err
		}
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray {
			return fmt.Errorf("append expects <array> <value>")
		}
		updated := make([]Value, 0, len(arr.Items)+1)
		updated = append(updated, arr.Items...)
		updated = append(updated, val)
		vm.Push(Value{Kind: KindArray, Items: updated})
		return nil
	case "head":
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray {
			return fmt.Errorf("head expects an array")
		}
		if len(arr.Items) == 0 {
			return fmt.Errorf("head on empty array")
		}
		vm.Push(arr.Items[0])
		return nil
	case "tail":
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray {
			return fmt.Errorf("tail expects an array")
		}
		if len(arr.Items) == 0 {
			return fmt.Errorf("tail on empty array")
		}
		rest := make([]Value, len(arr.Items)-1)
		copy(rest, arr.Items[1:])
		vm.Push(Value{Kind: KindArray, Items: rest})
		return nil
	case "range":
		endVal, err := vm.Pop()
		if err != nil {
			return err
		}
		startVal, err := vm.Pop()
		if err != nil {
			return err
		}
		if startVal.Kind != KindNumber || endVal.Kind != KindNumber {
			return fmt.Errorf("range expects <start> <end> numbers")
		}
		if math.Trunc(startVal.Num) != startVal.Num || math.Trunc(endVal.Num) != endVal.Num {
			return fmt.Errorf("range bounds must be integers")
		}
		// The negated comparison also rejects infinities (Inf-Inf is NaN).
		if !(math.Abs(endVal.Num-startVal.Num) <= maxRangeLen) {
			return fmt.Errorf("range is limited to %d elements", maxRangeLen)
		}
		start, end := int(startVal.Num), int(endVal.Num)
		items := make([]Value, 0)
		if start <= end {
			for i := start; i < end; i++ {
				items = append(items, Value{Kind: KindNumber, Num: float64(i)})
			}
		} else {
			for i := start; i > end; i-- {
				items = append(items, Value{Kind: KindNumber, Num: float64(i)})
			}
		}
		vm.Push(Value{Kind: KindArray, Items: items})
		return nil
	case "dict": // Usage: dict -> {:}
		vm.Push(Value{Kind: KindDict, Entries: make(map[string]Value)})
		return nil
	case "dget": // Usage: <dict> <key> dget -> <val>
		keyVal, err := vm.Pop()
		if err != nil {
			return err
		}
		d, err := vm.Pop()
		if err != nil {
			return err
		}
		if d.Kind != KindDict {
			return fmt.Errorf("dget expects <dict> <key>")
		}
		key, err := resolveDictKey(keyVal)
		if err != nil {
			return err
		}
		val, exists := d.Entries[key]
		if !exists {
			return fmt.Errorf("key %q not found in dictionary", key)
		}
		vm.Push(val)
		return nil
	case "dset": // Usage: <dict> <key> <val> dset -> <dict'>
		val, err := vm.Pop()
		if err != nil {
			return err
		}
		keyVal, err := vm.Pop()
		if err != nil {
			return err
		}
		d, err := vm.Pop()
		if err != nil {
			return err
		}
		if d.Kind != KindDict {
			return fmt.Errorf("dset expects <dict> <key> <value>")
		}
		key, err := resolveDictKey(keyVal)
		if err != nil {
			return err
		}
		updated := make(map[string]Value, len(d.Entries)+1)
		for k, v := range d.Entries {
			updated[k] = v
		}
		updated[key] = val
		vm.Push(Value{Kind: KindDict, Entries: updated})
		return nil
	case "has": // Usage: <dict> <key> has -> <bool>
		keyVal, err := vm.Pop()
		if err != nil {
			return err
		}
		d, err := vm.Pop()
		if err != nil {
			return err
		}
		if d.Kind != KindDict {
			return fmt.Errorf("has expects <dict> <key>")
		}
		key, err := resolveDictKey(keyVal)
		if err != nil {
			return err
		}
		_, exists := d.Entries[key]
		vm.Push(Value{Kind: KindBool, Bool: exists})
		return nil
	case "keys": // Usage: <dict> keys -> [ k1 k2 ... ]
		d, err := vm.Pop()
		if err != nil {
			return err
		}
		if d.Kind != KindDict {
			return fmt.Errorf("keys expects a dictionary")
		}
		ks := make([]string, 0, len(d.Entries))
		for k := range d.Entries {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		items := make([]Value, len(ks))
		for i, k := range ks {
			items[i] = Value{Kind: KindString, Str: k}
		}
		vm.Push(Value{Kind: KindArray, Items: items})
		return nil
	case "print":
		v, err := vm.Pop()
		if err != nil {
			return err
		}
		out := v.Display()
		fmt.Print(out)
		if out != "" {
			vm.midLine = !strings.HasSuffix(out, "\n")
		}
		return nil
	case "println":
		v, err := vm.Pop()
		if err != nil {
			return err
		}
		fmt.Println(v.Display())
		vm.midLine = false
		return nil
	case "format":
		tmplVal, err := vm.Pop()
		if err != nil {
			return err
		}
		if tmplVal.Kind != KindString {
			return fmt.Errorf("format expects a template string on top of stack")
		}
		count := strings.Count(strings.ReplaceAll(tmplVal.Str, "%%", ""), "%v")
		if len(vm.Stack) < count {
			return fmt.Errorf("format requires %d argument(s) on stack", count)
		}
		args := make([]string, count)
		for i := count - 1; i >= 0; i-- {
			arg, err := vm.Pop()
			if err != nil {
				return err
			}
			args[i] = arg.Display()
		}
		vm.Push(Value{Kind: KindString, Str: fillTemplate(tmplVal.Str, args)})
		return nil
	case "import":
		pathVal, err := vm.Pop()
		if err != nil {
			return err
		}
		if pathVal.Kind != KindString {
			return fmt.Errorf("import expects a file path string")
		}
		path := vm.resolveImport(pathVal.Str)
		prevSource := vm.source
		vm.source = path
		if abs, err := filepath.Abs(path); err == nil {
			vm.source = abs
		}
		file := vm.source
		err = vm.EvalFile(path)
		vm.source = prevSource
		if err != nil {
			if errors.Is(err, errExit) || errors.Is(err, errInterrupted) || errors.Is(err, errDepth) {
				return err
			}
			return fmt.Errorf("%s: %w", path, err)
		}
		// Say what happened when you typed the import, but stay quiet when a
		// script does it, as init.rpn does at every start.
		if vm.baseDir == "" {
			vm.midLine = false
			fmt.Printf("Imported %s from %s\n", definitions(vm.countFrom(file)), shortPath(file))
		}
		return nil

	// Higher-order collection words
	case "each":
		blk, err := vm.Pop()
		if err != nil {
			return err
		}
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray || blk.Kind != KindBlock {
			return fmt.Errorf("each expects <array> { block }")
		}
		for _, item := range arr.Items {
			vm.Push(item)
			if err := vm.EvalTokens(blk.Tokens); err != nil {
				return err
			}
		}
		return nil
	case "map":
		blk, err := vm.Pop()
		if err != nil {
			return err
		}
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray || blk.Kind != KindBlock {
			return fmt.Errorf("map expects <array> { block }")
		}
		mapped := make([]Value, 0, len(arr.Items))
		for _, item := range arr.Items {
			vm.Push(item)
			if err := vm.EvalTokens(blk.Tokens); err != nil {
				return err
			}
			res, err := vm.Pop()
			if err != nil {
				return fmt.Errorf("map block must leave a value on stack: %w", err)
			}
			mapped = append(mapped, res)
		}
		vm.Push(Value{Kind: KindArray, Items: mapped})
		return nil
	case "filter":
		blk, err := vm.Pop()
		if err != nil {
			return err
		}
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray || blk.Kind != KindBlock {
			return fmt.Errorf("filter expects <array> { predicate-block }")
		}
		filtered := make([]Value, 0)
		for _, item := range arr.Items {
			vm.Push(item)
			if err := vm.EvalTokens(blk.Tokens); err != nil {
				return err
			}
			keep, err := vm.Pop()
			if err != nil {
				return fmt.Errorf("filter block must leave a boolean on stack: %w", err)
			}
			if keep.Kind != KindBool {
				return fmt.Errorf("filter predicate must return a boolean")
			}
			if keep.Bool {
				filtered = append(filtered, item)
			}
		}
		vm.Push(Value{Kind: KindArray, Items: filtered})
		return nil
	case "reduce":
		blk, err := vm.Pop()
		if err != nil {
			return err
		}
		acc, err := vm.Pop()
		if err != nil {
			return err
		}
		arr, err := vm.Pop()
		if err != nil {
			return err
		}
		if arr.Kind != KindArray || blk.Kind != KindBlock {
			return fmt.Errorf("reduce expects <array> <init> { block }")
		}
		for _, item := range arr.Items {
			vm.Push(acc)
			vm.Push(item)
			if err := vm.EvalTokens(blk.Tokens); err != nil {
				return err
			}
			acc, err = vm.Pop()
			if err != nil {
				return fmt.Errorf("reduce block must leave accumulator on stack: %w", err)
			}
		}
		vm.Push(acc)
		return nil

	// Comparisons
	case "<":
		return vm.compareNumOp(func(a, b float64) bool { return a < b }, func(a, b int64) bool { return a < b })
	case "<=":
		return vm.compareNumOp(func(a, b float64) bool { return a <= b }, func(a, b int64) bool { return a <= b })
	case ">":
		return vm.compareNumOp(func(a, b float64) bool { return a > b }, func(a, b int64) bool { return a > b })
	case ">=":
		return vm.compareNumOp(func(a, b float64) bool { return a >= b }, func(a, b int64) bool { return a >= b })
	case "==":
		return vm.equalityOp(true)
	case "!=":
		return vm.equalityOp(false)

	// Logic
	case "and":
		return vm.binaryBoolOp(func(a, b bool) bool { return a && b })
	case "or":
		return vm.binaryBoolOp(func(a, b bool) bool { return a || b })
	case "not":
		a, err := vm.Pop()
		if err != nil {
			return err
		}
		if a.Kind != KindBool {
			return fmt.Errorf("not expects a boolean")
		}
		vm.Push(Value{Kind: KindBool, Bool: !a.Bool})
		return nil

	// Stack manipulation
	case "dup":
		v, err := vm.Pop()
		if err != nil {
			return err
		}
		vm.Push(v)
		vm.Push(v)
		return nil
	case "drop":
		_, err := vm.Pop()
		return err
	case "swap":
		b, err := vm.Pop()
		if err != nil {
			return err
		}
		a, err := vm.Pop()
		if err != nil {
			return err
		}
		vm.Push(b)
		vm.Push(a)
		return nil
	case "over":
		b, err := vm.Pop()
		if err != nil {
			return err
		}
		a, err := vm.Pop()
		if err != nil {
			return err
		}
		vm.Push(a)
		vm.Push(b)
		vm.Push(a)
		return nil
	case "rot":
		c, err := vm.Pop()
		if err != nil {
			return err
		}
		b, err := vm.Pop()
		if err != nil {
			return err
		}
		a, err := vm.Pop()
		if err != nil {
			return err
		}
		vm.Push(b)
		vm.Push(c)
		vm.Push(a)
		return nil
	case "pick":
		nVal, err := vm.Pop()
		if err != nil {
			return err
		}
		if nVal.Kind != KindNumber {
			return fmt.Errorf("pick expects a numeric index")
		}
		if nVal.Num != math.Trunc(nVal.Num) || nVal.Num < 0 || nVal.Num >= float64(len(vm.Stack)) {
			return fmt.Errorf("pick index %v out of range (depth %d)", nVal.Num, len(vm.Stack))
		}
		idx := int(nVal.Num)
		vm.Push(vm.Stack[len(vm.Stack)-1-idx])
		return nil
	case "depth":
		vm.Push(Value{Kind: KindNumber, Num: float64(len(vm.Stack))})
		return nil
	case "clear":
		vm.Stack = vm.Stack[:0]
		return nil

	// Variables & execution
	case "sto":
		sym, err := vm.Pop()
		if err != nil {
			return err
		}
		if sym.Kind != KindSymbol {
			return fmt.Errorf("sto expects a 'symbol on top of stack")
		}
		val, err := vm.Pop()
		if err != nil {
			return err
		}
		return vm.setVar(sym.Str, val)
	case "prompt":
		sym, err := vm.Pop()
		if err != nil {
			return err
		}
		question, err := vm.Pop()
		if err != nil {
			return err
		}
		if sym.Kind != KindSymbol || question.Kind != KindString {
			return fmt.Errorf(`prompt expects "question" 'variable`)
		}
		// Check the name first, so that nobody types an answer that cannot be kept.
		if err := checkVarName(sym.Str); err != nil {
			return err
		}
		answer, err := vm.ask(question.Str)
		if err != nil {
			return err
		}
		return vm.setVar(sym.Str, str(answer))
	case "rcl":
		sym, err := vm.Pop()
		if err != nil {
			return err
		}
		if sym.Kind != KindSymbol {
			return fmt.Errorf("rcl expects a 'symbol")
		}
		val, exists := vm.Env[sym.Str]
		if !exists {
			return fmt.Errorf("undefined variable %q", sym.Str)
		}
		vm.Push(val)
		return nil
	case ".s":
		vm.midLine = false
		return yellowOutput(func() error {
			fmt.Println(vm.FormatStack())
			return nil
		})
	case "exit", "quit", "bye":
		return errExit
	case "undo":
		return fmt.Errorf("undo only works on its own line at the REPL")
	case "del":
		sym, err := vm.Pop()
		if err != nil {
			return err
		}
		if sym.Kind != KindSymbol {
			return fmt.Errorf("del expects a 'symbol")
		}
		delete(vm.Env, sym.Str)
		delete(vm.Docs, sym.Str)
		delete(vm.Sources, sym.Str)
		return nil
	case "doc":
		descVal, err := vm.Pop()
		if err != nil {
			return err
		}
		sym, err := vm.Pop()
		if err != nil {
			return err
		}
		if sym.Kind != KindSymbol || descVal.Kind != KindString {
			return fmt.Errorf("doc expects 'symbol \"description\"")
		}
		if _, exists := vm.Env[sym.Str]; !exists {
			return fmt.Errorf("cannot document undefined variable %q", sym.Str)
		}
		vm.Docs[sym.Str] = descVal.Str
		return nil
	case "exec":
		blk, err := vm.Pop()
		if err != nil {
			return err
		}
		if blk.Kind != KindBlock {
			return fmt.Errorf("exec expects a { block }")
		}
		return vm.EvalTokens(blk.Tokens)

	// Control flow
	case "if":
		blk, err := vm.Pop()
		if err != nil {
			return err
		}
		cond, err := vm.Pop()
		if err != nil {
			return err
		}
		if cond.Kind != KindBool || blk.Kind != KindBlock {
			return fmt.Errorf("if expects <bool> { block }")
		}
		if cond.Bool {
			return vm.EvalTokens(blk.Tokens)
		}
		return nil
	case "ifelse":
		falseBlk, err := vm.Pop()
		if err != nil {
			return err
		}
		trueBlk, err := vm.Pop()
		if err != nil {
			return err
		}
		cond, err := vm.Pop()
		if err != nil {
			return err
		}
		if cond.Kind != KindBool || trueBlk.Kind != KindBlock || falseBlk.Kind != KindBlock {
			return fmt.Errorf("ifelse expects <bool> { true-block } { false-block }")
		}
		if cond.Bool {
			return vm.EvalTokens(trueBlk.Tokens)
		}
		return vm.EvalTokens(falseBlk.Tokens)
	case "times":
		blk, err := vm.Pop()
		if err != nil {
			return err
		}
		countVal, err := vm.Pop()
		if err != nil {
			return err
		}
		if countVal.Kind != KindNumber || blk.Kind != KindBlock {
			return fmt.Errorf("times expects <number> { block }")
		}
		if countVal.Num != math.Trunc(countVal.Num) || countVal.Num < 0 || countVal.Num > 1<<53 {
			return fmt.Errorf("times expects a non-negative integer, got %v", countVal.Num)
		}
		n := int(countVal.Num)
		for i := 0; i < n; i++ {
			if err := vm.EvalTokens(blk.Tokens); err != nil {
				return err
			}
		}
		return nil
	case "while":
		bodyBlk, err := vm.Pop()
		if err != nil {
			return err
		}
		condBlk, err := vm.Pop()
		if err != nil {
			return err
		}
		if condBlk.Kind != KindBlock || bodyBlk.Kind != KindBlock {
			return fmt.Errorf("while expects { cond-block } { body-block }")
		}
		for {
			if err := vm.EvalTokens(condBlk.Tokens); err != nil {
				return err
			}
			cond, err := vm.Pop()
			if err != nil {
				return err
			}
			if cond.Kind != KindBool {
				return fmt.Errorf("while condition block must leave a boolean on stack")
			}
			if !cond.Bool {
				break
			}
			if err := vm.EvalTokens(bodyBlk.Tokens); err != nil {
				return err
			}
		}
		return nil

	// Inspection & Help
	case "vars":
		names := make([]string, 0, len(vm.Env))
		for k := range vm.Env {
			names = append(names, k)
		}
		sort.Strings(names)
		return yellowOutput(func() error {
			for _, k := range names {
				v := vm.Env[k]
				if desc, ok := vm.Docs[k]; ok && desc != "" {
					fmt.Printf("  %s = %s  # %s\n", k, v.String(), desc)
				} else {
					fmt.Printf("  %s = %s\n", k, v.String())
				}
			}
			return nil
		})
	case "decimals":
		n, err := vm.Pop()
		if err != nil {
			return err
		}
		if n.Kind != KindNumber || n.Num != math.Trunc(n.Num) || n.Num < -1 || n.Num > maxDecimals {
			return fmt.Errorf("decimals expects a whole number from -1 to %d", maxDecimals)
		}
		vm.decimals = int(n.Num)
		return nil
	case "fieldwidth":
		n, err := vm.Pop()
		if err != nil {
			return err
		}
		if n.Kind != KindNumber || n.Num != math.Trunc(n.Num) || n.Num < minFieldWidth || n.Num > maxFieldWidth {
			return fmt.Errorf("fieldwidth expects a whole number from %d to %d", minFieldWidth, maxFieldWidth)
		}
		vm.fieldWidth = int(n.Num)
		return nil
	case "fieldwidth?":
		vm.Push(num(vm.fieldWidth))
		return nil
	case "decimals?":
		vm.Push(num(vm.decimals))
		return nil
	case "db-open", "db-new":
		path, err := vm.Pop()
		if err != nil {
			return err
		}
		if path.Kind != KindString {
			return fmt.Errorf(`%s expects a "file" name`, tok)
		}
		return vm.OpenDB(path.Str, tok == "db-new")
	case "db-close":
		if vm.db == nil {
			return errNoDatabase
		}
		return vm.CloseDB()
	case "db-path":
		vm.Push(str(vm.dbPath))
		return nil
	case "db-query":
		query, args, err := vm.popSQL(tok)
		if err != nil {
			return err
		}
		rows, err := vm.Query(query, args)
		if err != nil {
			return err
		}
		vm.Push(rows)
		return nil
	case "db-exec":
		query, args, err := vm.popSQL(tok)
		if err != nil {
			return err
		}
		n, err := vm.Exec(query, args)
		if err != nil {
			return err
		}
		vm.Push(num(n))
		return nil
	case "fail":
		msg, err := vm.Pop()
		if err != nil {
			return err
		}
		if msg.Kind != KindString {
			return fmt.Errorf(`fail expects a "message"`)
		}
		return errors.New(msg.Str)
	case "cls":
		vm.midLine = false
		clearScreen(vm.echoLine)
		return nil
	case "reset":
		if vm.readLine == nil {
			return fmt.Errorf("reset only works at the REPL")
		}
		// Look for the program now, while the REPL is still there to report a problem.
		if _, err := executablePath(); err != nil {
			return fmt.Errorf("reset cannot find punch: %v", err)
		}
		return errReset
	case "imports":
		vm.midLine = false
		return yellowOutput(func() error {
			vm.Imports()
			return nil
		})
	case "forget":
		pathVal, err := vm.Pop()
		if err != nil {
			return err
		}
		if pathVal.Kind != KindString {
			return fmt.Errorf("forget expects a file path string")
		}
		file, count, err := vm.Forget(pathVal.Str)
		if err != nil {
			return err
		}
		vm.midLine = false
		fmt.Printf("Forgot %s from %s\n", definitions(count), shortPath(file))
		return nil
	case "see":
		sym, err := vm.Pop()
		if err != nil {
			return err
		}
		if sym.Kind != KindSymbol && sym.Kind != KindString {
			return fmt.Errorf("see expects a 'symbol")
		}
		vm.midLine = false
		return yellowOutput(func() error { return vm.See(sym.Str) })
	case "help":
		return yellowOutput(func() error {
			vm.PrintHelp()
			return nil
		})
	}

	// 8. User-defined variable lookup
	if val, exists := vm.Env[tok]; exists {
		if val.Kind == KindBlock {
			return vm.EvalTokens(val.Tokens)
		}
		vm.Push(val)
		return nil
	}

	if fn, ok := mathFuncs[tok]; ok {
		if n := len(vm.Stack); n > 0 && vm.Stack[n-1].Kind == KindNumber {
			if err := checkDomain(tok, vm.Stack[n-1].Num); err != nil {
				return err
			}
		}
		return vm.unaryNumOp(fn)
	}
	if tok == "atan2" {
		return vm.binaryNumOp(math.Atan2)
	}
	if tok == "edit" {
		path, err := vm.Pop()
		if err != nil {
			return err
		}
		if path.Kind != KindString {
			return fmt.Errorf("edit expects a file name string")
		}
		return vm.Edit(path.Str)
	}
	if w, ok := nativeWords[tok]; ok {
		return vm.runNativeWord(tok, w)
	}
	if w, ok := vmWords[tok]; ok {
		return vm.runVMWord(tok, w)
	}
	if num, ok := constants[tok]; ok {
		vm.Push(Value{Kind: KindNumber, Num: num})
		return nil
	}

	return unknownWordError(tok)
}

// checkTop fails if the number on top of the stack is invalid for an operation.
func (vm *VM) checkTop(msg string, bad func(float64) bool) error {
	if n := len(vm.Stack); n > 0 && vm.Stack[n-1].Kind == KindNumber && bad(vm.Stack[n-1].Num) {
		return errors.New(msg)
	}
	return nil
}

// fillTemplate replaces each %v with the next argument and %% with %.
// Any other % is kept as written.
func fillTemplate(tmpl string, args []string) string {
	var b strings.Builder
	for i := 0; i < len(tmpl); i++ {
		if tmpl[i] == '%' && i+1 < len(tmpl) {
			switch {
			case tmpl[i+1] == '%':
				b.WriteByte('%')
				i++
				continue
			case tmpl[i+1] == 'v' && len(args) > 0:
				b.WriteString(args[0])
				args = args[1:]
				i++
				continue
			}
		}
		b.WriteByte(tmpl[i])
	}
	return b.String()
}

// flattenForHistory turns multi-line input into one equivalent line:
// comments are removed and newlines inside strings become \n.
func flattenForHistory(input string) string {
	var b strings.Builder
	inString := false
	for i := 0; i < len(input); i++ {
		ch := input[i]
		switch {
		case inString && ch == '\\' && i+1 < len(input):
			b.WriteByte(ch)
			i++
			b.WriteByte(input[i])
			continue
		case ch == '"':
			inString = !inString
		case ch == '\n' && inString:
			b.WriteString(`\n`)
			continue
		case ch == '\n' || ch == '\r':
			ch = ' '
		case ch == '#' && !inString:
			for i+1 < len(input) && input[i+1] != '\n' {
				i++
			}
			continue
		}
		b.WriteByte(ch)
	}
	return strings.TrimSpace(b.String())
}

func (vm *VM) unaryNumOp(fn func(a float64) float64) error {
	a, err := vm.Pop()
	if err != nil {
		return err
	}
	if a.Kind != KindNumber {
		return fmt.Errorf("numeric operation requires a number")
	}
	vm.Push(Value{Kind: KindNumber, Num: fn(a.Num)})
	return nil
}

func (vm *VM) binaryNumOp(fn func(a, b float64) float64) error {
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
	vm.Push(Value{Kind: KindNumber, Num: fn(a.Num, b.Num)})
	return nil
}

func (vm *VM) compareNumOp(fn func(a, b float64) bool, intFn func(a, b int64) bool) error {
	b, err := vm.Pop()
	if err != nil {
		return err
	}
	a, err := vm.Pop()
	if err != nil {
		return err
	}
	if a.Kind != KindNumber || b.Kind != KindNumber {
		return fmt.Errorf("comparison requires two numbers")
	}
	if a.Integer && b.Integer {
		vm.Push(Value{Kind: KindBool, Bool: intFn(a.Int, b.Int)}) // exact, even beyond 2^53
		return nil
	}
	vm.Push(Value{Kind: KindBool, Bool: fn(a.Num, b.Num)})
	return nil
}

func (vm *VM) binaryBoolOp(fn func(a, b bool) bool) error {
	b, err := vm.Pop()
	if err != nil {
		return err
	}
	a, err := vm.Pop()
	if err != nil {
		return err
	}
	if a.Kind != KindBool || b.Kind != KindBool {
		return fmt.Errorf("logical operation requires two booleans")
	}
	vm.Push(Value{Kind: KindBool, Bool: fn(a.Bool, b.Bool)})
	return nil
}

func (vm *VM) equalityOp(wantEqual bool) error {
	b, err := vm.Pop()
	if err != nil {
		return err
	}
	a, err := vm.Pop()
	if err != nil {
		return err
	}
	if a.Kind != b.Kind {
		vm.Push(Value{Kind: KindBool, Bool: !wantEqual})
		return nil
	}
	var eq bool
	switch a.Kind {
	case KindNumber:
		eq = numbersEqual(a, b)
	case KindString, KindSymbol:
		eq = a.Str == b.Str
	case KindBool:
		eq = a.Bool == b.Bool
	default:
		eq = a.String() == b.String()
	}
	if !wantEqual {
		eq = !eq
	}
	vm.Push(Value{Kind: KindBool, Bool: eq})
	return nil
}

// SaveState writes vm.Stack, vm.Env, and vm.Docs to ~/.punch/state.json.
func (vm *VM) SaveState() error {
	if !vm.Persist {
		return nil
	}
	state := persistedState{
		Stack: vm.Stack,
		Env:   vm.Env,
		Docs:  vm.Docs,

		Sources: vm.Sources,
	}
	if vm.decimals != defaultDecimals {
		state.Decimals = &vm.decimals
	}
	if vm.fieldWidth != defaultFieldWidth {
		state.FieldWidth = &vm.fieldWidth
	}
	if vm.base != defaultBase {
		state.Base = &vm.base
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	// Write a temp file and rename it, so a crash cannot truncate the state.
	tmp, err := os.CreateTemp(vm.StateDir, "state-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), vm.StateFile)
}

// LoadState restores vm.Stack, vm.Env, and vm.Docs from ~/.punch/state.json.
// An unreadable file is never overwritten.
func (vm *VM) LoadState() error {
	data, err := os.ReadFile(vm.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		vm.Persist = false
		return fmt.Errorf("cannot read state, not saving this session: %w", err)
	}
	var state persistedState
	if err := json.Unmarshal(data, &state); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", vm.StateFile, time.Now().Unix())
		if renameErr := os.Rename(vm.StateFile, backup); renameErr != nil {
			vm.Persist = false
			return fmt.Errorf("state file is corrupt, not saving this session: %w", err)
		}
		return fmt.Errorf("state file was corrupt (%v); moved to %s", err, backup)
	}
	if state.Stack != nil {
		vm.Stack = state.Stack
	}
	if state.Env != nil {
		vm.Env = state.Env
	}
	if state.Docs != nil {
		vm.Docs = state.Docs
	}
	if state.Sources != nil {
		vm.Sources = state.Sources
	}
	if d := state.Decimals; d != nil && *d >= -1 && *d <= maxDecimals {
		vm.decimals = *d
	}
	if w := state.FieldWidth; w != nil && *w >= minFieldWidth && *w <= maxFieldWidth {
		vm.fieldWidth = *w
	}
	if b := state.Base; b != nil && (*b == 2 || *b == 10 || *b == 16) {
		vm.base = *b
	}
	return nil
}

// FormatStack lists the whole stack, one item per line, the top last.
// The labels match the argument of pick (0 = top).
func (vm *VM) FormatStack() string {
	n := len(vm.Stack)
	if n == 0 {
		return "(empty stack)"
	}
	lines := make([]string, n)
	for i, v := range vm.Stack {
		// A nested block typed over several lines must still fit on one.
		lines[i] = fmt.Sprintf("%d: %s", n-1-i, flattenForHistory(v.String()))
	}
	return strings.Join(lines, "\n")
}

// runREPL returns true if the user asked for reset.
// watchInterrupts makes Ctrl+C stop the program at its next step. A script that
// is stuck, waiting for input, cannot see that: a second Ctrl+C quits at once,
// after putting the terminal back.
func (vm *VM) watchInterrupts() {
	vm.watchOnce.Do(func() {
		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, os.Interrupt)
		go func() {
			for range sigs {
				if vm.interrupted.Swap(true) && vm.scriptMode.Load() {
					vm.rawOff()
					os.Exit(130)
				}
			}
		}()
	})
}

func runREPL(vm *VM) (restart bool) {
	color := colorEnabled()

	rl, err := readline.NewEx(&readline.Config{
		Prompt:                 vm.prompt(color),
		HistoryFile:            vm.HistoryFile,
		HistoryLimit:           1000,
		AutoComplete:           &punchCompleter{vm: vm},
		DisableAutoSaveHistory: true,
		InterruptPrompt:        "^C",
		EOFPrompt:              "exit",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "readline init error: %v\n", err)
		os.Exit(1)
	}
	defer rl.Close()

	// prompt reads its answer through the same line editor.
	vm.readLine = func(prompt string) (string, error) {
		rl.SetPrompt(prompt)
		// Ctrl+D here cancels the question: it must not look like quitting.
		oldEOF := rl.Config.EOFPrompt
		rl.Config.EOFPrompt = "cancelled"
		defer func() { rl.Config.EOFPrompt = oldEOF }()
		line, err := rl.Readline()
		switch err {
		case nil:
			return line, nil
		case readline.ErrInterrupt, io.EOF:
			return "", errInterrupted
		}
		return "", err
	}

	// Ctrl+C during evaluation stops the program, not the REPL.
	// (While readline is waiting, the terminal is raw and no signal is sent.)
	vm.scriptMode.Store(false)
	vm.watchInterrupts()

	fmt.Println(banner())

	var buf strings.Builder

	var shownPrompt string // the prompt of the line being typed, for cls
	for {
		if vm.midLine {
			fmt.Println()
			vm.midLine = false
		}
		if buf.Len() == 0 {
			shownPrompt = vm.prompt(color)
			rl.SetPrompt(shownPrompt)
		} else {
			rl.SetPrompt(continuationPrompt(vm.fieldWidth))
		}

		line, err := rl.Readline()
		if err == readline.ErrInterrupt {
			if buf.Len() > 0 {
				buf.Reset()
				continue
			}
			if len(line) == 0 {
				break
			}
			continue
		} else if err != nil {
			if err != io.EOF {
				fmt.Fprintf(os.Stderr, "input error: %v\n", err)
			}
			break
		}

		if buf.Len() > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(line)

		fullInput := strings.TrimSpace(buf.String())
		if fullInput == "" {
			buf.Reset()
			continue
		}

		depth, inString, err := delimiterState(fullInput)
		if err != nil {
			fmt.Printf("syntax error: %v\n", err)
			buf.Reset()
			continue
		}

		if depth > 0 || inString {
			continue
		}

		_ = rl.SaveHistory(flattenForHistory(fullInput))
		buf.Reset()

		vm.echoLine = shownPrompt + flattenForHistory(fullInput)
		vm.interrupted.Store(false)
		if fullInput == "undo" {
			err = vm.Undo()
		} else {
			err = vm.Run(fullInput)
		}
		vm.echoLine = ""
		vm.rawOff() // a program that read keys leaves the terminal as it found it
		if vm.midLine {
			fmt.Println()
			vm.midLine = false
		}
		exiting := errors.Is(err, errExit)
		restart = errors.Is(err, errReset)
		if err != nil && !exiting {
			fmt.Println(errorLine(err, fullInput, color))
		}
		if err := vm.SaveState(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to save state: %v\n", err)
		}
		if exiting {
			break
		}
	}
	return restart
}

func main() {
	interactive := flag.Bool("i", false, "enter interactive REPL after running script files")
	noState := flag.Bool("no-state", false, "do not load or save ~/.punch/state.json")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [options] [script.rpn ...]\n\nOptions:\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Println("punch", version())
		return
	}

	scripts := flag.Args()
	persist := !*noState && (len(scripts) == 0 || *interactive)

	vm, err := NewVM(persist)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize punch: %v\n", err)
		os.Exit(1)
	}
	defer vm.CloseDB()
	defer vm.CloseFiles()
	defer vm.rawOff()

	vm.scriptMode.Store(true)
	vm.watchInterrupts()
	for _, script := range scripts {
		if err := vm.EvalFile(script); err != nil {
			if errors.Is(err, errExit) {
				if err := vm.SaveState(); err != nil {
					fmt.Fprintf(os.Stderr, "warning: failed to save state: %v\n", err)
				}
				return
			}
			fmt.Fprintf(os.Stderr, "%s: %v\n", script, err)
			vm.rawOff() // os.Exit does not run the deferred cleanup
			vm.CloseFiles()
			vm.CloseDB()
			os.Exit(1)
		}
	}

	if len(scripts) == 0 || *interactive {
		if runREPL(vm) {
			vm.CloseDB() // exec does not run the deferred closes
			vm.CloseFiles()
			vm.rawOff()
			fmt.Println("Restarting punch...")
			if err := relaunch(); err != nil {
				fmt.Fprintf(os.Stderr, "reset failed: %v\n", err)
				os.Exit(1)
			}
		} else {
			fmt.Println(farewell())
		}
	}
}
