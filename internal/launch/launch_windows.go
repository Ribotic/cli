package launch

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// Run starts the program with the terminal of this process, waits for it and returns its
// exit code. Ctrl+C goes to both; this process leaves it to the program. It has to receive
// the signal for that: with signal.Ignore, Windows ends this process.
func Run(file string, args, env []string) (int, error) {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	c := exec.Command(file, args...)
	c.Env, c.Stdin, c.Stdout, c.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	err := c.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), nil
	}
	return 0, err
}
