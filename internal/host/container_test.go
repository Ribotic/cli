package host

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ribotic/plugin-sdk/manifest"
)

// TestContainer checks what ribotic does, and tells, in the container images.
func TestContainer(t *testing.T) {
	const noUpdate, noTrust = "'ribotic update' is not supported in a container", "are not supported in this container image"
	for name, tt := range map[string]struct {
		image, allow  string
		update, trust bool
	}{
		"standalone":                  {"", "", true, true},
		"standalone, with the switch": {"", "1", true, true},
		"cli":                         {"cli", "", false, false},
		"cli, with another value":     {"cli", "0", false, false},
		"cli, with the switch":        {"cli", "1", false, true},
		"cli-dev":                     {"cli-dev", "", false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(imageVariable, tt.image)
			t.Setenv(trustVariable, tt.allow)
			w := newWorld(t)
			fromEnv := New("", "", "")
			w.Image, w.AllowTrust = fromEnv.Image, fromEnv.AllowTrust
			k := newKey(t)
			key := filepath.Join(w.dir("", map[string][]byte{"k.pub": k.Public().PEM()}), "k.pub")
			dist := w.dir("", rel(t, k, "deploy", "1.0.0", nil))
			// shows says whether a help text has a line.
			shows := func(line string, want bool, args ...string) {
				t.Helper()
				w.do(0, "Usage: ribotic", args...)
				if strings.Contains(w.out.String(), line) != want || strings.Contains(w.out.String(), "%!") {
					t.Errorf("ribotic %q: want %q %v in\n%s", args, line, want, w.out.String())
				}
			}

			shows("\n  update ", tt.update)
			shows("\n  update ", tt.update, "help")
			shows("trust", tt.trust, "help", "plugin")
			w.image("1.0.0", func(m *manifest.Manifest) { m.MinHost = "0.6.0" })
			if tt.update {
				w.do(0, "--check", "help", "update")
				w.do(1, "no such release", "update", "--check")
				w.do(1, "run 'ribotic update'", "plugin", "install", "image")
			} else {
				w.do(1, noUpdate, "help", "update")
				w.do(1, noUpdate, "update")
				w.do(1, noUpdate, "update", "--check")
				w.do(1, noUpdate, "update", "--version", "0.6.0")
				w.do(1, "take a newer version of the image", "plugin", "install", "image")
			}
			if !tt.trust {
				w.do(1, noTrust, "plugin", "trust", "deploy", "--key", key)
				w.do(1, noTrust, "plugin", "untrust", "deploy")
				w.do(1, trustVariable+"=1", "plugin", "install", "deploy", "--from", dist)
				w.AllowTrust = true
				w.do(0, "may sign the plugin", "plugin", "trust", "deploy", "--key", key)
				w.AllowTrust = false
			} else {
				w.do(0, "may sign the plugin", "plugin", "trust", "deploy", "--key", key)
			}
			// A key that is trusted already, such as in a volume, stays so.
			w.do(0, "deploy 1.0.0 is installed", "plugin", "install", "deploy", "--from", dist)
			w.do(7, "", "deploy")
			if tt.trust {
				w.do(0, "no key may sign", "plugin", "untrust", "deploy")
			}
		})
	}
}

// TestNewer checks the advice for a manifest of the future.
func TestNewer(t *testing.T) {
	for image, want := range map[string]string{"": "ribotic; run 'ribotic update'", "cli": "ribotic; take a newer version of the image"} {
		w := newWorld(t)
		w.Image = image
		files := rel(t, w.ours, "image", "1.0.0", nil)
		data := []byte(strings.Replace(string(files[manifest.File]), "\"schema\": 1", "\"schema\": 2", 1))
		for name := range files {
			if name != manifest.File && !strings.HasPrefix(name, "ribotic-") {
				files[name] = w.ours.Sign(data)
			}
		}
		files[manifest.File] = data
		w.publish("ribotic/image-foundry", "1.0.0", files, true)
		w.do(1, want, "plugin", "install", "image")
	}
}
