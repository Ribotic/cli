package replace

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The test program plays the program that replaces itself while it runs.
func TestMain(m *testing.M) {
	if next := os.Getenv("REPLACE_WITH"); next != "" {
		self, err := os.Executable()
		if err == nil {
			err = File(next, self)
		}
		fmt.Println("replaced:", err)
		return
	}
	os.Exit(m.Run())
}

func TestRunningProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "program.exe")
	copyFile(t, self, target)
	for _, want := range []string{"first", "second"} { // the second finds what the first left behind
		next, err := New(target)
		if err != nil {
			t.Fatal(err)
		}
		if want == "second" {
			copyFile(t, self, target) // a program again, after the text of the first round
		}
		if err := os.WriteFile(next, []byte(want), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), target)
		cmd.Env = append(os.Environ(), "REPLACE_WITH="+next)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "replaced: <nil>") {
			t.Fatalf("%v: %s", err, out)
		}
		if got, err := os.ReadFile(target); err != nil || string(got) != want {
			t.Fatalf("the program is %q, %v; want %q", got, err, want)
		}
	}
	Clean(target)
	if entries, err := os.ReadDir(filepath.Dir(target)); err != nil || len(entries) != 1 {
		t.Errorf("left behind: %v %v", entries, err)
	}
}

// TestFailed checks that the old program comes back when the new one is not there.
func TestFailed(t *testing.T) {
	target := filepath.Join(t.TempDir(), "program.exe")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := File(target+".none", target); err == nil {
		t.Error("no error")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "old" {
		t.Errorf("the program is %q, %v", got, err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, in)
	if closed := out.Close(); err != nil || closed != nil {
		t.Fatal(err, closed)
	}
}
