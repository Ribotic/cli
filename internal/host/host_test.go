package host

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ribotic/plugin-sdk/manifest"
	"github.com/ribotic/plugin-sdk/trust"
)

// world is a user with a ribotic, and a server that stands in for GitHub.
type world struct {
	*Host
	t       *testing.T
	out     strings.Builder
	ours    trust.PrivateKey // stands in for our release workflow
	files   map[string][]byte
	started []string // the last program that was launched, and its arguments
	env     []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, ours: newKey(t), files: map[string][]byte{}}
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if data, ok := w.files[r.URL.Path]; ok {
			_, _ = rw.Write(data)
			return
		}
		http.NotFound(rw, r)
	}))
	t.Cleanup(server.Close)
	w.Host = &Host{
		Home: filepath.Join(t.TempDir(), "home"), Version: "0.5.0", Commit: "test", Out: &w.out, Err: &w.out,
		Official:  map[string]string{"image": "ribotic/image-foundry"},
		GitHub:    server.URL,
		FetchRoot: func(context.Context) ([]byte, error) { return []byte("{}"), nil },
		Workflow:  func(string, []byte) trust.Publisher { return w.ours.Public() },
		Launch: func(file string, args, env []string) (int, error) {
			w.started, w.env = append([]string{file}, args...), env
			return 7, nil
		},
		Executable: func() (string, error) { return "", errors.New("not set") },
	}
	return w
}

func newKey(t *testing.T) trust.PrivateKey {
	t.Helper()
	k, err := trust.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// rel makes the files of a release: the manifest, its signature and the program.
func rel(t *testing.T, k trust.PrivateKey, name, version string, change func(*manifest.Manifest)) map[string][]byte {
	t.Helper()
	program := []byte("program " + name + " " + version)
	file := fmt.Sprintf("ribotic-%s-%s-%s", name, runtime.GOOS, runtime.GOARCH)
	m := &manifest.Manifest{Schema: 1, Protocol: 1, Name: name, Version: version, Summary: "A plugin named " + name,
		Commands: []manifest.Command{{Name: "build", Summary: "Build it"}},
		Programs: []manifest.Program{{OS: runtime.GOOS, Arch: runtime.GOARCH, File: file, Size: int64(len(program)), SHA256: fmt.Sprintf("%x", sha256.Sum256(program))}}}
	if change != nil {
		change(m)
	}
	data, err := m.Format()
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{manifest.File: data, trust.KeySignatureFile: k.Sign(data), file: program}
}

// publish puts a release on the server, as the newest or not.
func (w *world) publish(repository, version string, files map[string][]byte, latest bool) {
	for name, data := range files {
		w.files[path.Join("/", repository, "releases/download/v"+version, name)] = data
		if latest {
			w.files[path.Join("/", repository, "releases/latest/download", name)] = data
		}
	}
}

func (w *world) image(version string, change func(*manifest.Manifest)) {
	w.publish("ribotic/image-foundry", version, rel(w.t, w.ours, "image", version, change), true)
}

// do runs a command line; want is a part of its output.
func (w *world) do(code int, want string, args ...string) {
	w.t.Helper()
	w.out.Reset()
	w.started = nil
	if got := w.Run(w.t.Context(), args); got != code || !strings.Contains(w.out.String(), want) {
		w.t.Errorf("ribotic %q: exit code %d, want %d and %q in\n%s", args, got, code, want, w.out.String())
	}
}

func (w *world) dir(name string, files map[string][]byte) string {
	w.t.Helper()
	dir := w.t.TempDir()
	for file, data := range files {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o644); err != nil {
			w.t.Fatal(err)
		}
	}
	return dir
}

func TestPlugin(t *testing.T) {
	w := newWorld(t)
	w.do(0, "No plugins are installed")
	w.do(0, "ribotic 0.5.0", "version")
	w.do(0, "github.com/sigstore/sigstore-go", "version", "--licenses")
	w.do(0, "no plugins are installed", "plugin", "list")
	w.do(exitStart, "image is not installed", "image", "build")
	w.do(1, "image has no release yet", "plugin", "install", "image")

	w.image("1.0.0", nil)
	w.do(0, "image 1.0.0 is installed", "plugin", "install", "image")
	w.do(0, "A plugin named image", "help")
	w.do(0, "Build it", "help", "image")
	w.do(7, "", "image", "build", "--help", "@x")
	if len(w.started) != 4 || !strings.Contains(w.started[0], filepath.Join("image", "1.0.0")) || !slices.Equal(w.started[1:], []string{"build", "--help", "@x"}) {
		t.Errorf("started %q", w.started)
	}
	if !slices.Contains(w.env, "RIBOTIC_PROTOCOL=1") || !slices.Contains(w.env, "RIBOTIC_VERSION=0.5.0") {
		t.Error("the plugin does not see ribotic")
	}

	w.image("1.1.0", nil)
	w.do(0, "image 1.1.0 is installed", "plugin", "update")
	w.do(0, "image 1.1.0 is the newest version, and it is here already", "plugin", "update")
	w.do(0, "1.0.0", "plugin", "list")
	w.do(7, "", "image@1.0.0", "build")
	w.do(0, "image 1.0.0 is installed", "plugin", "install", "image@1.0.0") // to go back by name
	w.do(1, "is in use", "plugin", "remove", "image@1.0.0")
	w.do(0, "image 1.1.0 is removed", "plugin", "remove", "image@1.1.0")
	w.do(exitStart, "image 1.1.0 is not installed", "image@1.1.0")
	w.do(0, "as it was signed", "plugin", "verify")
	w.do(0, "image is removed", "plugin", "remove", "image")
	w.do(exitStart, "not installed", "image")

	for _, args := range [][]string{{"plugin"}, {"plugin", "install"}, {"plugin", "install", "image@latest"}, {"plugin", "install", "../image"},
		{"plugin", "sell", "image"}, {"plugin", "list", "image"}, {"plugin", "install", "image", "--force"}, {"../image"}, {"version", "x"}} {
		w.do(exitUsage, "ribotic", args...)
	}
}

// TestAttacks are releases and files that must not run.
func TestAttacks(t *testing.T) {
	program := fmt.Sprintf("ribotic-image-%s-%s", runtime.GOOS, runtime.GOARCH)
	other := newKey(t)
	for name, tt := range map[string]struct {
		spoil func(w *world, files map[string][]byte) map[string][]byte
		err   string
	}{
		"signed by another": {func(w *world, _ map[string][]byte) map[string][]byte {
			return rel(t, other, "image", "1.1.0", nil)
		}, "is not signed by"},
		"a changed manifest": {func(_ *world, f map[string][]byte) map[string][]byte {
			f[manifest.File] = []byte(strings.Replace(string(f[manifest.File]), "A plugin", "My plugin", 1))
			return f
		}, "is not signed by"},
		"no signature": {func(_ *world, f map[string][]byte) map[string][]byte {
			delete(f, trust.KeySignatureFile)
			return f
		}, "not found"},
		"another program": {func(_ *world, f map[string][]byte) map[string][]byte {
			f[program] = []byte("PROGRAM image 1.1.0")
			return f
		}, "is not the program in the signed manifest"},
		"a longer program": {func(_ *world, f map[string][]byte) map[string][]byte {
			f[program] = append(f[program], '!')
			return f
		}, "is not the program in the signed manifest"},
		"another plugin of ours": {func(w *world, _ map[string][]byte) map[string][]byte {
			return rel(t, w.ours, "hello", "1.1.0", nil)
		}, "holds the plugin hello, not image"},
		"an old release as the newest": {func(w *world, _ map[string][]byte) map[string][]byte {
			return rel(t, w.ours, "image", "0.9.0", nil)
		}, "is here already"},
		"for a newer ribotic": {func(w *world, _ map[string][]byte) map[string][]byte {
			return rel(t, w.ours, "image", "1.1.0", func(m *manifest.Manifest) { m.MinHost = "0.6.0" })
		}, "needs ribotic 0.6.0"},
		"for another platform": {func(w *world, _ map[string][]byte) map[string][]byte {
			return rel(t, w.ours, "image", "1.1.0", func(m *manifest.Manifest) { m.Programs[0].OS = "plan9" })
		}, "has no program for"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.t = t
			w.image("1.0.0", nil)
			w.do(0, "installed", "plugin", "install", "image")
			files := tt.spoil(w, rel(t, w.ours, "image", "1.1.0", nil))
			w.files = map[string][]byte{}
			w.publish("ribotic/image-foundry", "1.1.0", files, true)
			w.do(1, tt.err, "plugin", "update")
			// The version that was here is still the one in use, and nothing is left behind.
			w.do(7, "", "image")
			if len(w.started) == 0 || !strings.Contains(w.started[0], "1.0.0") {
				t.Errorf("started %q", w.started)
			}
			entries, err := os.ReadDir(w.pluginDir("image"))
			if err != nil || len(entries) != 2 {
				t.Errorf("%v %v, want 1.0.0 and state.json", entries, err)
			}
		})
	}
}

// TestDamage changes the files of an installed plugin.
func TestDamage(t *testing.T) {
	for name, tt := range map[string]struct{ file, err string }{
		"the program":   {fmt.Sprintf("ribotic-image-%s-%s", runtime.GOOS, runtime.GOARCH), "is not the program"},
		"the manifest":  {manifest.File, "is not signed by"},
		"the signature": {trust.KeySignatureFile, "is not signed by"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.image("1.0.0", nil)
			w.do(0, "installed", "plugin", "install", "image")
			if err := os.WriteFile(filepath.Join(w.pluginDir("image"), "1.0.0", tt.file), []byte("other"), 0o755); err != nil {
				t.Fatal(err)
			}
			w.do(exitStart, tt.err, "image", "build")
			if w.started != nil {
				t.Errorf("started %q", w.started)
			}
			w.do(1, tt.err, "plugin", "verify")
			w.do(0, "does not pass its check", "help")
			w.do(0, "installed", "plugin", "install", "image") // repairs it
			w.do(7, "", "image")
		})
	}
	t.Run("a version under another name", func(t *testing.T) {
		w := newWorld(t)
		w.image("1.0.0", nil)
		w.do(0, "installed", "plugin", "install", "image")
		if err := os.Rename(filepath.Join(w.pluginDir("image"), "1.0.0"), filepath.Join(w.pluginDir("image"), "1.2.0")); err != nil {
			t.Fatal(err)
		}
		w.do(exitStart, "holds version 1.0.0", "image@1.2.0")
	})
}

func TestBlocked(t *testing.T) {
	w := newWorld(t)
	w.image("1.0.0", nil)
	w.do(0, "installed", "plugin", "install", "image")
	w.image("1.1.0", func(m *manifest.Manifest) { m.Blocked = []string{"1.0.0"} })
	w.do(0, "installed", "plugin", "update")
	w.do(exitStart, "image 1.0.0 is blocked", "image@1.0.0")
	w.do(1, "image 1.0.0 is blocked", "plugin", "install", "image@1.0.0")
}

func TestOwnKey(t *testing.T) {
	w := newWorld(t)
	k, other := newKey(t), newKey(t)
	key := filepath.Join(w.dir("", map[string][]byte{"k.pub": k.Public().PEM()}), "k.pub")
	otherKey := filepath.Join(w.dir("", map[string][]byte{"k.pub": other.Public().PEM()}), "k.pub")
	dist := w.dir("", rel(t, k, "deploy", "1.0.0", nil))

	w.do(1, "you trust no key for it", "plugin", "install", "deploy", "--from", dist)
	w.do(1, "is a name of Ribotic", "plugin", "trust", "image", "--key", key)
	w.do(1, "is a name of Ribotic", "plugin", "trust", "update", "--key", key)
	w.do(0, k.Public().Fingerprint(), "plugin", "trust", "deploy", "--key", key)
	w.do(1, "you trust another key", "plugin", "trust", "deploy", "--key", otherKey)
	w.do(1, "with --from", "plugin", "install", "deploy")
	w.do(0, "deploy 1.0.0 is installed", "plugin", "install", "deploy", "--from", dist)
	w.do(7, "", "deploy")
	w.do(0, "deploy 1.0.0 is the newest version", "plugin", "update") // from the same place

	// The key is for one plugin only, and never for one of ours.
	w.do(1, "you trust no key for it", "plugin", "install", "other", "--from", w.dir("", rel(t, k, "other", "1.0.0", nil)))
	w.do(1, "comes from its releases", "plugin", "install", "image", "--from", w.dir("", rel(t, k, "image", "1.0.0", nil)))
	w.do(1, "holds the plugin other", "plugin", "install", "deploy", "--from", w.dir("", rel(t, k, "other", "1.0.0", nil)))
	w.do(1, "want https", "plugin", "install", "deploy", "--from", "http://example.com/deploy")
	w.do(1, "without a login", "plugin", "install", "deploy", "--from", "https://me:secret@example.com/deploy")

	w.do(0, "no key may sign", "plugin", "untrust", "deploy")
	w.do(exitStart, "you trust no key for it", "deploy")
	w.do(0, "nobody that you trust", "plugin", "list")
}

func TestUpdate(t *testing.T) {
	w := newWorld(t)
	target := filepath.Join(t.TempDir(), "ribotic.exe")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	w.Executable = func() (string, error) { return target, nil }
	now := func(want string) {
		t.Helper()
		data, err := os.ReadFile(target)
		if err != nil || string(data) != want {
			t.Errorf("ribotic is %q, %v; want %q", data, err, want)
		}
	}
	w.do(1, "no such release", "update")
	w.publish(Repository, "0.6.0", rel(t, w.ours, "ribotic", "0.6.0", nil), true)
	w.do(0, "0.6.0 is available", "update", "--check")
	now("old")
	w.do(0, "ribotic is now 0.6.0", "update")
	now("program ribotic 0.6.0")

	w.publish(Repository, "0.4.0", rel(t, w.ours, "ribotic", "0.4.0", nil), true)
	w.do(0, "0.5.0 is the newest", "update") // an old release that is offered as the newest
	now("program ribotic 0.6.0")
	w.do(0, "ribotic is now 0.4.0", "update", "--version", "0.4.0")
	now("program ribotic 0.4.0")

	for name, files := range map[string]map[string][]byte{
		"is not signed by":                 rel(t, newKey(t), "ribotic", "0.7.0", nil),
		"holds the plugin image":           rel(t, w.ours, "image", "0.7.0", nil),
		"holds version 0.6.0, not 0.7.0":   rel(t, w.ours, "ribotic", "0.6.0", nil),
		"not the program in the signed ma": spoiled(rel(t, w.ours, "ribotic", "0.7.0", nil)),
	} {
		w.publish(Repository, "0.7.0", files, true)
		w.do(1, name, "update", "--version", "0.7.0")
		now("program ribotic 0.4.0")
	}
	if entries, err := os.ReadDir(filepath.Dir(target)); err != nil || len(entries) > 2 {
		t.Errorf("left behind: %v %v", entries, err)
	}
	w.Version = "devel"
	w.do(1, "is not a release", "update")
}

// spoiled changes the programs of a release after it was signed.
func spoiled(files map[string][]byte) map[string][]byte {
	for name := range files {
		if strings.HasPrefix(name, "ribotic-") {
			files[name] = []byte("spoiled")
		}
	}
	return files
}

// TestOfflineRoot checks that a failed download of the public keys stops nothing.
func TestOfflineRoot(t *testing.T) {
	w := newWorld(t)
	w.FetchRoot = func(context.Context) ([]byte, error) { return nil, errors.New("no network") }
	w.image("1.0.0", nil)
	w.do(0, "going on with the public keys of Sigstore that are here", "plugin", "install", "image")
}
