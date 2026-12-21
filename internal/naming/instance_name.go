package naming

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Limits of an instance name. The upper bound leaves room for the longest suffix
// added to it: the redis-ha chart refuses names over 45 characters.
const (
	minInstanceNameLength = 3
	maxInstanceNameLength = 40
)

var (
	instanceNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*[a-z0-9]$`)
	numericSuffix       = regexp.MustCompile(`-[0-9]+$`)
)

// reservedSuffixes are endings an instance name may not have, because an object
// derived from another instance's name could then be mistaken for, or collide
// with, an object of this one. TestValidateInstanceName_PreventsCollisions
// derives the necessary ones from the object names; the others are kept free for
// names Nanaki may need later.
var reservedSuffixes = []string{
	"-server", "-haproxy", "-configmap", "-health", "-credentials", "-tls",
	"-pdb", "-sentinel", "-secret", "-redis", "-proxy",
}

// ValidateInstanceName reports why name cannot be used for an instance, or nil.
// The message is written for the person choosing the name.
func ValidateInstanceName(name string) error {
	if len(name) < minInstanceNameLength || len(name) > maxInstanceNameLength {
		return fmt.Errorf("must be %d to %d characters long", minInstanceNameLength, maxInstanceNameLength)
	}
	if !instanceNamePattern.MatchString(name) {
		return errors.New("must contain only lower-case letters, digits and dashes, " +
			"start with a letter and end with a letter or digit")
	}
	if numericSuffix.MatchString(name) {
		return errors.New("must not end with a dash and a number, because pods are named that way")
	}
	for _, suffix := range reservedSuffixes {
		if strings.HasSuffix(name, suffix) {
			return fmt.Errorf("must not end with %q, which is reserved", suffix)
		}
	}
	return nil
}
