package naming

import (
	"crypto/rand"
	"encoding/hex"
)

// NewReplicaID returns an identifier for a running process: its host name, which is
// the pod name in Kubernetes, and random digits that tell it from the process that
// ran there before.
func NewReplicaID(hostname string) string {
	random := make([]byte, 4)
	_, _ = rand.Read(random) // Never fails; it would end the process instead.
	return hostname + "-" + hex.EncodeToString(random)
}
