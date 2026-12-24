package catalogfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBackups_Add(t *testing.T) {
	backups := Backups{Directory: t.TempDir(), Keep: 3}
	names := func() (names []string) {
		entries, err := os.ReadDir(backups.Directory)
		require.NoError(t, err)
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		return names
	}
	night := time.Date(2026, 12, 24, 2, 0, 0, 0, time.FixedZone("", 3600))
	empty := File{FormatVersion: 1, Versions: []Version{{Engine: "redis", Version: "8.12.2"}}}
	full := empty
	full.Teams = []Team{{Slug: "payments"}}

	_, err := backups.Add(empty, night)
	require.NoError(t, err, "a new installation is empty")
	require.NoError(t, os.WriteFile(filepath.Join(backups.Directory, "notes.txt"), nil, 0o600))
	for day := 1; day <= 4; day++ {
		path, err := backups.Add(full, night.AddDate(0, 0, day))
		require.NoError(t, err)
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Contains(t, string(content), "slug: payments")
	}
	kept := []string{"catalog-20261226T010000Z.yaml", "catalog-20261227T010000Z.yaml", "catalog-20261228T010000Z.yaml", "notes.txt"}
	assert.Equal(t, kept, names())

	// The database was lost, and the Portal has begun with a new one.
	_, err = backups.Add(empty, night.AddDate(0, 0, 5))
	require.ErrorContains(t, err, "catalog-20261228T010000Z.yaml has some, so nothing was written")
	assert.Equal(t, kept, names())

	// A file that cannot be read may be the only copy of something.
	backups.Directory = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(backups.Directory, "catalog-20260101T000000Z.yaml"), []byte("{"), 0o600))
	_, err = backups.Add(empty, night)
	require.ErrorContains(t, err, "nothing was written")

	backups.Directory = filepath.Join(backups.Directory, "missing")
	_, err = backups.Add(full, night)
	require.ErrorIs(t, err, os.ErrNotExist)
}
