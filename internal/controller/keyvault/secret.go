package keyvault

import (
	"strconv"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// Owner is the instance a secret belongs to. It is recorded in the secret's tags,
// so that nothing is deleted that belongs to something else.
type Owner struct {
	// Cluster is the identifier of the cluster in the Portal.
	Cluster                     string
	Namespace, Engine, Instance string
}

const (
	tagManagedBy = "managed-by"
	tagCluster   = "cluster"
)

// Secret is the password of an instance and what a client needs to use it.
type Secret struct {
	Owner
	Password secret.Value
	Version  int64 // of the password; Key Vault has versions of its own
	Host     string
	Port     int
}

func (o Owner) tags() map[string]*string {
	return map[string]*string{
		tagManagedBy: new(naming.ManagedByNanaki),
		tagCluster:   new(o.Cluster),
		"namespace":  new(o.Namespace),
		"engine":     new(o.Engine),
		"instance":   new(o.Instance),
	}
}

// owns reports whether a secret with the given tags belongs to o.
func (o Owner) owns(tags map[string]*string) bool {
	for name, want := range o.tags() {
		if got := tags[name]; got == nil || *got != *want {
			return false
		}
	}
	return true
}

// mayReplace reports whether o may write to a secret with the given tags. Within a cluster
// the names of instances are unique, so the secret of an earlier instance, or of one that
// has just moved away, may be replaced. That of another cluster belongs to an instance of
// the same name, and one without Nanaki's tags to somebody else.
func (o Owner) mayReplace(tags map[string]*string) bool {
	managedBy, cluster := tags[tagManagedBy], tags[tagCluster]
	return managedBy != nil && *managedBy == naming.ManagedByNanaki && cluster != nil && *cluster == o.Cluster
}

func (s Secret) tags() map[string]*string {
	tags := s.Owner.tags()
	tags["host"] = new(s.Host)
	tags["port"] = new(strconv.Itoa(s.Port))
	tags["password-version"] = new(strconv.FormatInt(s.Version, 10))
	return tags
}
