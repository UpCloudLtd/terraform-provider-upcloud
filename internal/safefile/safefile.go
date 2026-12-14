// Package safefile reads and writes single files through [os.Root]. Each call opens the
// directory of the path as a root, so the file name cannot escape that directory.
package safefile

import (
	"fmt"
	"os"
	"path/filepath"
)

// ReadFile reads the file at p.
func ReadFile(p string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(p))
	if err != nil {
		return nil, fmt.Errorf("open directory of %s: %w", p, err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(filepath.Base(p))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", p, err)
	}
	return b, nil
}

// WriteFile writes data to the file at p, creating or truncating it.
func WriteFile(p string, data []byte, perm os.FileMode) error {
	root, err := os.OpenRoot(filepath.Dir(p))
	if err != nil {
		return fmt.Errorf("open directory of %s: %w", p, err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(filepath.Base(p), data, perm); err != nil {
		return fmt.Errorf("write %s: %w", p, err)
	}
	return nil
}
