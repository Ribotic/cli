//go:build unix

package launch

import (
	"os"
	"syscall"
)

// Run replaces this process with the program, so signals, the terminal and the exit code
// are those of the program. It returns only with an error.
func Run(file string, args, env []string) (int, error) {
	err := syscall.Exec(file, append([]string{file}, args...), env)
	return 0, &os.PathError{Op: "exec", Path: file, Err: err}
}
