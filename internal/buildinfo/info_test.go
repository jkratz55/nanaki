package buildinfo

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInfo_String(t *testing.T) {
	info := Info{Version: "1.2.3", Commit: "abc123", Date: "2026-12-21T00:00:00Z"}

	assert.Equal(t, "1.2.3 (commit abc123, built 2026-12-21T00:00:00Z)", info.String())
}

func TestGet_ReportsStampedValues(t *testing.T) {
	stamp(t, "1.2.3", "abc123", "2026-12-21T00:00:00Z")

	assert.Equal(t, Info{Version: "1.2.3", Commit: "abc123", Date: "2026-12-21T00:00:00Z"}, Get())
}

func TestGet_NeverReturnsEmptyFields(t *testing.T) {
	stamp(t, "", "", "")

	info := Get()

	assert.Equal(t, "dev", info.Version)
	assert.NotEmpty(t, info.Commit)
	assert.NotEmpty(t, info.Date)
}

func TestWithToolchainDefaults(t *testing.T) {
	settings := []debug.BuildSetting{
		{Key: "vcs.revision", Value: "from-toolchain"},
		{Key: "vcs.time", Value: "2026-01-01T00:00:00Z"},
		{Key: "vcs.modified", Value: "true"},
	}
	tests := []struct {
		name string
		in   Info
		want Info
	}{
		{
			name: "fills missing values",
			in:   Info{Version: "1.0.0"},
			want: Info{Version: "1.0.0", Commit: "from-toolchain", Date: "2026-01-01T00:00:00Z"},
		},
		{
			name: "keeps stamped values",
			in:   Info{Version: "1.0.0", Commit: "stamped", Date: "stamped-date"},
			want: Info{Version: "1.0.0", Commit: "stamped", Date: "stamped-date"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, withToolchainDefaults(tt.in, settings))
		})
	}
}

// stamp sets the linker variables for one test and restores them afterwards.
func stamp(t *testing.T, newVersion, newCommit, newDate string) {
	t.Helper()
	oldVersion, oldCommit, oldDate := version, commit, date
	t.Cleanup(func() { version, commit, date = oldVersion, oldCommit, oldDate })
	version, commit, date = newVersion, newCommit, newDate
}
