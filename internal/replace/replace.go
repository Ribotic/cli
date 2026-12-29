// Package replace puts a new program in the place of the one that is running.
package replace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// old is the name of the program that was replaced. Windows does not remove a program
// that runs, but it does rename it.
func old(target string) string { return target + ".old" }

// File moves the file next to target, which New names, to target.
func File(next, target string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(next, target) // in one step: there is always a program
	}
	Clean(target)
	if err := os.Rename(target, old(target)); err != nil {
		return err
	}
	if err := os.Rename(next, target); err != nil {
		if back := os.Rename(old(target), target); back != nil {
			return errors.Join(err, fmt.Errorf("the old program is now %s: %w", old(target), back))
		}
		return err
	}
	return nil
}

// New names a file that does not exist, in the directory of target: a rename works only
// within one file system.
func New(target string) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(target), ".ribotic-new-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	return name, errors.Join(f.Close(), os.Remove(name))
}

// Clean removes what an earlier update on Windows left behind, if it can.
func Clean(target string) {
	if runtime.GOOS == "windows" {
		_ = os.Remove(old(target)) // it is there only after an update
	}
}
