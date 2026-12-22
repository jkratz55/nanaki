package gitrepo

import (
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
)

// innocentError is an error that says nothing about the clone on disk: the remote
// repository failed or refused, or the request makes no sense.
type innocentError struct{ err error }

func (e innocentError) Error() string { return e.err.Error() }

func (e innocentError) Unwrap() error { return e.err }

// innocentf is fmt.Errorf for an innocentError.
func innocentf(format string, arguments ...any) error {
	return innocentError{err: fmt.Errorf(format, arguments...)}
}

// isDamage reports whether a new clone might help against an error. go-git has a great
// many errors for damaged files, so any that is not known to be innocent counts.
func isDamage(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var innocent innocentError
	if !errors.As(err, &innocent) {
		return true
	}
	// Fetching and pushing use the clone too.
	var file *fs.PathError
	return errors.As(err, &file) || slices.ContainsFunc([]error{
		plumbing.ErrObjectNotFound, dotgit.ErrPackfileNotFound, zlib.ErrHeader, zlib.ErrChecksum,
	}, func(damage error) bool { return errors.Is(err, damage) })
}
