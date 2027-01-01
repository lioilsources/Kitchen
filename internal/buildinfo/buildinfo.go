// Package buildinfo tells which build is running. It goes into the server log and into the first
// line of the installer, so that an output somebody sends back says which files they ran.
package buildinfo

import (
	"runtime/debug"
	"strings"
)

// Version is the name of a release (windows-test-2). The Makefile sets it with
// -ldflags "-X github.com/lioilsources/Kitchen/internal/buildinfo.Version=…"; empty otherwise.
var Version string

// String describes the build: release name and the commit it was built from.
func String() string {
	settings := map[string]string{}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			settings[s.Key] = s.Value
		}
	}
	return describe(Version, settings)
}

func describe(version string, settings map[string]string) string {
	var parts []string
	if version != "" {
		parts = append(parts, version)
	}
	if rev := settings["vcs.revision"]; rev != "" {
		if len(rev) > 7 {
			rev = rev[:7]
		}
		if settings["vcs.modified"] == "true" {
			rev += "+"
		}
		if day, _, ok := strings.Cut(settings["vcs.time"], "T"); ok {
			rev += " " + day
		}
		parts = append(parts, rev)
	}
	if len(parts) == 0 {
		return "dev"
	}
	return strings.Join(parts, ", ")
}
