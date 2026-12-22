package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

func TestIsDamage(t *testing.T) {
	for _, err := range []error{
		errors.New("something about a file"), plumbing.ErrReferenceNotFound,
		innocentf("push: %w", plumbing.ErrObjectNotFound), innocentf("fetch: %w", &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist}),
	} {
		assert.True(t, isDamage(err), "%v", err)
	}
	// Making a new clone each time the Git host is down would only make things worse.
	for _, err := range []error{
		nil, innocentf("list: %w", transport.ErrAuthenticationRequired), fmt.Errorf("commit: %w", innocentf("x does not exist")),
		innocentf("%w: x", gitops.ErrUnknownCommit), fmt.Errorf("read: %w", context.Canceled), context.DeadlineExceeded,
	} {
		assert.False(t, isDamage(err), "%v", err)
	}
}
