package instancespec

// CurrentSpecVersion is the only InstanceSpec layout that exists so far.
const CurrentSpecVersion = 1

// InstanceSpec is the engine-neutral desired state of one managed instance.
//
// Its serialised form is stored in Git and compared byte for byte to detect
// manifests edited outside Nanaki. Use CanonicalJSON to produce it, and treat
// any change to field order, names or types here as a change of file format.
type InstanceSpec struct {
	SpecVersion int               `json:"specVersion"`
	Engine      Engine            `json:"engine"`
	Name        string            `json:"name"`
	Environment string            `json:"environment"` // name of the environment
	Team        string            `json:"team"`        // slug of the owning team
	CostCenter  string            `json:"costCenter"`  // cost center code
	Version     string            `json:"version"`     // catalog version of the engine
	MemoryMb    int               `json:"memoryMb"`    // container memory in MiB
	Replicas    int               `json:"replicas"`    // total pods, including the master
	TLS         bool              `json:"tls"`
	Config      map[string]string `json:"config,omitempty"`    // allow-listed engine settings
	Redis       *RedisOptions     `json:"redis,omitempty"`     // set if and only if Engine is redis
	Dragonfly   *DragonflyOptions `json:"dragonfly,omitempty"` // set if and only if Engine is dragonfly
}

// RedisOptions are the settings only Redis instances have.
type RedisOptions struct {
	StorageGb        int    `json:"storageGb"`        // data volume per pod in GiB; derived, and only ever grows
	StorageClassName string `json:"storageClassName"` // pinned when the instance is created (D-37)
}

// DragonflyOptions are the settings only Dragonfly instances have.
type DragonflyOptions struct {
	Shards   int              `json:"shards"`             // threads and CPU cores per pod (D-13)
	Snapshot *SnapshotOptions `json:"snapshot,omitempty"` // set if and only if there is a snapshot volume
	Tiering  *TieringOptions  `json:"tiering,omitempty"`  // set if and only if SSD tiering is on
}

// SnapshotOptions describe a Dragonfly instance's snapshot volume. Without a
// schedule, Dragonfly still saves when a pod stops and loads when it starts.
type SnapshotOptions struct {
	Cron             string `json:"cron"`             // five-field schedule; "" means none
	StorageGb        int    `json:"storageGb"`        // volume per pod in GiB; fixed at creation
	StorageClassName string `json:"storageClassName"` // pinned when the instance is created
}

// TieringOptions describe a Dragonfly instance's SSD tiering volume.
type TieringOptions struct {
	StorageGb        int    `json:"storageGb"`        // volume per pod in GiB; fixed at creation
	StorageClassName string `json:"storageClassName"` // pinned when the instance is created
}
