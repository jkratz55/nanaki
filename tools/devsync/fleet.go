package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// fleet is a directory in a branch of a bare repository.
type fleet struct {
	repository string // path
	branch     string
	directory  string
}

// manifest is a file with Kubernetes objects.
type manifest struct {
	path    string
	objects []*unstructured.Unstructured
}

// head returns the commit that the branch is at. It opens the repository anew each time,
// because others write to it.
func (f fleet) head() (*object.Commit, error) {
	repository, err := git.PlainOpen(f.repository)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", f.repository, err)
	}
	reference, err := repository.Reference(plumbing.NewBranchReferenceName(f.branch), true)
	if err != nil {
		return nil, fmt.Errorf("find the branch %s: %w", f.branch, err)
	}
	return repository.CommitObject(reference.Hash())
}

// manifests returns the files of the directory in a commit. Like Argo CD, it fails as a
// whole if one of them cannot be read: its objects would look deleted otherwise.
func (f fleet) manifests(commit *object.Commit) ([]manifest, error) {
	root, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	tree, err := root.Tree(path.Clean(f.directory))
	if errors.Is(err, object.ErrDirectoryNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var manifests []manifest
	err = tree.Files().ForEach(func(file *object.File) error {
		if extension := path.Ext(file.Name); extension != ".yaml" && extension != ".yml" {
			return nil
		}
		content, err := file.Contents()
		if err != nil {
			return err
		}
		objects, err := decode(content)
		if err != nil {
			return fmt.Errorf("read %s: %w", file.Name, err)
		}
		manifests = append(manifests, manifest{path: file.Name, objects: objects})
		return nil
	})
	return manifests, err
}

func decode(content string) ([]*unstructured.Unstructured, error) {
	reader := utilyaml.NewYAMLReader(bufio.NewReader(strings.NewReader(content)))
	var objects []*unstructured.Unstructured
	for {
		document, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return objects, nil
		}
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(document)) == 0 {
			continue
		}
		object := &unstructured.Unstructured{}
		if err := yaml.Unmarshal(document, &object.Object); err != nil {
			return nil, err
		}
		if len(object.Object) == 0 {
			continue // Nothing but comments.
		}
		if object.GetKind() == "" || object.GetAPIVersion() == "" || object.GetName() == "" || object.GetNamespace() == "" {
			return nil, errors.New("an object lacks its apiVersion, kind, name or namespace")
		}
		objects = append(objects, object)
	}
}
