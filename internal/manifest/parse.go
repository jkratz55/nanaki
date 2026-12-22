package manifest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

// Parsed is what a file says about its instance. People edit these files too, so
// apart from Engine and Name nothing is certain to be there or to make sense.
type Parsed struct {
	Engine      instancespec.Engine
	Name        string
	Namespace   string
	InstanceID  string // as written; not necessarily a UUID
	ChangeID    string // likewise
	RequestedBy string
	// Spec is nil if the file has none that can be read; SpecError then says why.
	// It is not validated, but it does belong to this Engine and Name.
	Spec      *instancespec.InstanceSpec
	SpecError error
	Labels    map[string]string // Nanaki's labels of the primary resource
}

// Meta returns the RenderMeta that Render needs to reproduce the file.
func (p Parsed) Meta() RenderMeta {
	return RenderMeta{InstanceID: p.InstanceID, ChangeID: p.ChangeID, RequestedBy: p.RequestedBy}
}

// document is the part of a Kubernetes manifest that Parse looks at.
type document struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Name        string            `json:"name"`
		Namespace   string            `json:"namespace"`
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
}

// engine returns the engine whose primary resource the document is, or "".
func (d document) engine() instancespec.Engine {
	// The version does not matter: a file may be older or newer than this program.
	groupVersion, err := schema.ParseGroupVersion(d.APIVersion)
	if err != nil {
		return ""
	}
	switch (schema.GroupKind{Group: groupVersion.Group, Kind: d.Kind}) {
	case schema.GroupKind{Group: v1alpha1.GroupVersion.Group, Kind: v1alpha1.KindRedisInstance}:
		return instancespec.EngineRedis
	case foreignapi.DragonflyGVK.GroupKind():
		return instancespec.EngineDragonfly
	default:
		return ""
	}
}

// Parse reads the file of an instance, whether Render or a person wrote it. It fails
// if the file is not YAML or does not hold exactly one primary resource.
func Parse(data []byte) (Parsed, error) {
	primary, err := findPrimary(data)
	if err != nil {
		return Parsed{}, err
	}
	annotations := primary.Metadata.Annotations
	parsed := Parsed{
		Engine:      primary.engine(),
		Name:        primary.Metadata.Name,
		Namespace:   primary.Metadata.Namespace,
		InstanceID:  annotations[naming.AnnotationInstanceID],
		ChangeID:    annotations[naming.AnnotationChangeID],
		RequestedBy: annotations[naming.AnnotationRequestedBy],
		Labels:      map[string]string{},
	}
	for key, value := range primary.Metadata.Labels {
		if strings.HasPrefix(key, naming.Domain+"/") {
			parsed.Labels[key] = value
		}
	}
	parsed.Spec, parsed.SpecError = readSpec(annotations[naming.AnnotationSpec], parsed.Engine, parsed.Name)
	return parsed, nil
}

// findPrimary returns the one document that is a primary resource.
func findPrimary(data []byte) (document, error) {
	var primary *document
	reader := utilyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(data)))
	for {
		content, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return document{}, fmt.Errorf("read manifest: %w", err)
		}
		var found document
		if err := yaml.Unmarshal(content, &found); err != nil {
			return document{}, fmt.Errorf("read manifest: %w", err)
		}
		if found.engine() == "" {
			continue
		}
		if primary != nil {
			return document{}, fmt.Errorf("the file describes two instances, %q and %q", primary.Metadata.Name, found.Metadata.Name)
		}
		primary = &found
	}
	if primary == nil {
		return document{}, errors.New("the file has neither a RedisInstance nor a Dragonfly resource")
	}
	if primary.Metadata.Name == "" {
		return document{}, fmt.Errorf("the %s resource has no name", primary.Kind)
	}
	return *primary, nil
}

// readSpec reads the spec from its annotation. It refuses keys it does not know: a
// misspelled one would otherwise be lost silently.
func readSpec(text string, engine instancespec.Engine, name string) (*instancespec.InstanceSpec, error) {
	if text == "" {
		return nil, fmt.Errorf("the annotation %s is missing", naming.AnnotationSpec)
	}
	var spec instancespec.InstanceSpec
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return nil, fmt.Errorf("the annotation %s: %w", naming.AnnotationSpec, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("the annotation %s has something after the spec", naming.AnnotationSpec)
	}
	if spec.Engine != engine || spec.Name != name {
		return nil, fmt.Errorf("the annotation %s is about the %s instance %q, but the resource is the %s instance %q",
			naming.AnnotationSpec, spec.Engine, spec.Name, engine, name)
	}
	return &spec, nil
}
