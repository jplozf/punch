package main

// cp, mv and exists?

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

const copyChunk = 1 << 20

// intoDirectory returns dst/base(src) when dst is an existing directory, as cp
// and mv do, and dst unchanged otherwise.
func intoDirectory(src, dst string) string {
	if info, err := os.Stat(dst); err == nil && info.IsDir() {
		return filepath.Join(dst, filepath.Base(src))
	}
	return dst
}

// sameFile says whether two paths are the same existing file.
func sameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// copyFile copies a regular file. The copy is written beside its destination
// and renamed into place, so that a copy that fails or is interrupted leaves
// nothing behind, and an existing destination stays whole until the end.
func (vm *VM) copyFile(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	switch {
	case info.IsDir():
		return pathError("cp", src, "is a directory (cp copies files only)")
	case !info.Mode().IsRegular():
		return pathError("cp", src, "is not a regular file")
	}
	dst = intoDirectory(src, dst)
	if sameFile(src, dst) {
		return pathError("cp", dst, "is the same file as the source")
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".punch-cp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	buf := make([]byte, copyChunk)
	for {
		if vm.interrupted.Load() {
			return errInterrupted
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err = tmp.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// moveFile renames a file or directory, copying and deleting when the two
// places are on different file systems (files only).
func (vm *VM) moveFile(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	dst = intoDirectory(src, dst)
	if sameFile(src, dst) {
		return pathError("mv", dst, "is the same file as the source")
	}
	err = os.Rename(src, dst)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if !info.Mode().IsRegular() {
		return pathError("mv", src, "cannot be moved to another file system (only files can)")
	}
	if err := vm.copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

// exists is true for a file or a directory, following links, like test -e.
func exists(path string) (bool, error) {
	_, err := os.Stat(expandPath(path))
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return false, nil
	}
	return false, err
}

func init() {
	registerVM("System", map[string]vmWord{
		"cp": {`( "from" "to" -- )`, "Copy a file; into a directory if the target is one; an existing file is replaced", "ss", func(vm *VM, a []Value) (Value, error) {
			return nothing, vm.copyFile(expandPath(a[0].Str), expandPath(a[1].Str))
		}},
		"mv": {`( "from" "to" -- )`, "Move or rename a file or directory; into a directory if the target is one", "ss", func(vm *VM, a []Value) (Value, error) {
			return nothing, vm.moveFile(expandPath(a[0].Str), expandPath(a[1].Str))
		}},
	})
	register("System", map[string]nativeWord{
		"exists?": {`( "path" -- bool )`, "True if the file or directory exists", "s", func(a []Value) (Value, error) {
			ok, err := exists(a[0].Str)
			return boolean(ok), err
		}},
	})
}
