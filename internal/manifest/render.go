package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	header    = "# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.\n"
	separator = "---\n"
	// The line after the header proves that nobody has changed the rest of the file.
	checksumPrefix = "# Checksum: sha256:"
)

// keepWithApplication makes Argo CD leave an instance alone when somebody deletes the
// Application that deployed it. Otherwise that would delete every instance of the cluster
// with its data. An instance is deleted by removing its file, which this does not prevent.
const (
	annotationSyncOptions = "argocd.argoproj.io/sync-options"
	keepWithApplication   = "Delete=false"
)

// RenderMeta says which change of which instance a file is the result of.
type RenderMeta struct {
	InstanceID  string // the Portal's ID of the instance
	ChangeID    string // the change request
	RequestedBy string // e-mail of whoever requested the change
}

// RenderInputs are what a file is made of besides the spec, as of when it was rendered.
// The Portal stores them, because both change over time.
type RenderInputs struct {
	Settings instancespec.EnvironmentSettings `json:"settings"`
	Version  instancespec.VersionRef          `json:"version"`
}

// input is everything a file is made of.
type input struct {
	spec    instancespec.InstanceSpec
	env     instancespec.EnvironmentSettings
	version instancespec.VersionRef
	meta    RenderMeta
}

// Render returns the instance's file in the fleet repository. version is the
// catalog's entry for spec.Version.
func Render(
	spec instancespec.InstanceSpec, env instancespec.EnvironmentSettings, version instancespec.VersionRef, meta RenderMeta,
) ([]byte, error) {
	in := input{spec: spec, env: env, version: version, meta: meta}
	if err := in.check(); err != nil {
		return nil, fmt.Errorf("render %s: %w", spec.Name, err)
	}
	var objects []any
	var err error
	if spec.Engine == instancespec.EngineRedis {
		objects, err = redisObjects(in)
	} else {
		objects, err = dragonflyObjects(in)
	}
	if err != nil {
		return nil, fmt.Errorf("render %s: %w", spec.Name, err)
	}

	documents := make([][]byte, len(objects))
	for i, object := range objects {
		if documents[i], err = yaml.Marshal(object); err != nil {
			return nil, fmt.Errorf("render %s: %w", spec.Name, err)
		}
	}
	return seal(bytes.Join(documents, []byte(separator))), nil
}

// seal returns the file with the given objects.
func seal(objects []byte) []byte {
	sum := sha256.Sum256(objects)
	return slices.Concat([]byte(header+checksumPrefix+hex.EncodeToString(sum[:])+"\n"), objects)
}

// IsUntouched reports whether data is a file as Render has written it, in this release or
// in another one. It needs no more than the file, because the file has a checksum.
func IsUntouched(data []byte) bool {
	_, objects, found := bytes.Cut(data, []byte("\n"+checksumPrefix))
	if !found {
		return false
	}
	_, objects, _ = bytes.Cut(objects, []byte("\n"))
	return bytes.Equal(data, seal(objects))
}

// IsCanonical reports whether data has exactly the objects that Render returns for the
// other arguments, whatever the checksum says: somebody who edits a file with care cannot
// be expected to calculate that. It is false if the arguments cannot be rendered.
func IsCanonical(
	data []byte, spec instancespec.InstanceSpec, env instancespec.EnvironmentSettings, version instancespec.VersionRef,
	meta RenderMeta,
) bool {
	rendered, err := Render(spec, env, version, meta)
	return err == nil && bytes.Equal(withoutChecksum(data), withoutChecksum(rendered))
}

// withoutChecksum returns the file without its second line, if that is the checksum.
func withoutChecksum(data []byte) []byte {
	rest, found := bytes.CutPrefix(data, []byte(header+checksumPrefix))
	if !found {
		return data
	}
	_, objects, _ := bytes.Cut(rest, []byte("\n"))
	return slices.Concat([]byte(header), objects)
}

// check finds inputs that do not fit together and would give a file that looks
// right but is not.
func (in input) check() error {
	hasRedis, hasDragonfly := in.spec.Redis != nil, in.spec.Dragonfly != nil
	switch {
	case !in.spec.Engine.IsValid():
		return fmt.Errorf("unknown engine %q", in.spec.Engine)
	case hasRedis != (in.spec.Engine == instancespec.EngineRedis), hasDragonfly == hasRedis:
		return fmt.Errorf("the spec must have the options of %s and of no other engine", in.spec.Engine)
	case in.version.Version != in.spec.Version:
		return fmt.Errorf("the spec asks for version %q, not %q", in.spec.Version, in.version.Version)
	case in.version.Image == "":
		return fmt.Errorf("version %s has no image", in.version.Version)
	case in.spec.TLS && in.env.TLS == nil:
		return errors.New("the environment has no certificate issuer for TLS")
	}
	return nil
}

func (in input) namespace() string { return in.env.ForEngine(in.spec.Engine).Namespace }

// objectLabels are the labels of every object of the instance.
func (in input) objectLabels() map[string]string {
	return naming.ObjectLabels(in.spec.Name, string(in.spec.Engine))
}

// objectMeta describes an object that is not the primary resource.
func (in input) objectMeta(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name: name, Namespace: in.namespace(), Labels: in.objectLabels(),
		Annotations: map[string]string{annotationSyncOptions: keepWithApplication},
	}
}

// primaryMeta describes the primary resource, from which Parse recovers the spec.
func (in input) primaryMeta() (metav1.ObjectMeta, error) {
	spec, err := instancespec.CanonicalJSON(in.spec)
	if err != nil {
		return metav1.ObjectMeta{}, err
	}
	object := in.objectMeta(in.spec.Name)
	maps.Copy(object.Labels, map[string]string{
		naming.LabelTeam:        in.spec.Team,
		naming.LabelCostCenter:  in.spec.CostCenter,
		naming.LabelEnvironment: in.spec.Environment,
	})
	maps.Copy(object.Annotations, map[string]string{
		naming.AnnotationInstanceID:  in.meta.InstanceID,
		naming.AnnotationChangeID:    in.meta.ChangeID,
		naming.AnnotationRequestedBy: in.meta.RequestedBy,
		naming.AnnotationSpec:        string(spec),
	})
	return object, nil
}
