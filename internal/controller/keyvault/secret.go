package keyvault

import (
	"strconv"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// Owner is the instance a secret belongs to. It is recorded in the secret's tags,
// so that nothing is deleted that belongs to something else.
type Owner struct {
	Namespace, Engine, Instance string
}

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
		"managed-by": new(naming.ManagedByNanaki),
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

func (s Secret) tags() map[string]*string {
	tags := s.Owner.tags()
	tags["host"] = new(s.Host)
	tags["port"] = new(strconv.Itoa(s.Port))
	tags["password-version"] = new(strconv.FormatInt(s.Version, 10))
	return tags
}
