// Package fsutil holds small file helpers.
package fsutil

import (
	"os"
	"path/filepath"
)

// WriteFileAtomic replaces path with data (mode 0600) so that a crash or a full
// disk leaves either the old or the new content, never a truncated file.
func WriteFileAtomic(path string, data []byte) error {
	// Write through a symlink instead of replacing the link itself.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op once renamed
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
