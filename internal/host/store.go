package host

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/ribotic/plugin-sdk/manifest"
	"github.com/ribotic/plugin-sdk/trust"
)

// The files of ribotic, below the directory Home:
//
//	keys.json                       the keys that the user trusts, by plugin
//	trusted_root.json               the public keys of Sigstore, of the last download
//	plugins/NAME/state.json         the version in use, and where it came from
//	plugins/NAME/VERSION/           the manifest, its signature and the program
//
// A program that can write here can also replace ribotic itself: the checks at each start
// find damage and mistakes, they are no wall within one user account.

// DefaultHome returns the directory for the files of ribotic.
func DefaultHome() (string, error) {
	if dir := os.Getenv("RIBOTIC_HOME"); dir != "" {
		return filepath.Abs(dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("LocalAppData"); filepath.IsAbs(dir) {
			return filepath.Join(dir, "ribotic"), nil
		}
		return filepath.Join(home, "AppData", "Local", "ribotic"), nil
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "ribotic"), nil
	}
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "ribotic"), nil
	}
	return filepath.Join(home, ".local", "share", "ribotic"), nil
}

// state is what ribotic remembers of an installed plugin.
type state struct {
	Version string `json:"version"`
	// From is the place of a plugin that is not one of ours.
	From string `json:"from,omitzero"`
}

func (h *Host) pluginDir(name string) string { return filepath.Join(h.Home, "plugins", name) }

func (h *Host) state(name string) (state, error) {
	var s state
	err := readJSON(filepath.Join(h.pluginDir(name), "state.json"), &s)
	if errors.Is(err, os.ErrNotExist) {
		return s, fmt.Errorf("the plugin %s is not installed; 'ribotic plugin install %s' installs it", name, name)
	}
	if err == nil && !manifest.ValidVersion(s.Version) {
		err = fmt.Errorf("the state of %s names the version %q", name, s.Version)
	}
	return s, err
}

func (h *Host) setState(name string, s state) error {
	return writeJSON(filepath.Join(h.pluginDir(name), "state.json"), s)
}

// installed lists the plugins, by name.
func (h *Host) installed() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(h.Home, "plugins"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(h.pluginDir(e.Name()), "state.json")); err == nil && manifest.ValidName(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// versions lists the installed versions of a plugin, the oldest first.
func (h *Host) versions(name string) ([]string, error) {
	entries, err := os.ReadDir(h.pluginDir(name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var versions []string
	for _, e := range entries {
		if e.IsDir() && manifest.ValidVersion(e.Name()) {
			versions = append(versions, e.Name())
		}
	}
	slices.SortFunc(versions, manifest.Compare)
	return versions, nil
}

func (h *Host) keysFile() string { return filepath.Join(h.Home, "keys.json") }

// keys returns the trusted keys, by the name of the plugin they may sign.
func (h *Host) keys() (map[string]string, error) {
	keys := map[string]string{}
	err := readJSON(h.keysFile(), &keys)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return keys, err
}

func (h *Host) key(name string) (trust.Key, error) {
	keys, err := h.keys()
	if err != nil {
		return trust.Key{}, err
	}
	text, ok := keys[name]
	if !ok && !h.mayTrust() {
		return trust.Key{}, fmt.Errorf("%s is no plugin of Ribotic, and you trust no key for it; %w", name, errTrust)
	}
	if !ok {
		return trust.Key{}, fmt.Errorf("%s is no plugin of Ribotic, and you trust no key for it; 'ribotic plugin trust %s --key FILE' adds the key of its publisher", name, name)
	}
	return trust.ParseKey([]byte(text))
}

func readJSON(file string, v any) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

// writeJSON replaces a file in one step.
func writeJSON(file string, v any) error {
	data, err := json.Marshal(v, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return err
	}
	return writeFile(file, append(data, '\n'))
}

func writeFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".new-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}
