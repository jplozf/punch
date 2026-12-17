package main

// Which file defined which word, and the "forget" word.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// resolveImport finds the file named in an import: next to the importing
// file if it is there, otherwise relative to the working directory.
func (vm *VM) resolveImport(path string) string {
	if !filepath.IsAbs(path) && vm.baseDir != "" {
		local := filepath.Join(vm.baseDir, path)
		if _, err := os.Stat(local); err == nil {
			return local
		}
	}
	return path
}

// Forget removes every definition that was made while importing the named file.
func (vm *VM) Forget(name string) (file string, count int, err error) {
	abs, absErr := filepath.Abs(vm.resolveImport(name))
	files := map[string]bool{}
	for _, src := range vm.Sources {
		files[src] = true
	}

	switch {
	case absErr == nil && files[abs]:
		file = abs
	default:
		// The file may be gone, or imported from elsewhere: match its tail.
		var matches []string
		tail := string(filepath.Separator) + filepath.Clean(name)
		for src := range files {
			if !filepath.IsAbs(name) && strings.HasSuffix(src, tail) {
				matches = append(matches, src)
			}
		}
		sort.Strings(matches)
		switch len(matches) {
		case 0:
			return "", 0, fmt.Errorf("%q not found among imported files", name)
		case 1:
			file = matches[0]
		default:
			return "", 0, fmt.Errorf("%q is ambiguous: %s", name, strings.Join(matches, ", "))
		}
	}

	for word, src := range vm.Sources {
		if src == file {
			delete(vm.Env, word)
			delete(vm.Docs, word)
			delete(vm.Sources, word)
			count++
		}
	}
	return file, count, nil
}

// Imports prints each imported file with the number of words it defined.
func (vm *VM) Imports() {
	counts := map[string]int{}
	for _, src := range vm.Sources {
		counts[src]++
	}
	if len(counts) == 0 {
		fmt.Println("(no imported libraries)")
		return
	}
	files := make([]string, 0, len(counts))
	for f := range counts {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		fmt.Printf("  %4d  %s\n", counts[f], shortPath(f))
	}
}

// countFrom is the number of words that the given file defines.
func (vm *VM) countFrom(file string) int {
	n := 0
	for _, src := range vm.Sources {
		if src == file {
			n++
		}
	}
	return n
}

// definitions writes "1 definition" or "25 definitions".
func definitions(n int) string {
	if n == 1 {
		return "1 definition"
	}
	return fmt.Sprintf("%d definitions", n)
}

// shortPath writes the home directory as ~.
func shortPath(p string) string {
	home, _ := os.UserHomeDir()
	if home != "" && strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}
