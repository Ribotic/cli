package launch

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

const role = "RIBOTIC_TEST_ROLE"

// TestMain lets the test binary also be ribotic and the plugin.
func TestMain(m *testing.M) {
	switch os.Getenv(role) {
	case "host":
		code, err := Run(os.Args[0], nil, append(os.Environ(), role+"=plugin"))
		if err != nil {
			code = 1
		}
		os.Exit(code)
	case "plugin":
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		fmt.Println("ready")
		select {
		case <-c:
			time.Sleep(300 * time.Millisecond) // the plugin cleans up
			os.Exit(42)
		case <-time.After(20 * time.Second):
			os.Exit(3)
		}
	}
	os.Exit(m.Run())
}

// TestInterrupt checks that ribotic waits for a plugin that stops after Ctrl+C. It sends
// Ctrl+Break, the only one that Windows can send to one group; Go makes no difference.
func TestInterrupt(t *testing.T) {
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(), role+"=host")
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("the plugin says %q, %v", line, err)
	}
	send := syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	if ok, _, err := send.Call(syscall.CTRL_BREAK_EVENT, uintptr(c.Process.Pid)); ok == 0 {
		t.Fatal(err)
	}
	err = c.Wait()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 42 {
		t.Errorf("ribotic ends with %v, want the exit code 42 of the plugin", err)
	}
}
