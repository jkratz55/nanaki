package instances

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
)

// kind is how the database and the API name a kind of resource.
type kind struct {
	name   string
	engine instancespec.Engine
}

// KindRedisInstance is the resource kind of a managed Redis instance.
const KindRedisInstance = "redis_instance"

var kinds = map[agentpb.ResourceKind]kind{
	agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE:   {KindRedisInstance, instancespec.EngineRedis},
	agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE: {"redis_ha_release", instancespec.EngineRedis},
	agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY:        {"dragonfly", instancespec.EngineDragonfly},
}

// encodeObserved returns the document to store for what an Agent has reported. It leaves
// out when that was, which would make every report different from the last.
func encodeObserved(message *agentpb.Instance) ([]byte, error) {
	message = proto.CloneOf(message)
	message.ObservedAt = nil
	document, err := protojson.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode an instance: %w", err)
	}
	return document, nil
}

// DecodeObserved reads a stored document. It returns nil for a missing one, and ignores
// what another version of the Portal has stored.
func DecodeObserved(document []byte) (*agentpb.Instance, error) {
	if document == nil {
		return nil, nil //nolint:nilnil // Nothing was observed, which is no error.
	}
	message := &agentpb.Instance{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(document, message); err != nil {
		return nil, fmt.Errorf("decode a stored instance: %w", err)
	}
	return message, nil
}

// isSameObservation compares two documents. The database formats them its own way.
func isSameObservation(a, b []byte) bool {
	first, err := DecodeObserved(a)
	if err != nil {
		return false
	}
	second, err := DecodeObserved(b)
	return err == nil && proto.Equal(first, second)
}

// NewRef returns the reference with which an Agent finds an instance. It has no UID, and so
// refers to nothing, if there is nothing in the cluster.
func NewRef(resourceKind, namespace, name string, uid *string) *agentpb.InstanceRef {
	ref := &agentpb.InstanceRef{Namespace: namespace, Name: name}
	for kind, description := range kinds {
		if description.name == resourceKind {
			ref.Kind = kind
		}
	}
	if uid != nil {
		ref.Uid = *uid
	}
	return ref
}
