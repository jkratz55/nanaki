package naming

import (
	"errors"
	"regexp"
)

// Team slugs, environment and cluster names, and cost center codes become label
// values, and the first three also file names in the fleet repo. The patterns
// match the CHECK constraints in the database schema (SPEC §13.5).
var (
	slugPattern           = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	costCenterCodePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`)
)

// ValidateSlug reports why slug cannot be the slug of a team or the name of an
// environment or cluster, or nil.
func ValidateSlug(slug string) error {
	if !slugPattern.MatchString(slug) {
		return errors.New("must be 1 to 63 lower-case letters, digits and dashes, " +
			"starting and ending with a letter or digit")
	}
	return nil
}

// ValidateCostCenterCode reports why code cannot be a cost center code, or nil.
func ValidateCostCenterCode(code string) error {
	if !costCenterCodePattern.MatchString(code) {
		return errors.New("must be 1 to 63 letters, digits, dots, dashes and underscores, " +
			"starting and ending with a letter or digit")
	}
	return nil
}
