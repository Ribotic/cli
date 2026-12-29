package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/ribotic/plugin-sdk/manifest"
	"github.com/ribotic/plugin-sdk/trust"

	"github.com/ribotic/cli/internal/replace"
)

const pluginUsage = `Usage: ribotic plugin COMMAND

  list                          show the installed plugins
  install NAME[@VERSION]        install a plugin, or use another version of it
       [--from DIR|URL]         where the release is, of a plugin that is not of Ribotic
  update [NAME...]              install the newest version of these plugins, or of all
  verify [NAME...]              check the signature and the program of every version
  remove NAME[@VERSION]         remove a plugin, or one version that is not in use
%s
A signature says who made a plugin, not that it is safe: a plugin runs with your rights.
`

const pluginUsageTrust = `  trust NAME --key FILE         trust a public key for one plugin that is not of Ribotic
  untrust NAME                  take that back; the plugin does not start any more
`

func (h *Host) pluginUsage() string {
	if !h.mayTrust() {
		return fmt.Sprintf(pluginUsage, "")
	}
	return fmt.Sprintf(pluginUsage, pluginUsageTrust)
}

func (h *Host) plugin(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return cmpUsage(nil, h.pluginUsage())
	}
	if (args[0] == "trust" || args[0] == "untrust") && !h.mayTrust() {
		return errTrust
	}
	fs := flags("plugin " + args[0])
	from, key := new(string), new(string)
	switch args[0] {
	case "install":
		from = fs.String("from", "", "")
	case "trust":
		key = fs.String("key", "", "")
	}
	names, err := parse(fs, args[1:])
	if err != nil {
		return cmpUsage(err, h.pluginUsage())
	}
	one := func() (name, version string, err error) {
		if len(names) != 1 {
			return "", "", usagef("%s takes one plugin", fs.Name())
		}
		return split(names[0])
	}
	switch args[0] {
	case "list":
		if len(names) > 0 {
			return usagef("%s takes no names", fs.Name())
		}
		return h.list()
	case "install":
		name, version, err := one()
		if err != nil {
			return err
		}
		return h.Install(ctx, name, version, *from)
	case "update":
		return h.each(names, func(name string) error { return h.Install(ctx, name, "", "") })
	case "verify":
		return h.each(names, h.verify)
	case "remove":
		name, version, err := one()
		if err != nil {
			return err
		}
		return h.remove(name, version)
	case "trust", "untrust":
		name, version, err := one()
		if err != nil {
			return err
		}
		if version != "" {
			return usagef("%s takes a plugin without a version", fs.Name())
		}
		if args[0] == "untrust" {
			return h.untrust(name)
		}
		return h.trust(name, *key)
	}
	return usagef("unknown command %q\n\n%s", "plugin "+args[0], strings.TrimSpace(h.pluginUsage()))
}

// each does the same for the given plugins or for all, and goes on after an error.
func (h *Host) each(names []string, do func(name string) error) error {
	all, err := h.installed()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		names = all
	}
	var failed []error
	for _, name := range names {
		if !manifest.ValidName(name) {
			return usagef("%q is not the name of a plugin", name)
		}
		if _, err := h.state(name); err != nil {
			failed = append(failed, err)
		} else if err := do(name); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(failed...)
}

func (h *Host) list() error {
	names, err := h.installed()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		_, err := fmt.Fprintln(h.Out, "no plugins are installed")
		return err
	}
	w := tabwriter.NewWriter(h.Out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "PLUGIN\tIN USE\tOTHER VERSIONS\tPUBLISHER")
	for _, name := range names {
		s, err := h.state(name)
		if err != nil {
			return err
		}
		versions, err := h.versions(name)
		if err != nil {
			return err
		}
		others := []string{}
		for _, v := range versions {
			if v != s.Version {
				others = append(others, v)
			}
		}
		by := "nobody that you trust"
		if p, err := h.publisher(name); err == nil {
			by = p.String()
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", name, s.Version, strings.Join(others, " "), by)
	}
	return w.Flush()
}

func (h *Host) verify(name string) error {
	p, err := h.publisher(name)
	if err != nil {
		return err
	}
	versions, err := h.versions(name)
	if err != nil {
		return err
	}
	if len(versions) == 0 {
		return errors.New("no version is here")
	}
	var failed []error
	for _, v := range versions {
		if _, err := h.open(name, v, p); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", v, err))
			continue
		}
		fmt.Fprintf(h.Out, "%s %s: signed by %s, and the program is as it was signed\n", name, v, p)
	}
	return errors.Join(failed...)
}

func (h *Host) remove(name, version string) error {
	s, err := h.state(name)
	if err != nil {
		return err
	}
	dir := h.pluginDir(name)
	if version != "" {
		if version == s.Version {
			return fmt.Errorf("%s %s is in use; 'ribotic plugin remove %s' removes the plugin", name, version, name)
		}
		dir = filepath.Join(dir, version)
		if _, err := os.Stat(dir); err != nil {
			return fmt.Errorf("%s %s is not installed", name, version)
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	_, err = fmt.Fprintf(h.Out, "%s is removed\n", strings.TrimSuffix(name+" "+version, " "))
	return err
}

func (h *Host) trust(name, file string) error {
	if file == "" {
		return usagef("name the file of the public key with --key")
	}
	if _, official := h.Official[name]; official || h.builtin(name) {
		return fmt.Errorf("%s is a name of Ribotic: only our release workflow signs it", name)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	key, err := trust.ParseKey(data)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	keys, err := h.keys()
	if err != nil {
		return err
	}
	if have, ok := keys[name]; ok && have != string(key.PEM()) {
		return fmt.Errorf("you trust another key for %s; 'ribotic plugin untrust %s' takes that back first", name, name)
	}
	keys[name] = string(key.PEM())
	if err := writeJSON(h.keysFile(), keys); err != nil {
		return err
	}
	_, err = fmt.Fprintf(h.Out, "the key %s may sign the plugin %s, and nothing else\nAsk the publisher whether this is the right key.\n", key.Fingerprint(), name)
	return err
}

func (h *Host) untrust(name string) error {
	keys, err := h.keys()
	if err != nil {
		return err
	}
	if _, ok := keys[name]; !ok {
		return fmt.Errorf("you trust no key for %s", name)
	}
	delete(keys, name)
	if err := writeJSON(h.keysFile(), keys); err != nil {
		return err
	}
	_, err = fmt.Fprintf(h.Out, "no key may sign the plugin %s any more\n", name)
	return err
}

// executable returns the file of this program, not a link to it.
func executable() (string, error) {
	file, err := os.Executable()
	if err != nil {
		return "", err
	}
	if file, err = filepath.EvalSymlinks(file); err != nil {
		return "", err
	}
	replace.Clean(file)
	return file, nil
}
