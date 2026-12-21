package buildinfo

import (
	"fmt"
	"runtime/debug"
)

// Stamped by the linker, for example:
//
//	-ldflags "-X github.com/jkratz55/nanaki/internal/buildinfo.version=1.2.3"
//
// The Makefile and the Dockerfiles refer to these names; renaming one silently
// breaks the stamping, which TestGet_ReportsStampedValues cannot detect.
var (
	version string
	commit  string
	date    string
)

// unknown is reported for a value that neither the linker nor the toolchain provided.
const unknown = "unknown"

// Info identifies one build of a Nanaki binary.
type Info struct {
	Version string // semantic version, or "dev" for an unreleased build
	Commit  string // full Git commit hash
	Date    string // commit or build time, RFC 3339
}

// String renders the build on one line, as printed by the --version flags.
func (i Info) String() string {
	return fmt.Sprintf("%s (commit %s, built %s)", i.Version, i.Commit, i.Date)
}

// Get returns the identity of the running binary.
func Get() Info {
	info := Info{Version: version, Commit: commit, Date: date}
	if build, ok := debug.ReadBuildInfo(); ok {
		info = withToolchainDefaults(info, build.Settings)
	}
	if info.Version == "" {
		info.Version = "dev"
	}
	if info.Commit == "" {
		info.Commit = unknown
	}
	if info.Date == "" {
		info.Date = unknown
	}
	return info
}

// withToolchainDefaults fills the values the linker did not stamp from the
// version-control metadata that "go build" embeds. Stamped values always win.
func withToolchainDefaults(info Info, settings []debug.BuildSetting) Info {
	for _, setting := range settings {
		switch {
		case setting.Key == "vcs.revision" && info.Commit == "":
			info.Commit = setting.Value
		case setting.Key == "vcs.time" && info.Date == "":
			info.Date = setting.Value
		}
	}
	return info
}
