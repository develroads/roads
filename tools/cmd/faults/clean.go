package main

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
)

// fresh makes the copy in dir anew from clean, which no test ever runs in, where the two are not alike: a test that was stopped has not put back what it
// changed, and a copy that is spoilt would have every later fault caught.
func fresh(clean, dir string) error {
	if alike(clean, dir) {
		return nil
	}
	return errors.Join(cleared(dir), copied(clean, dir))
}

// alike is whether two directories have the same files, with the same modes and bytes. What cannot be read is unlike.
func alike(a, b string) bool {
	x, err := modes(a)
	y, err2 := modes(b)
	if err != nil || err2 != nil || !maps.Equal(x, y) {
		return false
	}
	for name, mode := range x {
		if mode.IsDir() {
			continue
		}
		s, err := content(filepath.Join(a, name), mode)
		t, err2 := content(filepath.Join(b, name), mode)
		if err != nil || err2 != nil || !bytes.Equal(s, t) {
			return false
		}
	}
	return true
}

func modes(dir string) (map[string]fs.FileMode, error) {
	all := map[string]fs.FileMode{}
	return all, filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := e.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		all[name] = st.Mode()
		return err
	})
}

func content(name string, mode fs.FileMode) ([]byte, error) {
	switch {
	case mode.IsRegular():
		return os.ReadFile(name)
	case mode&fs.ModeSymlink != 0:
		to, err := os.Readlink(name)
		return []byte(to), err
	}
	return nil, errors.New("neither a file nor a link")
}

func copied(from, to string) error {
	all, err := modes(from)
	if err != nil {
		return err
	}
	for name, mode := range all {
		at := filepath.Join(to, name)
		if mode.IsDir() {
			err = errors.Join(err, os.MkdirAll(at, 0o755), os.Chmod(at, mode.Perm()))
			continue
		}
		b, err2 := content(filepath.Join(from, name), mode)
		err = errors.Join(err, err2, os.MkdirAll(filepath.Dir(at), 0o755))
		if mode&fs.ModeSymlink != 0 {
			err = errors.Join(err, os.Symlink(string(b), at))
		} else {
			err = errors.Join(err, os.WriteFile(at, b, 0o600), os.Chmod(at, mode.Perm()))
		}
	}
	return err
}
