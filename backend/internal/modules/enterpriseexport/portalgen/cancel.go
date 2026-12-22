package portalgen

import (
	"context"
	"os"
	"path/filepath"
)

// A national portal has about 180,000 files, so generation, verification,
// copy and removal each run for minutes. All of them check the optional
// context of their options between files: a worker shutdown must finish inside
// the pod's drain window.

// stopped reports why a run must end now. Without a context it never ends.
func stopped(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

// RemoveTree deletes a folder like os.RemoveAll, but stops between entries
// when ctx ends. What is left stays removable by a later call.
func RemoveTree(ctx context.Context, path string) error {
	if ctx == nil {
		return os.RemoveAll(path)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			child := filepath.Join(path, entry.Name())
			if entry.IsDir() {
				err = RemoveTree(ctx, child)
			} else if err = ctx.Err(); err == nil {
				err = os.Remove(child)
			}
			if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
