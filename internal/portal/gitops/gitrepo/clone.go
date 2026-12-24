package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"time"

	"github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/utils/merkletrie"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

const remoteName = "origin"

// clone is a copy of the target branch on disk, without a worktree. It is not safe for
// concurrent use.
type clone struct {
	repository *git.Repository
	remote     *git.Remote
	auth       transport.AuthMethod
	branch     plumbing.ReferenceName // the target branch
}

// newClone replaces what is in directory with an empty repository that knows the target
// branch. Without a name for that, it is the default branch of the remote repository.
func newClone(ctx context.Context, directory, url, branch string, auth transport.AuthMethod) (*clone, error) {
	if err := os.RemoveAll(directory); err != nil {
		return nil, fmt.Errorf("delete the previous clone: %w", err)
	}
	repository, err := git.PlainInit(directory, true)
	if err != nil {
		return nil, fmt.Errorf("create a clone: %w", err)
	}
	remote, err := repository.CreateRemote(&gitconfig.RemoteConfig{Name: remoteName, URLs: []string{url}})
	if err != nil {
		return nil, fmt.Errorf("create a clone: %w", err)
	}
	c := &clone{repository: repository, remote: remote, auth: auth, branch: plumbing.NewBranchReferenceName(branch)}
	if branch != "" {
		return c, nil
	}
	head, found, err := c.remoteReference(ctx, plumbing.HEAD)
	if err != nil {
		return nil, err
	}
	if !found || head.Type() != plumbing.SymbolicReference {
		return nil, innocentf("the fleet repository names no default branch: set gitops.branch")
	}
	c.branch = head.Target()
	return c, nil
}

// fetch gets the head of the target branch.
func (c *clone) fetch(ctx context.Context) (string, error) {
	local := plumbing.NewRemoteReferenceName(remoteName, c.branch.Short())
	err := c.remote.FetchContext(ctx, &git.FetchOptions{
		RemoteName: remoteName, Auth: c.auth, Tags: git.NoTags,
		// The plus sign accepts a rewritten history.
		RefSpecs: []gitconfig.RefSpec{gitconfig.RefSpec("+" + c.branch + ":" + local)},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return "", innocentf("fetch %s: %w", c.branch.Short(), err)
	}
	head, err := c.repository.Reference(local, true)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", c.branch.Short(), err)
	}
	return head.Hash().String(), nil
}

func (c *clone) commit(id string) (*object.Commit, error) {
	if !plumbing.IsHash(id) {
		return nil, innocentf("%w: %q", gitops.ErrUnknownCommit, id)
	}
	commit, err := c.repository.CommitObject(plumbing.NewHash(id))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, innocentf("%w: %s", gitops.ErrUnknownCommit, id)
	}
	return commit, err
}

// directory returns a directory in a commit, which is empty if there is none.
func (c *clone) directory(id, dir string) (*object.Tree, error) {
	commit, err := c.commit(id)
	if err != nil {
		return nil, err
	}
	root, err := commit.Tree()
	if err != nil || path.Clean(dir) == "." {
		return root, err
	}
	tree, err := root.Tree(path.Clean(dir))
	if errors.Is(err, object.ErrDirectoryNotFound) {
		return &object.Tree{}, nil
	}
	return tree, err
}

func (c *clone) readFile(id, name string) (data []byte, found bool, err error) {
	tree, err := c.directory(id, path.Dir(name))
	if err != nil {
		return nil, false, err
	}
	index := slices.IndexFunc(tree.Entries, func(entry object.TreeEntry) bool { return entry.Name == path.Base(name) })
	if index < 0 || !isRegular(tree.Entries[index].Mode) {
		return nil, false, nil
	}
	file, err := tree.TreeEntryFile(&tree.Entries[index])
	if err != nil {
		return nil, false, err
	}
	content, err := file.Contents()
	if err != nil {
		return nil, false, err
	}
	return []byte(content), true, nil
}

func (c *clone) listFiles(id, dir string) ([]string, error) {
	tree, err := c.directory(id, dir)
	if err != nil || len(tree.Entries) == 0 {
		return nil, err
	}
	var paths []string
	err = tree.Files().ForEach(func(file *object.File) error {
		if isRegular(file.Mode) {
			paths = append(paths, path.Join(dir, file.Name))
		}
		return nil
	})
	slices.Sort(paths)
	return paths, err
}

func (c *clone) changedFiles(ctx context.Context, from, to, dir string) ([]gitops.FileChange, error) {
	before, err := c.directory(from, dir)
	if err != nil {
		return nil, err
	}
	after, err := c.directory(to, dir)
	if err != nil {
		return nil, err
	}
	differences, err := object.DiffTreeContext(ctx, before, after) // It reports a renamed file as two changes.
	if err != nil {
		return nil, err
	}
	var changes []gitops.FileChange
	for _, difference := range differences {
		action, err := difference.Action()
		if err != nil {
			return nil, err
		}
		if action == merkletrie.Delete {
			changes = append(changes, gitops.FileChange{Path: path.Join(dir, difference.From.Name), Deleted: true})
			continue
		}
		changes = append(changes, gitops.FileChange{Path: path.Join(dir, difference.To.Name)})
	}
	return changes, nil
}

// writeCommit stores a commit on top of the one that the request names. It also returns all
// objects that are new in it.
func (c *clone) writeCommit(request gitops.PushRequest, author Author, now time.Time) (commit plumbing.Hash, objects []plumbing.Hash, err error) {
	if err := checkEdits(request.Edits); err != nil {
		return plumbing.ZeroHash, nil, err
	}
	base, err := c.commit(request.Base)
	if err != nil {
		return plumbing.ZeroHash, nil, err
	}
	editor := newTreeEditor(c.repository.Storer)
	tree, err := editor.edit(base.TreeHash, "", request.Edits)
	if err != nil {
		return plumbing.ZeroHash, nil, err
	}
	if tree.IsZero() {
		if tree, err = editor.writeTree(nil); err != nil {
			return plumbing.ZeroHash, nil, err
		}
	}
	if tree == base.TreeHash {
		return plumbing.ZeroHash, nil, innocentf("the edits change nothing")
	}
	signature := object.Signature{Name: author.Name, Email: author.Email, When: now}
	commit, err = editor.write(&object.Commit{
		Author: signature, Committer: signature, Message: request.Message,
		TreeHash: tree, ParentHashes: []plumbing.Hash{base.Hash},
	})
	return commit, slices.Collect(maps.Keys(editor.written)), err
}

// pushCommit creates a branch at a commit. objects are those that the remote repository lacks.
// go-git could find them out itself, but would walk through the whole history for that, and
// keep it in memory.
func (c *clone) pushCommit(ctx context.Context, commit plumbing.Hash, objects []plumbing.Hash, branch string) (err error) {
	name, err := c.otherBranch(branch)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = innocentf("push %s: %w", branch, err)
		}
	}()
	session, err := c.receivePackSession()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, session.Close()) }()
	advertised, err := session.AdvertisedReferencesContext(ctx)
	if err != nil {
		return err
	}
	// Git itself would move an existing branch forward.
	if _, exists := advertised.References[name.String()]; exists {
		return errors.New("the branch exists already")
	}
	request := packp.NewReferenceUpdateRequestFromCapabilities(advertised.Capabilities)
	request.Commands = []*packp.Command{{Name: name, Old: plumbing.ZeroHash, New: commit}}
	if err := request.Capabilities.Set(capability.ReportStatus); err != nil {
		return err
	}
	var pack bytes.Buffer // A few files.
	if _, err := packfile.NewEncoder(&pack, c.repository.Storer, false).Encode(objects, 0); err != nil {
		return err
	}
	request.Packfile = io.NopCloser(&pack)
	report, err := session.ReceivePack(ctx, request)
	if err != nil {
		return err
	}
	if report == nil {
		return errors.New("the Git host has not confirmed it")
	}
	return report.Error()
}

// receivePackSession opens a connection for pushing.
func (c *clone) receivePackSession() (transport.ReceivePackSession, error) {
	endpoint, err := transport.NewEndpoint(c.remote.Config().URLs[0])
	if err != nil {
		return nil, err
	}
	protocol, err := client.NewClient(endpoint)
	if err != nil {
		return nil, err
	}
	return protocol.NewReceivePackSession(endpoint, c.auth)
}

func (c *clone) deleteBranch(ctx context.Context, branch string) error {
	name, err := c.otherBranch(branch)
	if err != nil {
		return err
	}
	err = c.remote.PushContext(ctx, &git.PushOptions{
		RemoteName: remoteName, Auth: c.auth, RefSpecs: []gitconfig.RefSpec{gitconfig.RefSpec(":" + name)},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return innocentf("delete the branch %s: %w", branch, err)
	}
	return nil
}

// otherBranch returns the reference of a branch, which must not be the target branch:
// only merging a pull request may change that.
func (c *clone) otherBranch(branch string) (plumbing.ReferenceName, error) {
	name := plumbing.NewBranchReferenceName(branch)
	if err := name.Validate(); err != nil || branch == "" {
		return "", innocentf("%q is not the name of a branch", branch)
	}
	if name == c.branch {
		return "", innocentf("%s is the target branch, which only pull requests may change", branch)
	}
	return name, nil
}

// remoteReference asks the remote repository, not the clone.
func (c *clone) remoteReference(ctx context.Context, name plumbing.ReferenceName) (*plumbing.Reference, bool, error) {
	references, err := c.remote.ListContext(ctx, &git.ListOptions{Auth: c.auth})
	if err != nil {
		return nil, false, innocentf("list the branches of the fleet repository: %w", err)
	}
	for _, reference := range references {
		if reference.Name() == name {
			return reference, true, nil
		}
	}
	return nil, false, nil
}
