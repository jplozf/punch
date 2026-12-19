package main

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
}

func readBack(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// noDebris fails if a directory holds a temporary file left by cp.
func noDebris(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".punch-cp-") {
			t.Errorf("temporary file %s was left in %s", e.Name(), dir)
		}
	}
}

func TestExists(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	write(t, file, "x", 0o644)
	os.Symlink(file, filepath.Join(dir, "link"))
	os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "broken"))
	vm := newTestVM(t)
	for path, want := range map[string]string{
		file:                         "true",
		dir:                          "true", // directories count
		filepath.Join(dir, "no.txt"): "false",
		filepath.Join(dir, "link"):   "true",
		filepath.Join(dir, "broken"): "false", // follows links, like test -e
		filepath.Join(file, "child"): "false", // a file is not a directory
		"~":                          "true",
	} {
		vm.Run("clear")
		if err := vm.Run(`"` + path + `" exists?`); err != nil || inline(vm) != "stack: [ "+want+" ]" {
			t.Errorf("%s: %v %s, want %s", path, err, inline(vm), want)
		}
	}
	if err := vm.Run(`5 exists?`); err == nil || errorCode(err) != 3 {
		t.Errorf("wrong type: %v", err)
	}
}

func TestCp(t *testing.T) {
	dir := t.TempDir()
	vm := newTestVM(t)
	run := func(code string) error { return vm.Run(code) }
	src := filepath.Join(dir, "src.sh")
	write(t, src, "#!/bin/sh\necho hi\n", 0o755)

	// A plain copy keeps the content and the permissions.
	dst := filepath.Join(dir, "copy.sh")
	if err := run(`"` + src + `" "` + dst + `" cp`); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(dst)
	if readBack(t, dst) != readBack(t, src) || info.Mode().Perm() != 0o755 {
		t.Errorf("copy differs: %q %v", readBack(t, dst), info.Mode())
	}
	if len(vm.Stack) != 0 {
		t.Error("cp must leave nothing on the stack")
	}

	// An existing file is replaced, and the source is untouched.
	write(t, dst, "old content that is longer than the new one......", 0o600)
	if err := run(`"` + src + `" "` + dst + `" cp`); err != nil || readBack(t, dst) != "#!/bin/sh\necho hi\n" {
		t.Errorf("overwrite: %v %q", err, readBack(t, dst))
	}

	// Into a directory.
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	if err := run(`"` + src + `" "` + sub + `" cp`); err != nil || readBack(t, filepath.Join(sub, "src.sh")) != readBack(t, src) {
		t.Errorf("into a directory: %v", err)
	}

	// Empty and large files.
	write(t, filepath.Join(dir, "empty"), "", 0o644)
	big := make([]byte, 3*copyChunk+12345)
	rand.New(rand.NewSource(1)).Read(big)
	os.WriteFile(filepath.Join(dir, "big"), big, 0o644)
	if err := run(`"` + filepath.Join(dir, "empty") + `" "` + filepath.Join(dir, "empty2") + `" cp "` + filepath.Join(dir, "big") + `" "` + filepath.Join(dir, "big2") + `" cp`); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "big2")); !bytes.Equal(got, big) {
		t.Error("large copy differs")
	}
	if info, err := os.Stat(filepath.Join(dir, "empty2")); err != nil || info.Size() != 0 {
		t.Errorf("empty copy: %v", err)
	}

	// Things that must fail, with E0007 and nothing left behind.
	for name, code := range map[string]string{
		"missing source":         `"` + filepath.Join(dir, "nope") + `" "` + filepath.Join(dir, "x") + `" cp`,
		"a directory":            `"` + sub + `" "` + filepath.Join(dir, "x") + `" cp`,
		"missing target folder":  `"` + src + `" "` + filepath.Join(dir, "no", "such", "x") + `" cp`,
		"onto itself":            `"` + src + `" "` + src + `" cp`,
		"into its own directory": `"` + filepath.Join(sub, "src.sh") + `" "` + sub + `" cp`,
	} {
		before := readBack(t, src)
		if err := run(code); err == nil || errorCode(err) != 7 {
			t.Errorf("%s: got %v (E%04d), want E0007", name, err, errorCode(err))
		}
		if readBack(t, src) != before {
			t.Errorf("%s: the source changed", name)
		}
	}
	if err := run(`1 "x" cp`); err == nil || errorCode(err) != 3 {
		t.Errorf("wrong type: %v", err)
	}
	for _, d := range []string{dir, sub} {
		noDebris(t, d)
	}
}

func TestCpInterrupted(t *testing.T) {
	dir := t.TempDir()
	vm := newTestVM(t)
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	write(t, src, strings.Repeat("x", 5000), 0o644)
	write(t, dst, "precious", 0o644)

	vm.interrupted.Store(true)
	if err := vm.copyFile(src, dst); err != errInterrupted {
		t.Errorf("got %v", err)
	}
	// An interrupted copy leaves the old target whole and no temporary file.
	if readBack(t, dst) != "precious" {
		t.Errorf("the target was damaged: %q", readBack(t, dst))
	}
	noDebris(t, dir)
}

func TestMv(t *testing.T) {
	dir := t.TempDir()
	vm := newTestVM(t)
	run := func(code string) error { return vm.Run(code) }
	p := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }

	// Rename a file.
	write(t, p("a.txt"), "A", 0o644)
	if err := run(`"` + p("a.txt") + `" "` + p("b.txt") + `" mv`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p("a.txt")); err == nil || readBack(t, p("b.txt")) != "A" {
		t.Error("rename failed")
	}
	// Move into a directory, replacing a file of the same name.
	os.Mkdir(p("d"), 0o755)
	write(t, p("d", "b.txt"), "old", 0o644)
	if err := run(`"` + p("b.txt") + `" "` + p("d") + `" mv`); err != nil || readBack(t, p("d", "b.txt")) != "A" {
		t.Errorf("into a directory: %v %q", err, readBack(t, p("d", "b.txt")))
	}
	// A directory with its content.
	write(t, p("tree", "x", "y.txt"), "Y", 0o644)
	if err := run(`"` + p("tree") + `" "` + p("moved") + `" mv`); err != nil || readBack(t, p("moved", "x", "y.txt")) != "Y" {
		t.Errorf("directory: %v", err)
	}
	if exists, _ := exists(p("tree")); exists {
		t.Error("the old directory is still there")
	}

	for name, code := range map[string]string{
		"missing source":  `"` + p("nope") + `" "` + p("x") + `" mv`,
		"onto itself":     `"` + p("moved") + `" "` + p("moved") + `" mv`,
		"into itself":     `"` + p("moved") + `" "` + p("moved", "x", "inside") + `" mv`,
		"missing folder":  `"` + p("d", "b.txt") + `" "` + p("no", "such", "x") + `" mv`,
		"dir onto a file": `"` + p("moved") + `" "` + p("d", "b.txt") + `" mv`,
	} {
		if err := run(code); err == nil || errorCode(err) != 7 {
			t.Errorf("%s: got %v (E%04d), want E0007", name, err, errorCode(err))
		}
	}
	if readBack(t, p("d", "b.txt")) != "A" {
		t.Error("a failed mv damaged a file")
	}
}

// Moving across file systems falls back to copy and delete; /dev/shm is
// usually a different one from the temporary directory.
func TestMvAcrossFileSystems(t *testing.T) {
	shm, err := os.MkdirTemp("/dev/shm", "punch-test-")
	if err != nil {
		t.Skip("no /dev/shm")
	}
	defer os.RemoveAll(shm)
	dir := t.TempDir()
	si, _ := os.Stat(dir)
	di, _ := os.Stat(shm)
	if os.SameFile(si, di) {
		t.Skip("same file system")
	}
	vm := newTestVM(t)
	src := filepath.Join(dir, "move.bin")
	write(t, src, strings.Repeat("0123456789", 100000), 0o640)
	dst := filepath.Join(shm, "moved.bin")
	if err := vm.Run(`"` + src + `" "` + dst + `" mv`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err == nil {
		t.Error("the source was not removed")
	}
	if got := readBack(t, dst); len(got) != 1000000 || got[:10] != "0123456789" {
		t.Errorf("content: %d bytes", len(got))
	}
	// A directory cannot cross, and says so.
	write(t, filepath.Join(dir, "tree", "f"), "x", 0o644)
	if err := vm.Run(`"` + filepath.Join(dir, "tree") + `" "` + filepath.Join(shm, "tree") + `" mv`); err == nil || !strings.Contains(err.Error(), "another file system") || errorCode(err) != 7 {
		t.Errorf("directory across file systems: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tree", "f")); err != nil {
		t.Error("the directory was damaged")
	}
}
