package catalogfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	backupPattern = "catalog-*.yaml"
	// The names sort by time.
	backupName = "catalog-20060102T150405Z.yaml"
)

// Backups is a directory with one catalog file for each export.
type Backups struct {
	Directory string
	Keep      int // how many files stay
}

// Add writes a file and removes the oldest ones. It refuses an empty catalog if there is a
// backup that is not empty: after the database was lost, the exports of the new one would
// otherwise replace the backups, one after the other, before somebody has imported them.
func (b Backups) Add(file File, now time.Time) (path string, err error) {
	existing, err := b.list()
	if err != nil {
		return "", err
	}
	if file.isEmpty() {
		if full, err := latestFull(existing); err != nil || full != "" {
			return "", errors.Join(err, fmt.Errorf("the database has no teams, clusters, environments and cost centers, but %s has some, "+
				"so nothing was written; import that file, or remove the old ones if the catalog is meant to be empty", full))
		}
	}
	path = filepath.Join(b.Directory, now.UTC().Format(backupName))
	if err := file.WriteTo(path); err != nil {
		return "", err
	}
	if existing, err = b.list(); err != nil {
		return path, err
	}
	for _, outdated := range existing[:max(len(existing)-b.Keep, 0)] {
		err = errors.Join(err, os.Remove(outdated))
	}
	return path, err
}

// list returns the paths of the backups, the oldest first.
func (b Backups) list() ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(b.Directory, backupPattern))
	slices.Sort(paths)
	return paths, err
}

// latestFull returns the path of the newest file that is not empty, or "". One that cannot
// be read may be the only copy of something, so it counts as not empty.
func latestFull(paths []string) (string, error) {
	for _, path := range slices.Backward(paths) {
		content, err := os.ReadFile(path) //nolint:gosec // The administrator chooses the directory.
		if err != nil {
			return "", err
		}
		if file, err := Parse(content); err != nil || !file.isEmpty() {
			return path, nil //nolint:nilerr // Documented above.
		}
	}
	return "", nil
}
