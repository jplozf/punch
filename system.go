package main

// System words: files, directories, the editor, and JSON.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxJSONSize = 64 << 20

// nothing is returned by words that leave no result on the stack.
var nothing = Value{Kind: "none"}

// expandPath replaces a leading ~ with the home directory.
func expandPath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func pathError(op, path, msg string) error {
	return &fs.PathError{Op: op, Path: path, Err: errors.New(msg)}
}

// ---- JSON conversion ----

func toJSON(v Value) (any, error) {
	switch v.Kind {
	case KindNumber:
		if v.Integer {
			return v.Int, nil
		}
		if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			return nil, fmt.Errorf("cannot store %v in JSON", v.Num)
		}
		return v.Num, nil
	case KindString:
		return v.Str, nil
	case KindBool:
		return v.Bool, nil
	case KindArray:
		out := make([]any, len(v.Items))
		for i, item := range v.Items {
			j, err := toJSON(item)
			if err != nil {
				return nil, err
			}
			out[i] = j
		}
		return out, nil
	case KindDict:
		out := make(map[string]any, len(v.Entries))
		for k, item := range v.Entries {
			j, err := toJSON(item)
			if err != nil {
				return nil, err
			}
			out[k] = j
		}
		return out, nil
	}
	return nil, fmt.Errorf("cannot store a %s in JSON", v.Kind)
}

func fromJSON(x any) (Value, error) {
	switch x := x.(type) {
	case json.Number:
		n, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsInf(n, 0) {
			return Value{}, fmt.Errorf("bad JSON: number %s is out of range", x)
		}
		return Value{Kind: KindNumber, Num: n}, nil
	case string:
		return str(x), nil
	case bool:
		return boolean(x), nil
	case []any:
		items := make([]Value, len(x))
		for i, item := range x {
			v, err := fromJSON(item)
			if err != nil {
				return Value{}, err
			}
			items[i] = v
		}
		return Value{Kind: KindArray, Items: items}, nil
	case map[string]any:
		entries := make(map[string]Value, len(x))
		for k, item := range x {
			v, err := fromJSON(item)
			if err != nil {
				return Value{}, fmt.Errorf("%w (in %q)", err, k)
			}
			entries[k] = v
		}
		return Value{Kind: KindDict, Entries: entries}, nil
	}
	return Value{}, fmt.Errorf("bad JSON: null is not supported")
}

func parseJSON(data []byte) (Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var x any
	if err := dec.Decode(&x); err != nil {
		return Value{}, fmt.Errorf("bad JSON: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Value{}, fmt.Errorf("bad JSON: unexpected data after the value")
	}
	return fromJSON(x)
}

// ---- directory listing ----

func listDir(path string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(expandPath(path))
	if err != nil {
		return nil, err
	}
	return entries, nil
}

func printDir() error {
	entries, err := listDir(".")
	if err != nil {
		return err
	}
	// Directories first, then files; each group in name order.
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].IsDir() && !entries[j].IsDir()
	})
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue // removed while listing
		}
		kind, size, name := "-", fmt.Sprint(info.Size()), e.Name()
		switch {
		case e.IsDir():
			kind, size, name = "d", "-", name+"/"
		case info.Mode()&fs.ModeSymlink != 0:
			kind = "l"
		}
		fmt.Printf("%s %10s  %s  %s\n", kind, size, info.ModTime().Format("2006-01-02 15:04"), name)
	}
	if len(entries) == 0 {
		fmt.Println("(empty directory)")
	}
	return nil
}

// ---- the words ----

var systemWords = map[string]nativeWord{
	"pwd": {"( -- s )", "Push the current directory", "", func([]Value) (Value, error) {
		dir, err := os.Getwd()
		return str(dir), err
	}},
	"cd": {"( s -- )", "Change the current directory (~ is your home)", "s", func(a []Value) (Value, error) {
		return nothing, os.Chdir(expandPath(a[0].Str))
	}},
	"dir": {"( -- )", "List the current directory", "", func([]Value) (Value, error) {
		return nothing, yellowOutput(printDir)
	}},
	"ls": {"( s -- arr )", "Names in a directory, folders ending with /", "s", func(a []Value) (Value, error) {
		entries, err := listDir(a[0].Str)
		if err != nil {
			return Value{}, err
		}
		names := []Value{}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			names = append(names, str(name))
		}
		return Value{Kind: KindArray, Items: names}, nil
	}},
	"mkdir": {"( s -- )", "Create a directory and any missing parents", "s", func(a []Value) (Value, error) {
		return nothing, os.MkdirAll(expandPath(a[0].Str), 0o755)
	}},
	"rm": {"( s -- )", "Delete a file (never a directory)", "s", func(a []Value) (Value, error) {
		path := expandPath(a[0].Str)
		info, err := os.Lstat(path)
		if err != nil {
			return Value{}, err
		}
		if info.IsDir() {
			return Value{}, pathError("rm", path, "is a directory (use rmdir)")
		}
		return nothing, os.Remove(path)
	}},
	"rmdir": {"( s -- )", "Delete an empty directory", "s", func(a []Value) (Value, error) {
		path := expandPath(a[0].Str)
		info, err := os.Lstat(path)
		if err != nil {
			return Value{}, err
		}
		if !info.IsDir() {
			return Value{}, pathError("rmdir", path, "not a directory (use rm)")
		}
		return nothing, os.Remove(path) // fails if the directory is not empty
	}},
	">json": {"( val -- s )", "Convert a value to a JSON string", "?", func(a []Value) (Value, error) {
		j, err := toJSON(a[0])
		if err != nil {
			return Value{}, err
		}
		data, err := json.Marshal(j)
		return str(string(data)), err
	}},
	"json>": {"( s -- val )", "Parse a JSON string", "s", func(a []Value) (Value, error) {
		return parseJSON([]byte(a[0].Str))
	}},
	"write-json": {"( val file -- )", "Write a value to a JSON file", "?s", func(a []Value) (Value, error) {
		j, err := toJSON(a[0])
		if err != nil {
			return Value{}, err
		}
		data, err := json.MarshalIndent(j, "", "  ")
		if err != nil {
			return Value{}, err
		}
		return nothing, os.WriteFile(expandPath(a[1].Str), append(data, '\n'), 0o644)
	}},
	"read-json": {"( file -- val )", "Read a value from a JSON file", "s", func(a []Value) (Value, error) {
		path := expandPath(a[0].Str)
		info, err := os.Stat(path)
		if err != nil {
			return Value{}, err
		}
		if info.Size() > maxJSONSize {
			return Value{}, fmt.Errorf("%s is too big to read (limit %d MB)", path, maxJSONSize>>20)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return Value{}, err
		}
		v, err := parseJSON(data)
		if err != nil {
			return Value{}, fmt.Errorf("%s: %w", path, err)
		}
		return v, nil
	}},
}

func init() {
	register("System", systemWords)
	builtinDocs["edit"] = wordDoc{"System", "( file -- )", "Edit a file with $VISUAL or $EDITOR"}
}

// editorCommand picks the editor: $VISUAL, $EDITOR, then nano or vi.
func editorCommand() ([]string, error) {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if fields := strings.Fields(os.Getenv(name)); len(fields) > 0 {
			return fields, nil
		}
	}
	for _, name := range []string{"nano", "vi"} {
		if path, err := exec.LookPath(name); err == nil {
			return []string{path}, nil
		}
	}
	return nil, errors.New("no editor found: set $EDITOR")
}

// Edit runs the editor on a file and waits for it.
func (vm *VM) Edit(path string) error {
	cmd, err := editorCommand()
	if err != nil {
		return err
	}
	c := exec.Command(cmd[0], append(cmd[1:], expandPath(path))...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	start := time.Now()
	err = c.Run()
	// Ctrl+C inside the editor is for the editor, not for the program.
	vm.interrupted.Store(false)
	vm.midLine = false
	if err != nil {
		return fmt.Errorf("editor failed: %v (after %s)", err, time.Since(start).Round(time.Second))
	}
	return nil
}
