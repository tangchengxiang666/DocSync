// Package fileutil contains shared local document operations.
package fileutil

import (
	"fmt"
	"os"
	"path/filepath"
)

// Replace writes a complete temporary file alongside the target and preserves
// the target's permissions before renaming it into place.
func Replace(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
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
	if _, err := tmp.Write(data); err != nil {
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
