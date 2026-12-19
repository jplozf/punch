package main

// File handles: fopen, fread, fwrite and friends.
//
// A handle is a plain number given by fopen. The open files belong to the
// running program: they are not saved with the session, and closing the
// program closes them.

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxOpenFiles  = 256
	maxFileRead   = 64 << 20 // bytes returned as text by one read
	maxBinaryRead = 1 << 20  // bytes returned as an array by one read
)

// ---- words that need the interpreter ----

// vmWord is like nativeWord, but its function can use the interpreter.
type vmWord struct {
	effect, summary, args string
	fn                    func(vm *VM, a []Value) (Value, error)
}

var vmWords = map[string]vmWord{}

func registerVM(category string, words map[string]vmWord) {
	for name, w := range words {
		vmWords[name] = w
		builtinDocs[name] = wordDoc{category, w.effect, w.summary}
	}
}

func (vm *VM) runVMWord(name string, w vmWord) error {
	return vm.applyWord(name, w.effect, w.args, func(a []Value) (Value, error) { return w.fn(vm, a) })
}

// ---- modes ----

// fileMode is what fopen understands: keywords such as "write binary".
type fileMode struct {
	read, write, appendTo, create, update bool
	binary                                bool
}

// parseFileMode reads the keywords of a mode. Separators are spaces, commas and +.
func parseFileMode(s string) (fileMode, error) {
	var m fileMode
	text := false
	bad := func(why string) error { return fmt.Errorf("bad file mode %q: %s", s, why) }
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ' ' || r == ',' || r == '+' }) {
		switch word {
		case "read":
			m.read = true
		case "write":
			m.write = true
		case "append":
			m.appendTo = true
		case "create":
			m.create = true
		case "update":
			m.update = true
		case "text":
			text = true
		case "binary":
			m.binary = true
		default:
			return fileMode{}, bad(fmt.Sprintf("unknown keyword %q; use read, write, append, create, update, text or binary", word))
		}
	}
	n := 0
	for _, on := range []bool{m.write, m.appendTo, m.create, m.update} {
		if on {
			n++
		}
	}
	if n > 1 {
		return fileMode{}, bad("write, append, create and update cannot be combined")
	}
	if text && m.binary {
		return fileMode{}, bad("text and binary cannot be combined")
	}
	if n == 0 {
		m.read = true // the default
	}
	return m, nil
}

func (m fileMode) osFlags() int {
	var flag int
	switch {
	case m.update:
		flag = os.O_RDWR
	case m.write:
		flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	case m.appendTo:
		flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	case m.create:
		flag = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	default:
		flag = os.O_RDONLY
	}
	if m.read && flag&os.O_WRONLY != 0 {
		flag = flag&^os.O_WRONLY | os.O_RDWR
	}
	return flag
}

func (m fileMode) canRead() bool  { return m.read || m.update }
func (m fileMode) canWrite() bool { return m.write || m.appendTo || m.create || m.update }

func (m fileMode) String() string {
	var words []string
	for _, k := range []struct {
		on   bool
		name string
	}{{m.read && !m.update, "read"}, {m.write, "write"}, {m.appendTo, "append"}, {m.create, "create"}, {m.update, "update"}} {
		if k.on {
			words = append(words, k.name)
		}
	}
	if m.binary {
		return strings.Join(append(words, "binary"), " ")
	}
	return strings.Join(append(words, "text"), " ")
}

// ---- handles ----

type fileHandle struct {
	f    *os.File
	r    *bufio.Reader
	path string
	mode fileMode
}

func (vm *VM) handle(v Value) (*fileHandle, error) {
	if v.Num == math.Trunc(v.Num) {
		if h, ok := vm.files[int(v.Num)]; ok {
			return h, nil
		}
	}
	return nil, fmt.Errorf("unknown file handle %v (closed, or from an earlier session)", showNumber(v.Num))
}

func (h *fileHandle) needRead() error {
	if !h.mode.canRead() {
		return fmt.Errorf("%s is not open for reading", shortPath(h.path))
	}
	return nil
}

func (h *fileHandle) needWrite() error {
	if !h.mode.canWrite() {
		return fmt.Errorf("%s is not open for writing", shortPath(h.path))
	}
	return nil
}

// position is where the next read or write happens.
func (h *fileHandle) position() (int64, error) {
	pos, err := h.f.Seek(0, io.SeekCurrent)
	return pos - int64(h.r.Buffered()), err // the reader has gone ahead of the program
}

// beforeWrite gives back what the reader read ahead, so that the write lands
// where the program thinks it is.
func (h *fileHandle) beforeWrite() error {
	if n := h.r.Buffered(); n > 0 {
		if _, err := h.f.Seek(-int64(n), io.SeekCurrent); err != nil {
			return err
		}
	}
	h.r.Reset(h.f)
	return nil
}

// CloseFiles closes every open file.
func (vm *VM) CloseFiles() {
	for id, h := range vm.files {
		h.f.Close()
		delete(vm.files, id)
	}
}

func wholeNumber(v Value, word, what string, min float64) (int, error) {
	if v.Num != math.Trunc(v.Num) || v.Num < min || v.Num > 1<<53 {
		return 0, fmt.Errorf("%s: %s must be a whole number of %v or more", word, what, showNumber(min))
	}
	return int(v.Num), nil
}

// ---- reading ----

func readText(h *fileHandle, count int) (string, error) {
	if count < 0 {
		data, err := io.ReadAll(io.LimitReader(h.r, maxFileRead+1))
		if err != nil {
			return "", err
		}
		if len(data) > maxFileRead {
			return "", fmt.Errorf("the rest of the file is too big to read at once (limit %d MB): read it in pieces", maxFileRead>>20)
		}
		return strings.ToValidUTF8(string(data), "\uFFFD"), nil
	}
	var b strings.Builder
	for i := 0; i < count && b.Len() <= maxFileRead; i++ {
		r, _, err := h.r.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		b.WriteRune(r)
	}
	return b.String(), nil
}

func readBytes(h *fileHandle, count int) (Value, error) {
	var data []byte
	if count < 0 {
		var err error
		if data, err = io.ReadAll(io.LimitReader(h.r, maxBinaryRead+1)); err != nil {
			return Value{}, err
		}
		if len(data) > maxBinaryRead {
			return Value{}, fmt.Errorf("the rest of the file is too big for an array (limit %d bytes): read it in pieces", maxBinaryRead)
		}
	} else {
		if count > maxBinaryRead {
			return Value{}, fmt.Errorf("fread: at most %d bytes can be read into an array at once", maxBinaryRead)
		}
		data = make([]byte, count)
		n, err := io.ReadFull(h.r, data)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return Value{}, err
		}
		data = data[:n]
	}
	items := make([]Value, len(data))
	for i, b := range data {
		items[i] = Value{Kind: KindNumber, Num: float64(b)}
	}
	return Value{Kind: KindArray, Items: items}, nil
}

func readLine(h *fileHandle) (string, error) {
	var line []byte
	got := false
	for {
		chunk, more, err := h.r.ReadLine()
		if err == io.EOF && !got {
			return "", fmt.Errorf("end of file")
		}
		if err != nil && err != io.EOF {
			return "", err
		}
		got = true
		line = append(line, chunk...)
		if len(line) > maxFileRead {
			return "", fmt.Errorf("the line is too long (limit %d MB)", maxFileRead>>20)
		}
		if !more || err == io.EOF {
			return strings.ToValidUTF8(string(line), "\uFFFD"), nil
		}
	}
}

// ---- writing ----

func dataBytes(h *fileHandle, v Value) ([]byte, error) {
	switch {
	case v.Kind == KindString:
		return []byte(v.Str), nil
	case v.Kind == KindArray && h.mode.binary:
		out := make([]byte, len(v.Items))
		for i, item := range v.Items {
			if item.Kind != KindNumber || item.Num != math.Trunc(item.Num) || item.Num < 0 || item.Num > 255 {
				return nil, fmt.Errorf("fwrite: the bytes of an array must be whole numbers from 0 to 255")
			}
			out[i] = byte(item.Num)
		}
		return out, nil
	case v.Kind == KindArray:
		return nil, fmt.Errorf("fwrite: a text file takes a string; open it with binary to write an array of bytes")
	}
	return nil, fmt.Errorf("fwrite expects a string, or an array of bytes for a binary file, not a %s", typeNames[v.Kind])
}

func (h *fileHandle) write(data []byte) error {
	if err := h.needWrite(); err != nil {
		return err
	}
	if err := h.beforeWrite(); err != nil {
		return err
	}
	_, err := h.f.Write(data)
	return err
}

// ---- the words ----

var fileWords = map[string]vmWord{
	"fopen": {`( "path" "mode" -- handle )`, "Open a file; mode keywords: read, write, append, create, update, text, binary", "ss", func(vm *VM, a []Value) (Value, error) {
		mode, err := parseFileMode(a[1].Str)
		if err != nil {
			return Value{}, err
		}
		if len(vm.files) >= maxOpenFiles {
			return Value{}, fmt.Errorf("too many open files (limit %d): close some with fclose", maxOpenFiles)
		}
		path := expandPath(a[0].Str)
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return Value{}, pathError("fopen", path, "is a directory")
		}
		f, err := os.OpenFile(path, mode.osFlags(), 0o644)
		if err != nil {
			return Value{}, err
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		if vm.files == nil {
			vm.files = map[int]*fileHandle{}
		}
		vm.nextFile++
		vm.files[vm.nextFile] = &fileHandle{f: f, r: bufio.NewReader(f), path: path, mode: mode}
		return num(vm.nextFile), nil
	}},
	"fclose": {"( handle -- )", "Close a file", "n", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		delete(vm.files, int(a[0].Num))
		return nothing, h.f.Close()
	}},
	"fread": {"( handle n -- data )", "Read n characters (text: a string) or n bytes (binary: an array); -1 reads everything left", "nn", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		if err := h.needRead(); err != nil {
			return Value{}, err
		}
		count := -1
		if a[1].Num != -1 {
			if count, err = wholeNumber(a[1], "fread", "the count", 0); err != nil {
				return Value{}, err
			}
		}
		if h.mode.binary {
			return readBytes(h, count)
		}
		s, err := readText(h, count)
		return str(s), err
	}},
	"freadln": {"( handle -- line )", "Read a line of a text file, without its line end; at the end of the file it is an error", "n", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		if err := h.needRead(); err != nil {
			return Value{}, err
		}
		if h.mode.binary {
			return Value{}, fmt.Errorf("freadln reads text: open the file without binary")
		}
		s, err := readLine(h)
		return str(s), err
	}},
	"fwrite": {"( handle data -- )", "Write a string, or an array of bytes to a binary file", "n?", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		data, err := dataBytes(h, a[1])
		if err != nil {
			return Value{}, err
		}
		return nothing, h.write(data)
	}},
	"fwriteln": {"( handle s -- )", "Write a string and a line end", "ns", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		return nothing, h.write([]byte(a[1].Str + "\n"))
	}},
	"feof?": {"( handle -- bool )", "True when there is nothing left to read", "n", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		if err := h.needRead(); err != nil {
			return Value{}, err
		}
		_, err = h.r.Peek(1)
		if err == io.EOF {
			return boolean(true), nil
		}
		return boolean(false), err
	}},
	"fseek": {"( handle pos -- )", "Move to byte position pos, counted from the start of the file", "nn", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		pos, err := wholeNumber(a[1], "fseek", "the position", 0)
		if err != nil {
			return Value{}, err
		}
		if _, err := h.f.Seek(int64(pos), io.SeekStart); err != nil {
			return Value{}, err
		}
		h.r.Reset(h.f)
		return nothing, nil
	}},
	"ftell": {"( handle -- pos )", "Current byte position in the file", "n", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		pos, err := h.position()
		return Value{Kind: KindNumber, Num: float64(pos)}, err
	}},
	"fsize": {"( handle -- n )", "Size of the file in bytes", "n", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		info, err := h.f.Stat()
		if err != nil {
			return Value{}, err
		}
		return Value{Kind: KindNumber, Num: float64(info.Size())}, nil
	}},
	"fflush": {"( handle -- )", "Make sure what was written has reached the disk", "n", func(vm *VM, a []Value) (Value, error) {
		h, err := vm.handle(a[0])
		if err != nil {
			return Value{}, err
		}
		return nothing, h.f.Sync()
	}},
	"handles": {"( -- )", "List the open files", "", func(vm *VM, _ []Value) (Value, error) {
		if len(vm.files) == 0 {
			return nothing, yellowOutput(func() error { fmt.Println("(no open files)"); return nil })
		}
		ids := make([]int, 0, len(vm.files))
		for id := range vm.files {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		return nothing, yellowOutput(func() error {
			for _, id := range ids {
				h := vm.files[id]
				pos, _ := h.position()
				fmt.Printf("  %3d  %-16s %s  (at byte %d)\n", id, h.mode, shortPath(h.path), pos)
			}
			return nil
		})
	}},
}

func init() { registerVM("Files", fileWords) }