package auth

import (
	"net/url"
	"strings"
	"unicode"
)

const maxReturnTo = 2048

// SafeReturnTo returns value if it is a path within the Portal, and "/" otherwise.
// Without this check, a link to the Portal's own login could lead to any other site
// (SPEC §13.3.1).
func SafeReturnTo(value string) string {
	const start = "/"
	switch {
	case len(value) > maxReturnTo,
		!strings.HasPrefix(value, "/"),
		strings.HasPrefix(value, "//"),
		strings.Contains(value, `\`),                   // Browsers read it as a slash.
		strings.ContainsFunc(value, unicode.IsControl), // Browsers remove some of them.
		strings.HasPrefix(value, "/auth/"):             // Would start over, or do nothing useful.
		return start
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return start
	}
	return value
}
