package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/ribotic/plugin-sdk/manifest"
	"github.com/ribotic/plugin-sdk/trust"

	"github.com/ribotic/cli/internal/release"
)

// publisher returns who must have signed the plugin: our release workflow for a plugin of
// Ribotic, and for any other the key that the user trusts for that name.
func (h *Host) publisher(name string) (trust.Publisher, error) {
	if repository, ok := h.Official[name]; ok {
		return h.Workflow(repository, h.root()), nil
	}
	return h.key(name)
}

// root returns the public keys of Sigstore that ribotic has.
func (h *Host) root() []byte {
	if data, err := os.ReadFile(h.rootFile()); err == nil {
		return data
	}
	return h.EmbeddedRoot
}

func (h *Host) rootFile() string { return filepath.Join(h.Home, "trusted_root.json") }

// refreshRoot gets the present public keys of Sigstore before a download. Without them the
// keys that are here still do, until Sigstore replaces one.
func (h *Host) refreshRoot(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, err := h.FetchRoot(ctx)
	if err == nil {
		err = writeFile(h.rootFile(), data)
	}
	if err != nil {
		fmt.Fprintln(h.Err, "ribotic: going on with the public keys of Sigstore that are here:", err)
	}
}

// read opens the manifest of a release and checks who signed it and what it is for.
func read(ctx context.Context, s release.Source, p trust.Publisher, name string) (m *manifest.Manifest, data, signature []byte, err error) {
	if data, err = s.Read(ctx, manifest.File); err != nil {
		return nil, nil, nil, err
	}
	if signature, err = s.Read(ctx, p.SignatureFile()); err != nil {
		return nil, nil, nil, err
	}
	if m, err = trust.Open(p, data, signature); err != nil {
		return nil, nil, nil, err
	}
	if m.Name != name {
		return nil, nil, nil, fmt.Errorf("%s holds the plugin %s, not %s", s, m.Name, name)
	}
	return m, data, signature, nil
}

// Install downloads a version of a plugin, the newest without a version, and uses it from
// then on. The newest that a server offers is never older than the one that is here: a
// server that offers an old release may want back a hole that was closed.
func (h *Host) Install(ctx context.Context, name, version, from string) error {
	if !manifest.ValidName(name) || h.builtin(name) {
		return fmt.Errorf("%q cannot be the name of a plugin", name)
	}
	repository, official := h.Official[name]
	if official && from != "" {
		return fmt.Errorf("%s is a plugin of Ribotic and comes from its releases, not from another place", name)
	}
	if official {
		h.refreshRoot(ctx)
	}
	p, err := h.publisher(name)
	if err != nil {
		return err
	}
	var latest release.Source
	if official {
		latest = release.Latest(h.GitHub, repository, h.agent())
	} else {
		if from == "" {
			s, err := h.state(name)
			if err != nil || s.From == "" {
				return fmt.Errorf("where is the release of %s? Name its directory or https address with --from", name)
			}
			from = s.From
		}
		if latest, err = release.At(from, h.agent()); err != nil {
			return fmt.Errorf("--from: %w", err)
		}
		from = latest.String()
	}
	m, data, signature, err := read(ctx, latest, p, name)
	if errors.Is(err, release.ErrNotFound) && official {
		return fmt.Errorf("%s has no release yet: %w", name, err)
	}
	if err != nil {
		return err
	}
	source := latest
	if official {
		// The newest release can change between two downloads.
		source = release.Version(h.GitHub, repository, m.Version, h.agent())
	}
	have, err := h.versions(name)
	if err != nil {
		return err
	}
	switch {
	case version == "" && len(have) > 0 && manifest.Compare(m.Version, have[len(have)-1]) < 0:
		return fmt.Errorf("%s offers %s as the newest version, and %s is here already; to go back, name the version: %s@%s",
			source, m.Version, have[len(have)-1], name, m.Version)
	case version != "" && slices.Contains(m.Blocked, version):
		return fmt.Errorf("%s %s is blocked by its publisher since %s", name, version, m.Version)
	case version != "" && version != m.Version && !official:
		return fmt.Errorf("%s holds version %s, not %s", source, m.Version, version)
	case version != "" && version != m.Version:
		source = release.Version(h.GitHub, repository, version, h.agent())
		if m, data, signature, err = read(ctx, source, p, name); err != nil {
			return err
		}
		if m.Version != version {
			return fmt.Errorf("%s holds version %s, not %s", source, m.Version, version)
		}
	}
	if err := h.fits(m); err != nil {
		return err
	}
	result := "is installed"
	if _, err := h.open(name, m.Version, p); err != nil {
		if err := h.download(ctx, source, p, m, data, signature); err != nil {
			return err
		}
	} else if s, err := h.state(name); version == "" && err == nil && s.Version == m.Version {
		result = "is the newest version, and it is here already"
	}
	if err := h.setState(name, state{Version: m.Version, From: from}); err != nil {
		return err
	}
	_, err = fmt.Fprintf(h.Out, "%s %s %s; signed by %s\n", name, m.Version, result, p)
	return err
}

// download puts a checked release in its directory, in one step.
func (h *Host) download(ctx context.Context, s release.Source, p trust.Publisher, m *manifest.Manifest, data, signature []byte) error {
	program, ok := m.Program(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return fmt.Errorf("%s %s has no program for %s/%s", m.Name, m.Version, runtime.GOOS, runtime.GOARCH)
	}
	if err := os.MkdirAll(h.pluginDir(m.Name), 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(h.pluginDir(m.Name), ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	fmt.Fprintf(h.Err, "downloading %s %s, %.1f MB\n", m.Name, m.Version, float64(program.Size)/1e6)
	if err := errors.Join(
		os.WriteFile(filepath.Join(tmp, manifest.File), data, 0o600),
		os.WriteFile(filepath.Join(tmp, p.SignatureFile()), signature, 0o600),
		s.Save(ctx, program, filepath.Join(tmp, program.File)),
	); err != nil {
		return err
	}
	dir := filepath.Join(h.pluginDir(m.Name), m.Version)
	if err := os.RemoveAll(dir); err != nil { // a damaged one
		return err
	}
	return os.Rename(tmp, dir)
}

// plugin is an installed version that passed every check.
type plugin struct {
	*manifest.Manifest
	program string
}

// open checks an installed version: the signature, the name, the version and the SHA-256
// of the program.
func (h *Host) open(name, version string, p trust.Publisher) (*plugin, error) {
	m, err := h.manifest(name, version, p)
	if err != nil {
		return nil, err
	}
	program, ok := m.Program(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return nil, fmt.Errorf("%s %s has no program for %s/%s", name, version, runtime.GOOS, runtime.GOARCH)
	}
	file := filepath.Join(h.pluginDir(name), version, program.File)
	if err := release.Check(program, file); err != nil {
		return nil, err
	}
	return &plugin{m, file}, nil
}

// manifest reads the signed manifest of an installed version.
func (h *Host) manifest(name, version string, p trust.Publisher) (*manifest.Manifest, error) {
	s, err := release.At(filepath.Join(h.pluginDir(name), version), "")
	if err != nil {
		return nil, err
	}
	m, _, _, err := read(context.Background(), s, p, name)
	if errors.Is(err, release.ErrNotFound) {
		return nil, fmt.Errorf("%s %s is not installed; 'ribotic plugin install %s@%s' installs it", name, version, name, version)
	}
	if err != nil {
		return nil, err
	}
	if m.Version != version {
		return nil, fmt.Errorf("the directory of %s %s holds version %s", name, version, m.Version)
	}
	return m, nil
}

// Find returns an installed plugin that may start: the version in use, or the given one.
func (h *Host) Find(name, version string) (*plugin, error) {
	if version == "" {
		s, err := h.state(name)
		if err != nil {
			return nil, err
		}
		version = s.Version
	}
	p, err := h.publisher(name)
	if err != nil {
		return nil, err
	}
	found, err := h.open(name, version, p)
	if err != nil {
		return nil, err
	}
	if err := h.fits(found.Manifest); err != nil {
		return nil, err
	}
	// The newest version that is here says which older ones must not run.
	versions, err := h.versions(name)
	if err != nil {
		return nil, err
	}
	if newest := versions[len(versions)-1]; newest != version {
		m, err := h.manifest(name, newest, p)
		if err != nil {
			return nil, err
		}
		if slices.Contains(m.Blocked, version) {
			return nil, fmt.Errorf("%s %s is blocked by its publisher since %s; 'ribotic plugin update %s' replaces it", name, version, newest, name)
		}
	}
	return found, nil
}

// fits checks that this ribotic is new enough for the plugin.
func (h *Host) fits(m *manifest.Manifest) error {
	if m.MinHost != "" && manifest.ValidVersion(h.Version) && manifest.Compare(h.Version, m.MinHost) < 0 {
		return fmt.Errorf("%s %s needs ribotic %s, and this is %s; run 'ribotic update'", m.Name, m.Version, m.MinHost, h.Version)
	}
	return nil
}
