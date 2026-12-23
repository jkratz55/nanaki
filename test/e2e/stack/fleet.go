package stack

import (
	"context"
	"os"
	"path/filepath"
)

// Fleet is the fleet repository.
type Fleet struct {
	path string // of the bare repository
}

// ReadManifest returns a file of the fleet repository, such as "redis/orders.yaml", or an error
// if there is none.
func (f *Fleet) ReadManifest(ctx context.Context, path string) (string, error) {
	return f.git(ctx, f.path, "show", "main:clusters/dev/"+path)
}

// EditManifest changes a file of the fleet repository, as somebody does who bypasses Nanaki.
func (f *Fleet) EditManifest(ctx context.Context, path string, edit func(content string) string) error {
	directory, err := os.MkdirTemp("", "nanaki-fleet-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(directory) }()
	if _, err := f.git(ctx, f.path, "clone", "--quiet", f.path, directory); err != nil {
		return err
	}
	file := filepath.Join(directory, "clusters", "dev", filepath.FromSlash(path))
	content, err := os.ReadFile(file) //nolint:gosec // The tests say which.
	if err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(edit(string(content))), 0o600); err != nil {
		return err
	}
	if _, err := f.git(ctx, directory, "-c", "user.name=Somebody", "-c", "user.email=somebody@example.com",
		"commit", "--quiet", "--all", "--message", "Edit by hand"); err != nil {
		return err
	}
	_, err = f.git(ctx, directory, "push", "--quiet", "origin", "HEAD:main")
	return err
}

func (f *Fleet) git(ctx context.Context, directory string, arguments ...string) (string, error) {
	return runProgram(ctx, directory, nil, "", "git", arguments...)
}
