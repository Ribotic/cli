// Command ribotic is the command line of Ribotic. Each function is a signed plugin.
package main

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/ribotic/cli/internal/host"
)

// version is set by the build of a release.
var version = "devel"

func main() {
	home, err := host.DefaultHome()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ribotic:", err)
		os.Exit(1)
	}
	os.Exit(host.New(home, version, commit()).Run(context.Background(), os.Args[1:]))
}

func commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	revision, dirty := "unknown", ""
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value[:min(12, len(s.Value))]
		case "vcs.modified":
			if s.Value == "true" {
				dirty = ", with changes"
			}
		}
	}
	return revision + dirty
}
