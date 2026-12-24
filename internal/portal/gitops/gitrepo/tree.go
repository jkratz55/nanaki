package gitrepo

import (
	"errors"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

// treeEditor writes the trees that result from editing files, without a worktree.
type treeEditor struct {
	store storer.EncodedObjectStorer
	// written are the objects that the editor has stored, which the remote repository lacks. Each
	// is in it once, however often it was stored.
	written map[plumbing.Hash]bool
}

func newTreeEditor(store storer.EncodedObjectStorer) treeEditor {
	return treeEditor{store: store, written: map[plumbing.Hash]bool{}}
}

// checkEdits refuses edits that no file system would allow.
func checkEdits(edits []gitops.FileEdit) error {
	if len(edits) == 0 {
		return innocentf("there is nothing to commit")
	}
	seen := map[string]bool{}
	for _, edit := range edits {
		// Git clients refuse to check out anything named .git.
		isReserved := slices.ContainsFunc(strings.Split(edit.Path, "/"), func(name string) bool { return strings.EqualFold(name, ".git") })
		if !fs.ValidPath(edit.Path) || edit.Path == "." || isReserved || strings.ContainsAny(edit.Path, "\\\x00") {
			return innocentf("%q is not the path of a file", edit.Path)
		}
		if seen[edit.Path] {
			return innocentf("%s is edited twice", edit.Path)
		}
		seen[edit.Path] = true
	}
	return nil
}

// edit applies edits, whose paths are relative to dir, to the tree with the given hash,
// which is zero if there is none yet. It returns the new tree, or zero if nothing is left.
func (e treeEditor) edit(hash plumbing.Hash, dir string, edits []gitops.FileEdit) (plumbing.Hash, error) {
	entries, err := e.entries(hash)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	below := map[string][]gitops.FileEdit{}
	for _, edit := range edits {
		if name, rest, isBelow := strings.Cut(edit.Path, "/"); isBelow {
			below[name] = append(below[name], gitops.FileEdit{Path: rest, Content: edit.Content})
			continue
		}
		if err := e.editFile(entries, dir, edit); err != nil {
			return plumbing.ZeroHash, err
		}
	}
	for name, edits := range below {
		entry, exists := entries[name]
		if exists && entry.Mode != filemode.Dir {
			return plumbing.ZeroHash, innocentf("%s is not a directory", path.Join(dir, name))
		}
		child, err := e.edit(entry.Hash, path.Join(dir, name), edits)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if delete(entries, name); !child.IsZero() { // Git has no empty directories.
			entries[name] = object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: child}
		}
	}
	if len(entries) == 0 {
		return plumbing.ZeroHash, nil
	}
	return e.writeTree(entries)
}

func (e treeEditor) editFile(entries map[string]object.TreeEntry, dir string, edit gitops.FileEdit) error {
	entry, exists := entries[edit.Path]
	if exists && !isRegular(entry.Mode) {
		return innocentf("%s is not a regular file", path.Join(dir, edit.Path))
	}
	if edit.Content == nil {
		if !exists {
			return innocentf("%s does not exist", path.Join(dir, edit.Path))
		}
		delete(entries, edit.Path)
		return nil
	}
	blob := e.store.NewEncodedObject()
	blob.SetType(plumbing.BlobObject)
	writer, err := blob.Writer()
	if err != nil {
		return err
	}
	_, writeErr := writer.Write(edit.Content)
	if err := errors.Join(writeErr, writer.Close()); err != nil {
		return err
	}
	hash, err := e.save(blob)
	if err != nil {
		return err
	}
	if !exists {
		entry = object.TreeEntry{Name: edit.Path, Mode: filemode.Regular}
	}
	entry.Hash = hash
	entries[edit.Path] = entry
	return nil
}

func (e treeEditor) entries(hash plumbing.Hash) (map[string]object.TreeEntry, error) {
	entries := map[string]object.TreeEntry{}
	if hash.IsZero() {
		return entries, nil
	}
	tree, err := object.GetTree(e.store, hash)
	if err != nil {
		return nil, err
	}
	for _, entry := range tree.Entries {
		entries[entry.Name] = entry
	}
	return entries, nil
}

func (e treeEditor) writeTree(entries map[string]object.TreeEntry) (plumbing.Hash, error) {
	tree := &object.Tree{}
	for _, entry := range entries {
		tree.Entries = append(tree.Entries, entry)
	}
	sort.Sort(object.TreeEntrySorter(tree.Entries)) // Git's order, which is not that of the names.
	return e.write(tree)
}

// write stores a tree or a commit.
func (e treeEditor) write(value interface {
	Encode(encoded plumbing.EncodedObject) error
}) (plumbing.Hash, error) {
	encoded := e.store.NewEncodedObject()
	if err := value.Encode(encoded); err != nil {
		return plumbing.ZeroHash, err
	}
	return e.save(encoded)
}

func (e treeEditor) save(encoded plumbing.EncodedObject) (plumbing.Hash, error) {
	hash, err := e.store.SetEncodedObject(encoded)
	if err == nil {
		e.written[hash] = true
	}
	return hash, err
}

// isRegular is false for directories, symbolic links and submodules.
func isRegular(mode filemode.FileMode) bool {
	return mode == filemode.Regular || mode == filemode.Executable || mode == filemode.Deprecated
}
