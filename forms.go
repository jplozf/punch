package main

// Fields and forms in the manner of Clipper's GET and READ: field adds an
// editable field bound to a variable, read-fields lets the user fill them in.

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

const (
	fieldText = iota
	fieldNumber
	fieldBool
)

// cell is one place of a field: a template character that takes a typed
// character (class 9 # A N X ! L Y), or a literal such as the ( of a phone number.
type cell struct {
	class rune // 0 for a literal
	lit   rune
}

type formField struct {
	row, col, width     int
	name                string
	kind                int
	cells               []cell
	slotAt              []int // the cell of each slot, the places that can be typed in
	upper               bool  // @!
	yesno               bool  // a logical shown as Y/N instead of T/F
	hasPic              bool  // a numeric picture, such as 999.99
	intDigits, decimals int
	valid, when         *Value
	validMsg, hint      string
	original, committed Value

	slots    []rune
	cur      int
	full     bool // the cursor is just after the last place: there is no room to type
	insert   bool
	pristine bool
	snapshot []rune
}

func (f *formField) setPlainCells() {
	f.cells, f.slotAt = nil, nil
	for i := 0; i < f.width; i++ {
		f.slotAt = append(f.slotAt, len(f.cells))
		f.cells = append(f.cells, cell{class: 'X'})
	}
}

// newField makes a field for a variable. What the variable holds decides what is edited.
func (vm *VM) newField(row, col int, name string, width int) (*formField, error) {
	if err := checkVarName(name); err != nil {
		return nil, err
	}
	val, ok := vm.Env[name]
	if !ok {
		return nil, fmt.Errorf("undefined variable %q: give it a value before editing it in a field", name)
	}
	f := &formField{row: row, col: col, width: width, name: name, original: val, committed: val, insert: true}
	switch val.Kind {
	case KindString:
		f.kind = fieldText
	case KindNumber:
		f.kind = fieldNumber
	case KindBool:
		f.kind, f.width = fieldBool, 1
	default:
		return nil, fmt.Errorf("field expects a variable that holds a string, a number or a boolean, but %s holds a %s", name, typeName(val))
	}
	if width < 1 || width > 200 {
		return nil, fmt.Errorf("field: the width must be from 1 to 200, not %d", width)
	}
	rows, cols := screenSize()
	if row < 0 || col < 0 || row >= rows || col+f.width > cols {
		return nil, fmt.Errorf("field: row %d, column %d, width %d is off the screen (%d rows, %d columns)", row, col, f.width, rows, cols)
	}
	f.setPlainCells()
	return f, f.load(val)
}

// applyPicture sets the template and the function codes of a field.
func (f *formField) applyPicture(pic string) error {
	functions, template := "", pic
	if strings.HasPrefix(pic, "@") {
		if end := strings.IndexByte(pic, ' '); end < 0 {
			functions, template = pic[1:], ""
		} else {
			functions, template = pic[1:end], pic[end+1:]
		}
	}
	upper := false
	for _, c := range functions {
		if c != '!' {
			return fmt.Errorf("bad picture %q: only the function @! is known", pic)
		}
		upper = true
	}
	f.upper = upper
	switch {
	case template == "":
	case f.kind == fieldBool:
		if template != "L" && template != "Y" {
			return fmt.Errorf("bad picture %q: a logical field takes L (T/F) or Y (Y/N)", pic)
		}
		f.yesno = template == "Y"
	case f.kind == fieldNumber:
		if err := f.numberPicture(pic, template); err != nil {
			return err
		}
	default:
		if err := f.textPicture(pic, template); err != nil {
			return err
		}
	}
	return f.load(f.original)
}

func (f *formField) textPicture(pic, template string) error {
	runes := []rune(template)
	if len(runes) != f.width {
		return fmt.Errorf("bad picture %q: the picture must be %d characters long, like the field", pic, f.width)
	}
	var cells []cell
	var slotAt []int
	for i, r := range runes {
		if strings.ContainsRune("9#ANX!LY", r) {
			cells = append(cells, cell{class: r})
			slotAt = append(slotAt, i)
		} else {
			cells = append(cells, cell{lit: r})
		}
	}
	if len(slotAt) == 0 {
		return fmt.Errorf("bad picture %q: there is no place to type in it", pic)
	}
	f.cells, f.slotAt = cells, slotAt
	return nil
}

func (f *formField) numberPicture(pic, template string) error {
	if len(template) != f.width {
		return fmt.Errorf("bad picture %q: the picture must be %d characters long, like the field", pic, f.width)
	}
	point := strings.IndexByte(template, '.')
	digits := template
	if point >= 0 {
		digits = template[:point] + template[point+1:]
	}
	if digits == "" || strings.Trim(digits, "9#") != "" || strings.Count(template, ".") > 1 {
		return fmt.Errorf("bad picture %q: a number takes 9 for a digit and one decimal point, such as 999.99", pic)
	}
	f.hasPic, f.intDigits, f.decimals = true, len(template), 0
	if point >= 0 {
		f.intDigits, f.decimals = point, len(template)-point-1
	}
	return nil
}

// load puts a value in the field.
func (f *formField) load(v Value) error {
	f.slots = make([]rune, len(f.slotAt))
	for i := range f.slots {
		f.slots[i] = ' '
	}
	switch f.kind {
	case fieldBool:
		f.slots[0] = f.boolChar(v.Bool)
	case fieldNumber:
		text := f.numberText(v)
		if len(text) > len(f.slots) {
			return fmt.Errorf("the number %s of %s does not fit in a field of %d characters", text, f.name, len(f.slots))
		}
		copy(f.slots, []rune(text))
	default:
		runes := []rune(v.Str)
		switch {
		case len(runes) == len(f.cells) && len(f.slotAt) < len(f.cells): // a value that already has the literals
			for k, at := range f.slotAt {
				f.slots[k] = runes[at]
			}
		case len(runes) > len(f.slots):
			return fmt.Errorf("the text of %s has %d characters, more than the %d that fit in its field", f.name, len(runes), len(f.slots))
		default:
			copy(f.slots, runes)
		}
	}
	f.cur, f.full = 0, false
	return nil
}

func (f *formField) boolChar(b bool) rune {
	switch {
	case f.yesno && b:
		return 'Y'
	case f.yesno:
		return 'N'
	case b:
		return 'T'
	}
	return 'F'
}

func (f *formField) numberText(v Value) string {
	switch {
	case v.Integer:
		return strconv.FormatInt(v.Int, 10)
	case f.hasPic && f.decimals > 0:
		return strconv.FormatFloat(v.Num, 'f', f.decimals, 64)
	case f.hasPic:
		return strconv.FormatFloat(v.Num, 'f', 0, 64)
	}
	return showNumber(v.Num)
}

// render is the text of the field as it is shown.
func (f *formField) render() string {
	out := make([]rune, len(f.cells))
	k := 0
	for i, c := range f.cells {
		if c.class == 0 {
			out[i] = c.lit
		} else {
			out[i] = f.slots[k]
			k++
		}
	}
	return string(out)
}

// value reads what was typed.
func (f *formField) value() (Value, error) {
	switch f.kind {
	case fieldBool:
		return boolean(f.slots[0] == 'T' || f.slots[0] == 'Y'), nil
	case fieldNumber:
		text := strings.TrimSpace(string(f.slots))
		if text == "" {
			return f.numberValue(0), nil
		}
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return Value{}, fmt.Errorf("%q is not a number", text)
		}
		return f.numberValue(n), nil
	}
	return str(strings.TrimRight(f.render(), " ")), nil
}

// numberValue keeps an integer an integer, as long as it stays whole.
func (f *formField) numberValue(n float64) Value {
	if f.original.Integer && n == float64(int64(n)) {
		return integer(int64(n))
	}
	return Value{Kind: KindNumber, Num: n}
}

// ---- typing ----

func accepts(class, r rune) (rune, bool) {
	isDigit := r >= '0' && r <= '9'
	switch class {
	case '9':
		return r, isDigit
	case '#':
		return r, isDigit || r == ' ' || r == '+' || r == '-'
	case 'A':
		return r, unicode.IsLetter(r)
	case 'N':
		return r, unicode.IsLetter(r) || unicode.IsDigit(r)
	case '!':
		return unicode.ToUpper(r), true
	case 'L':
		u := unicode.ToUpper(r)
		return u, strings.ContainsRune("TFYN", u)
	case 'Y':
		u := unicode.ToUpper(r)
		return u, u == 'Y' || u == 'N'
	}
	return r, true // X: anything
}

// shifts says whether typing pushes the text along: only in plain text and numbers.
func (f *formField) shifts() bool {
	if f.kind == fieldNumber {
		return true
	}
	for _, at := range f.slotAt {
		if c := f.cells[at].class; c != 'X' && c != '!' {
			return false
		}
	}
	return f.kind == fieldText
}

func (f *formField) last() int { return len(f.slots) - 1 }

// typeRune handles a character; false if the field does not take it.
func (f *formField) typeRune(r rune) bool {
	switch f.kind {
	case fieldBool:
		return f.typeBool(r)
	case fieldNumber:
		return f.typeNumber(r)
	}
	if f.full {
		return false
	}
	ch, ok := accepts(f.cells[f.slotAt[f.cur]].class, r)
	if !ok {
		return false
	}
	if f.upper {
		ch = unicode.ToUpper(ch)
	}
	if f.insert && f.shifts() && f.cur < f.last() {
		if f.slots[f.last()] != ' ' {
			return false // the last character would be lost
		}
		copy(f.slots[f.cur+1:], f.slots[f.cur:f.last()])
	}
	f.slots[f.cur] = ch
	f.pristine = false
	if f.cur < f.last() {
		f.cur++
	} else {
		f.full = true // typed in the last place
	}
	return true
}

func (f *formField) typeBool(r rune) bool {
	var b bool
	switch u := unicode.ToUpper(r); {
	case u == 'Y' || u == 'T':
		b = true
	case u == 'N' || u == 'F':
		b = false
	case r == ' ':
		b = f.slots[0] != 'T' && f.slots[0] != 'Y' // space toggles
	default:
		return false
	}
	f.slots[0] = f.boolChar(b)
	return true
}

func (f *formField) typeNumber(r rune) bool {
	if !strings.ContainsRune("0123456789.-", r) || f.full {
		return false
	}
	slots := append([]rune(nil), f.slots...)
	cur := f.cur
	if f.pristine { // the first key replaces the number, as in Clipper
		for i := range slots {
			slots[i] = ' '
		}
		cur = 0
	}
	if end := len(strings.TrimRight(string(slots), " ")); cur > end {
		cur = end // typing continues the number: no gap
	}
	if cur > len(slots)-1 {
		return false
	}
	if f.insert && cur < len(slots)-1 {
		if slots[len(slots)-1] != ' ' {
			return false
		}
		copy(slots[cur+1:], slots[cur:len(slots)-1])
	}
	slots[cur] = r
	if !f.numberOK(slots) {
		return false
	}
	f.slots, f.cur, f.pristine = slots, min(cur+1, len(slots)-1), false
	f.full = cur+1 > len(slots)-1
	return true
}

// numberOK says whether the text could become a number, with the limits of the picture.
func (f *formField) numberOK(slots []rune) bool {
	text := strings.TrimRight(string(slots), " ")
	if text == "" {
		return true
	}
	body := strings.TrimPrefix(text, "-")
	parts := strings.Split(body, ".")
	if len(parts) > 2 {
		return false
	}
	for _, p := range parts {
		if strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	if f.hasPic {
		if len(parts[0]) > f.intDigits {
			return false
		}
		if len(parts) == 2 && (f.decimals == 0 || len(parts[1]) > f.decimals) {
			return false
		}
	}
	return true
}

// edit handles the keys that move in or change the text.
func (f *formField) edit(key int) bool {
	n := len(f.slots)
	switch key {
	case keyLeft:
		if !f.full { // from just after the end, Left goes to the last place
			f.cur = max(f.cur-1, 0)
		}
		f.full, f.pristine = false, false
	case keyRight:
		if f.cur == f.last() {
			f.full = f.slots[f.cur] != ' ' // after the last place, if there is a character in it
		} else {
			f.cur++
		}
		f.pristine = false
	case keyHome:
		f.cur, f.full, f.pristine = 0, false, false
	case keyEnd:
		end := len(strings.TrimRight(string(f.slots), " "))
		f.cur, f.full, f.pristine = min(end, f.last()), end > f.last(), false
	case keyIns:
		f.insert = !f.insert
		return true
	case keyBackspace:
		switch {
		case f.kind == fieldBool:
			return false
		case f.full: // the cursor is after the last character: delete it
			f.full = false
			f.deleteAt(f.cur)
		case f.cur == 0:
			return false
		default:
			f.cur--
			f.deleteAt(f.cur)
		}
		f.pristine = false
	case keyDel:
		if f.kind == fieldBool || f.full {
			return false
		}
		f.deleteAt(f.cur)
		f.pristine = false
	case 25: // Ctrl+Y: delete to the end
		if f.kind == fieldBool {
			return false
		}
		start := f.cur
		if f.full {
			start = f.last() + 1
		}
		for i := start; i < n; i++ {
			f.slots[i] = ' '
		}
		f.pristine = false
	case 21: // Ctrl+U: undo what was typed in this field
		copy(f.slots, f.snapshot)
		f.cur, f.full = 0, false
	default:
		if key < ' ' || key > unicode.MaxRune {
			return false
		}
		return f.typeRune(rune(key))
	}
	return true
}

func (f *formField) deleteAt(i int) {
	if f.shifts() && (f.insert || f.kind == fieldNumber) {
		copy(f.slots[i:], f.slots[i+1:])
		f.slots[f.last()] = ' '
		return
	}
	f.slots[i] = ' '
}

// ---- reading ----

type formAction int

const (
	actNext   formAction = iota // Tab, Down
	actEnter                    // Enter: next, and the end on the last field
	actPrev                     // Shift+Tab, Up
	actFinish                   // Ctrl+W, PgUp, PgDn
	actAbort                    // Esc
)

// evalBool runs a when or valid block, which has to leave true or false.
func (vm *VM) evalBool(b Value, what string) (bool, error) {
	before := len(vm.Stack)
	if err := vm.EvalTokens(b.Tokens); err != nil {
		return false, err
	}
	if len(vm.Stack) != before+1 || vm.Stack[before].Kind != KindBool {
		if len(vm.Stack) > before {
			vm.Stack = vm.Stack[:before]
		}
		return false, fmt.Errorf("the %s block must leave true or false", what)
	}
	ok := vm.Stack[before].Bool
	vm.Stack = vm.Stack[:before]
	return ok, nil
}

// refreshFields reloads the fields whose variable was changed behind their back, by a block.
func (vm *VM) refreshFields(fields []*formField) {
	for _, f := range fields {
		if cur, ok := vm.Env[f.name]; ok && cur.String() != f.committed.String() {
			if f.load(cur) == nil {
				f.committed = cur
			}
		}
	}
}

func (vm *VM) drawField(f *formField, focused bool) string {
	which := colUnselected
	if focused {
		which = colEnhanced
	}
	return vm.style(which) + moveTo(f.row, f.col) + f.render() + resetStyle
}

// runForm lets the user fill in the fields. It gives false if Esc was pressed,
// and then the variables are as they were.
func (vm *VM) runForm() (bool, error) {
	fields := vm.fields
	vm.fields = nil
	if len(fields) == 0 {
		return false, fmt.Errorf("the form is empty: add fields with field")
	}
	if err := vm.rawOn(); err != nil {
		return false, err
	}
	rows, cols := screenSize()
	msgRow := vm.messageRow
	if msgRow < 0 || msgRow >= rows {
		msgRow = rows - 1
	}
	for _, f := range fields { // the variables may have changed since field was called
		if v, ok := vm.Env[f.name]; ok {
			f.original, f.committed = v, v
			if err := f.load(v); err != nil {
				return false, err
			}
		}
	}
	focus := 0
	message := func(text string) {
		if r := []rune(printable(text)); len(r) > cols {
			text = string(r[:cols])
		}
		screenOut(vm.style(colStandard) + moveTo(msgRow, 0) + "\033[2K" + printable(text) + resetStyle)
	}
	paint := func() {
		var b strings.Builder
		for j, f := range fields {
			if j != focus {
				b.WriteString(vm.drawField(f, false))
			}
		}
		f := fields[focus]
		b.WriteString(vm.drawField(f, true))
		at := f.col + f.slotAt[f.cur]
		if f.full {
			at = min(at+1, cols-1)
		}
		b.WriteString(moveTo(f.row, at) + "\033[?25h")
		screenOut(b.String())
	}
	defer screenOut(moveTo(msgRow, 0) + "\033[2K\033[?25h" + resetStyle)

	// enter makes a field the current one, unless its when block says no.
	enter := func(j int) (bool, error) {
		f := fields[j]
		if f.when != nil {
			ok, err := vm.evalBool(*f.when, "when")
			if err != nil || !ok {
				return false, err
			}
			vm.refreshFields(fields)
		}
		focus = j
		f.snapshot, f.cur, f.full, f.pristine = append([]rune(nil), f.slots...), 0, false, true
		message(f.hint)
		paint()
		return true, nil
	}
	// find enters the first field that can be entered from start, going in a direction.
	find := func(start, dir int, wrap bool) (bool, error) {
		for k := 0; k < len(fields); k++ {
			j := start + dir*k
			if !wrap && (j < 0 || j >= len(fields)) {
				return false, nil
			}
			j = (j%len(fields) + len(fields)) % len(fields)
			if ok, err := enter(j); ok || err != nil {
				return ok, err
			}
		}
		return false, nil
	}
	// commit stores what was typed in the variable, and checks it when asked to.
	commit := func(f *formField, check bool) (bool, error) {
		v, err := f.value()
		if err != nil {
			screenOut("\a")
			message(err.Error())
			return false, nil
		}
		if err := vm.setVar(f.name, v); err != nil {
			return false, err
		}
		f.committed = v
		if check && f.valid != nil {
			ok, err := vm.evalBool(*f.valid, "valid")
			if err != nil {
				return false, err
			}
			vm.refreshFields(fields)
			if !ok {
				screenOut("\a")
				text := f.validMsg
				if text == "" {
					text = "Invalid entry"
				}
				message(text)
				return false, nil
			}
		}
		return true, nil
	}
	restore := func() {
		for _, f := range fields {
			if cur, ok := vm.Env[f.name]; ok && cur.String() != f.original.String() {
				vm.setVar(f.name, f.original)
			}
		}
	}

	if ok, err := find(0, 1, false); err != nil || !ok {
		return true, err // there is nothing to edit
	}
	for {
		f := fields[focus]
		act, err := vm.editField(f, paint)
		if err != nil {
			return false, err
		}
		switch act {
		case actAbort:
			restore()
			return false, nil
		case actPrev:
			if ok, err := commit(f, false); err != nil {
				return false, err
			} else if !ok {
				continue
			}
			if moved, err := find(focus-1, -1, true); err != nil {
				return false, err
			} else if !moved {
				enter(focus)
			}
		case actNext, actEnter:
			if ok, err := commit(f, true); err != nil {
				return false, err
			} else if !ok {
				paint()
				continue
			}
			moved, err := find(focus+1, 1, false)
			if err != nil {
				return false, err
			}
			if moved {
				continue
			}
			if act == actEnter {
				act = actFinish // Enter on the last field ends the form
			} else if moved, err = find(0, 1, true); err != nil || moved {
				if err != nil {
					return false, err
				}
				continue
			}
			fallthrough
		case actFinish:
			if act == actFinish {
				if ok, err := commit(f, true); err != nil {
					return false, err
				} else if !ok {
					paint()
					continue
				}
			}
			// Every field is checked, as the user may have left one with Up.
			bad := -1
			for j, g := range fields {
				if g.valid == nil || j == focus {
					continue
				}
				ok, err := vm.evalBool(*g.valid, "valid")
				if err != nil {
					return false, err
				}
				vm.refreshFields(fields)
				if !ok {
					bad = j
					text := g.validMsg
					if text == "" {
						text = "Invalid entry"
					}
					focus = j
					g.snapshot, g.cur, g.full, g.pristine = append([]rune(nil), g.slots...), 0, false, true
					screenOut("\a")
					paint()
					message(text)
					break
				}
			}
			if bad < 0 {
				return true, nil
			}
		}
	}
}

// editField reads keys until one leaves the field.
func (vm *VM) editField(f *formField, paint func()) (formAction, error) {
	for {
		key, err := vm.nextKey(-1)
		if err != nil {
			return actAbort, err
		}
		switch key {
		case 0:
		case keyEnter:
			return actEnter, nil
		case keyTab, keyDown:
			return actNext, nil
		case keyShTab, keyUp:
			return actPrev, nil
		case keyPgDn, keyPgUp, 23: // 23 is Ctrl+W
			return actFinish, nil
		case keyEsc:
			return actAbort, nil
		default:
			if !f.edit(key) {
				screenOut("\a")
				continue
			}
			paint()
		}
	}
}

// ---- the words ----

func (vm *VM) lastField(word string) (*formField, error) {
	if len(vm.fields) == 0 {
		return nil, fmt.Errorf("%s: there is no field yet: add one with field", word)
	}
	return vm.fields[len(vm.fields)-1], nil
}

func blockArg(v Value, word string) (*Value, error) {
	if v.Kind != KindBlock {
		return nil, fmt.Errorf("%s expects a { block }", word)
	}
	return &v, nil
}

func init() {
	registerVM("TUI", map[string]vmWord{
		"field": {"( row col 'var width -- )", "Add a field for editing a variable (a string, a number or a boolean) at row and column, width characters wide; read-fields edits them", "nn?n", func(vm *VM, a []Value) (Value, error) {
			row, col, err := rowCol(a[0], a[1], "field")
			if err != nil {
				return Value{}, err
			}
			if a[2].Kind != KindSymbol {
				return Value{}, fmt.Errorf("field expects the 'name of a variable")
			}
			width, err := wholeInt(a[3], "field")
			if err != nil {
				return Value{}, err
			}
			f, err := vm.newField(row, col, a[2].Str, int(width))
			if err != nil {
				return Value{}, err
			}
			if len(vm.fields) >= 500 {
				return Value{}, fmt.Errorf("a form has at most 500 fields")
			}
			vm.fields = append(vm.fields, f)
			return nothing, nil
		}},
		"field-picture": {`( "picture" -- )`, `Set the picture of the last field: "@!" for capitals, a template such as "(999) 999-9999" (9 digit, A letter, N letter or digit, X any, ! capital), "999.99" for a number, "Y" for Y/N`, "s", func(vm *VM, a []Value) (Value, error) {
			f, err := vm.lastField("field-picture")
			if err != nil {
				return Value{}, err
			}
			return nothing, f.applyPicture(a[0].Str)
		}},
		"field-valid": {`( { block } "message" -- )`, "The block must leave true for the value of the last field to be accepted; if not, the message is shown and the user stays in the field", "?s", func(vm *VM, a []Value) (Value, error) {
			f, err := vm.lastField("field-valid")
			if err != nil {
				return Value{}, err
			}
			block, err := blockArg(a[0], "field-valid")
			f.valid, f.validMsg = block, printable(a[1].Str)
			return nothing, err
		}},
		"field-when": {"( { block } -- )", "The last field can be entered only when the block leaves true", "?", func(vm *VM, a []Value) (Value, error) {
			f, err := vm.lastField("field-when")
			if err != nil {
				return Value{}, err
			}
			f.when, err = blockArg(a[0], "field-when")
			return nothing, err
		}},
		"field-hint": {`( "text" -- )`, "The text shown on the message row while the last field is current", "s", func(vm *VM, a []Value) (Value, error) {
			f, err := vm.lastField("field-hint")
			if err != nil {
				return Value{}, err
			}
			f.hint = printable(a[0].Str)
			return nothing, nil
		}},
		"read-fields": {"( -- ok )", "Let the user fill in the fields; true when accepted, false after Esc, which leaves the variables as they were", "", func(vm *VM, _ []Value) (Value, error) {
			ok, err := vm.runForm()
			return boolean(ok), err
		}},
	})
}
