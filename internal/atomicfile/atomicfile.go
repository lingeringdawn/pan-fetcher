// Package atomicfile writes a file by syncing a temporary sibling and
// renaming it into place, so a crash mid-write cannot leave a truncated file.
package atomicfile

import (
	"os"
	"path/filepath"
)

// WriteFile atomically replaces path with data and sets perm on the file.
// When path already exists its permissions are reset to perm.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	// Rename keeps the temporary file's mode, but be explicit for platforms
	// where the replacement keeps the destination's attributes.
	_ = os.Chmod(path, perm)
	return nil
}
