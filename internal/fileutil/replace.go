// Package fileutil contains shared local document operations.
package fileutil

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Replace writes a complete temporary file alongside the target and preserves
// the target's permissions before renaming it into place.
func Replace(path string, data []byte) error {
	return replace(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// CheckOutput rejects aliases of an input file, including hard and symbolic links.
func CheckOutput(path string, inputs ...string) error {
	if path == "" || path == os.DevNull {
		return nil
	}
	dst, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, input := range inputs {
		if input == "" {
			continue
		}
		if src, err := os.Stat(input); err == nil && os.SameFile(src, dst) {
			return fmt.Errorf("--output must differ from the source document %q", input)
		}
	}
	if !dst.Mode().IsRegular() {
		return fmt.Errorf("cannot replace non-regular file %q", path)
	}
	return nil
}

// Write creates a new output exclusively, or stages a complete replacement of
// an existing file. Never truncate a previous report before rendering succeeds.
func Write(path string, render func(io.Writer) error) error {
	if path == os.DevNull {
		return render(io.Discard)
	}
	return create(path, render, true)
}

func WriteFile(path string, data []byte) error {
	return Write(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// Create never overwrites an existing file, even if another writer won the race.
func Create(path string, render func(io.Writer) error) error {
	return create(path, render, false)
}

func create(path string, render func(io.Writer) error, overwrite bool) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if overwrite && os.IsExist(err) {
		return replace(path, render)
	}
	if err != nil {
		return err
	}
	err = render(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func replace(path string, render func(io.Writer) error) error {
	// Rename the actual target, preserving any symlink used to reach it.
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("cannot replace non-regular file %q", path)
	}
	if info.Mode().Perm()&0o222 == 0 {
		return fmt.Errorf("cannot replace read-only file %q: %w", path, os.ErrPermission)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".docsync-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary document: %w", err)
	}
	name := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}()
	if err := render(tmp); err != nil {
		return fmt.Errorf("write temporary document: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, info.Mode().Perm()); err != nil {
		return fmt.Errorf("preserve document permissions: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace document: %w", err)
	}
	return nil
}
