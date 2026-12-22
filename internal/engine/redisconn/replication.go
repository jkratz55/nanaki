package redisconn

// Role is a server's part in replication.
type Role string

// Roles.
const (
	RoleMaster  Role = "master"
	RoleReplica Role = "replica"
)

// Replication is what a server says about its own part in replication. The zero
// value stands for a server that could not be asked.
type Replication struct {
	Role Role
	// LinkUp says whether a replica is connected to its master and has finished
	// its initial copy.
	LinkUp bool
	// Offset is the position in the replication stream: how much a master has
	// written, or a replica received. Dragonfly masters do not report it.
	Offset int64
}
