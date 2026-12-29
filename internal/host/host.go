// Package host is the ribotic command: it installs plugins, checks them and starts them,
// and it updates itself. It has no other functions.
package host

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/ribotic/plugin-sdk/manifest"
	"github.com/ribotic/plugin-sdk/sigstore"
	"github.com/ribotic/plugin-sdk/trust"

	"github.com/ribotic/cli/internal/launch"
	"github.com/ribotic/cli/internal/release"
	"github.com/ribotic/cli/internal/replace"
)

// Repository holds the source and the releases of ribotic itself.
const Repository = "ribotic/cli"

// Official are the plugins of Ribotic, with the repository of each. These names are only
// for releases that our release workflow signed; no key of a user can sign them.
var Official = map[string]string{
	"hello": "ribotic/plugin-sdk",
	"image": "ribotic/image-foundry",
}

// The exit codes of ribotic itself. A plugin has its own.
const (
	exitError = 1
	exitUsage = 2
	// exitStart says that a plugin did not start, as opposed to an error of the plugin.
	exitStart = 125
)

// Host is one run of ribotic.
type Host struct {
	Home    string
	Version string
	Commit  string
	Out     io.Writer
	Err     io.Writer

	// Image is the container image that ribotic runs in, or empty.
	Image string
	// AllowTrust allows plugin trust and untrust in the image cli.
	AllowTrust bool

	// What a test replaces.
	Official     map[string]string
	GitHub       string
	EmbeddedRoot []byte
	FetchRoot    func(context.Context) ([]byte, error)
	Workflow     func(repository string, root []byte) trust.Publisher
	Launch       func(file string, args, env []string) (int, error)
	Executable   func() (string, error)
}

// New returns the host for a release of ribotic.
func New(home, version, commit string) *Host {
	h := &Host{
		Home: home, Version: version, Commit: commit, Out: os.Stdout, Err: os.Stderr,
		Official: Official, GitHub: release.GitHub, EmbeddedRoot: sigstore.EmbeddedRoot, FetchRoot: sigstore.FetchRoot,
		Workflow: func(repository string, root []byte) trust.Publisher {
			return sigstore.Workflow{Root: root, Repository: repository, Signer: sigstore.SDKSigner}
		},
		Launch: launch.Run, Executable: executable,
	}
	h.container()
	return h
}

func (h *Host) agent() string { return "ribotic/" + h.Version }

// errUsage marks an error in the command line.
type errUsage struct{ error }

func usagef(format string, a ...any) error { return errUsage{fmt.Errorf(format, a...)} }

// Run runs a command line and returns the exit code.
func (h *Host) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return h.done(h.help(nil))
	}
	switch args[0] {
	case "help", "-h", "--help":
		return h.done(h.help(args[1:]))
	case "version", "--version":
		return h.done(h.version(args[1:]))
	}
	if !h.builtin(args[0]) {
		return h.start(args[0], args[1:])
	}
	// A plugin gets the signals itself; only the commands of ribotic stop here.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	if args[0] == "update" {
		return h.done(h.update(ctx, args[1:]))
	}
	return h.done(h.plugin(ctx, args[1:]))
}

func (h *Host) builtin(name string) bool {
	return slices.Contains([]string{"help", "version", "update", "plugin", manifest.Host}, name)
}

func (h *Host) done(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(h.Err, "ribotic:", h.text(err))
	if _, ok := errors.AsType[errUsage](err); ok {
		return exitUsage
	}
	return exitError
}

// start runs a plugin: NAME, or NAME@VERSION for a version that is not in use.
func (h *Host) start(arg string, args []string) int {
	name, version, err := split(arg)
	if err != nil {
		return h.done(usagef("unknown command %q; 'ribotic help' lists them", arg))
	}
	p, err := h.Find(name, version)
	if err != nil {
		fmt.Fprintln(h.Err, "ribotic:", h.text(err))
		return exitStart
	}
	env := append(os.Environ(), fmt.Sprintf("RIBOTIC_PROTOCOL=%d", manifest.Protocol), "RIBOTIC_VERSION="+h.Version)
	code, err := h.Launch(p.program, args, env)
	if err != nil {
		fmt.Fprintf(h.Err, "ribotic: %s does not start: %v\n", name, err)
		return exitStart
	}
	return code
}

// split reads NAME or NAME@VERSION.
func split(arg string) (name, version string, err error) {
	name, version, found := strings.Cut(arg, "@")
	if !manifest.ValidName(name) || found && !manifest.ValidVersion(version) {
		return "", "", usagef("%q: want NAME or NAME@VERSION, such as image or image@1.2.0", arg)
	}
	return name, version, nil
}

const usage = `ribotic is the command line of Ribotic. Each function is a signed plugin.

Usage: ribotic COMMAND [arguments]

Commands:
  plugin    install, update, check and remove plugins
%s  version   print the version of ribotic, or with --licenses what is in it
  help      show this text, or the commands of a plugin: ribotic help NAME
`

const usageUpdate = "  update    replace ribotic with its newest release\n"

func (h *Host) help(args []string) error {
	if len(args) > 1 {
		return usagef("help takes one name")
	}
	if len(args) == 1 && args[0] == "plugin" {
		_, err := fmt.Fprint(h.Out, h.pluginUsage())
		return err
	}
	if len(args) == 1 && args[0] == "update" {
		if !h.mayUpdate() {
			return errUpdate
		}
		_, err := fmt.Fprint(h.Out, updateUsage)
		return err
	}
	if len(args) == 1 && !h.builtin(args[0]) {
		name, version, err := split(args[0])
		if err != nil {
			return err
		}
		// From the signed manifest: help runs nothing of the plugin.
		p, err := h.Find(name, version)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(h.Out, 0, 0, 3, ' ', 0)
		fmt.Fprintf(w, "%s %s: %s\n\nUsage: ribotic %s COMMAND [arguments]\n", p.Name, p.Version, p.Summary, p.Name)
		if len(p.Commands) > 0 {
			fmt.Fprint(w, "\nCommands:\n")
		}
		for _, c := range p.Commands {
			fmt.Fprintf(w, "  %s\t%s\n", c.Name, c.Summary)
		}
		return w.Flush()
	}
	update := usageUpdate
	if !h.mayUpdate() {
		update = ""
	}
	if _, err := fmt.Fprintf(h.Out, usage, update); err != nil {
		return err
	}
	names, err := h.installed()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(h.Out, 0, 0, 3, ' ', 0)
	if len(names) > 0 {
		fmt.Fprint(w, "\nPlugins:\n")
	} else {
		fmt.Fprint(w, "\nNo plugins are installed; 'ribotic plugin install NAME' installs one.\n")
	}
	for _, name := range names {
		summary := "does not pass its check; see 'ribotic plugin verify " + name + "'"
		if p, err := h.Find(name, ""); err == nil {
			summary = p.Summary
		}
		fmt.Fprintf(w, "  %s\t%s\n", name, summary)
	}
	return w.Flush()
}

// licenses are those of everything in this program; they have to go with it.
//
//go:generate go run github.com/ribotic/plugin-sdk/cmd/ribotic-plugin licenses --out licenses.txt ../../cmd/ribotic
//go:embed licenses.txt
var licenses string

func (h *Host) version(args []string) error {
	if len(args) == 1 && args[0] == "--licenses" {
		_, err := fmt.Fprint(h.Out, licenses)
		return err
	}
	if len(args) > 0 {
		return usagef("version takes no arguments, or --licenses")
	}
	_, err := fmt.Fprintf(h.Out, "ribotic %s (commit %s, %s, %s/%s)\n", h.Version, h.Commit, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	return err
}

const updateUsage = `Usage: ribotic update [--check] [--version V]

Replaces ribotic with its newest release from GitHub, after the check of its signature.
It never does so by itself.

  --check       only say whether there is a newer release
  --version V   go to this version, also when it is older
`

func (h *Host) update(ctx context.Context, args []string) error {
	if !h.mayUpdate() {
		return errUpdate
	}
	fs := flags("update")
	check := fs.Bool("check", false, "")
	version := fs.String("version", "", "")
	if rest, err := parse(fs, args); err != nil || len(rest) > 0 {
		return cmpUsage(err, updateUsage)
	}
	if *version != "" && !manifest.ValidVersion(*version) {
		return usagef("--version %q: want a version such as 1.2.0", *version)
	}
	if !*check && *version == "" && !manifest.ValidVersion(h.Version) {
		return errors.New("this ribotic is not a release; name the one to go to with --version")
	}
	h.refreshRoot(ctx)
	p := h.Workflow(Repository, h.root())
	source := release.Latest(h.GitHub, Repository, h.agent())
	if *version != "" {
		source = release.Version(h.GitHub, Repository, *version, h.agent())
	}
	m, _, _, err := read(ctx, source, p, manifest.Host)
	if errors.Is(err, release.ErrNotFound) {
		return fmt.Errorf("there is no such release of ribotic: %w", err)
	}
	if err != nil {
		return err
	}
	newer := !manifest.ValidVersion(h.Version) || manifest.Compare(m.Version, h.Version) > 0
	switch {
	case *version != "" && m.Version != *version:
		return fmt.Errorf("%s holds version %s, not %s", source, m.Version, *version)
	case *version == "" && !newer:
		_, err := fmt.Fprintf(h.Out, "ribotic %s is the newest release\n", h.Version)
		return err
	case *check:
		_, err := fmt.Fprintf(h.Out, "ribotic %s is available, and this is %s; 'ribotic update' installs it\n", m.Version, h.Version)
		return err
	}
	program, ok := m.Program(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return fmt.Errorf("ribotic %s has no program for %s/%s", m.Version, runtime.GOOS, runtime.GOARCH)
	}
	target, err := h.Executable()
	if err != nil {
		return err
	}
	next, err := replace.New(target)
	if err != nil {
		return fmt.Errorf("ribotic cannot be replaced; is it installed for all users, or by a package manager? %w", err)
	}
	fmt.Fprintf(h.Err, "downloading ribotic %s, %.1f MB\n", m.Version, float64(program.Size)/1e6)
	source = release.Version(h.GitHub, Repository, m.Version, h.agent())
	if err := source.Save(ctx, program, next); err != nil {
		return err
	}
	if err := replace.File(next, target); err != nil {
		return errors.Join(err, os.Remove(next))
	}
	_, err = fmt.Fprintf(h.Out, "ribotic is now %s; it was %s\n", m.Version, h.Version)
	return err
}

// flags returns a flag set that says nothing by itself.
func flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse reads flags before, between and after the arguments.
func parse(fs *flag.FlagSet, args []string) (rest []string, err error) {
	for {
		if err := fs.Parse(args); err != nil {
			return nil, errUsage{err}
		}
		if fs.NArg() == 0 {
			return rest, nil
		}
		rest, args = append(rest, fs.Arg(0)), fs.Args()[1:]
	}
}

func cmpUsage(err error, text string) error {
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return errUsage{errors.New(strings.TrimSpace(text))}
	}
	return usagef("%w\n\n%s", err, strings.TrimSpace(text))
}
