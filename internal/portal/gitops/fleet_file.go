package gitops

import (
	"path"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/manifest"
)

// objection is the reason why a file of the fleet repository is ignored. People read it.
type objection string

// Error implements error.
func (o objection) Error() string { return string(o) }

// clusterOf returns the name of the cluster in whose directory the file of an instance is.
// It is false for a path that is not that of such a file.
func clusterOf(basePath, file string) (cluster string, isInstance bool) {
	inside, isInside := strings.CutPrefix(file, path.Clean(basePath)+"/")
	if path.Clean(basePath) == "." {
		inside, isInside = file, true
	}
	parts := strings.Split(inside, "/")
	if !isInside || len(parts) != 3 || !instancespec.Engine(parts[1]).IsValid() || parts[2] == markerFile {
		return "", false
	}
	return parts[0], strings.HasSuffix(parts[2], ".yaml")
}

// parseFile reads the file of an instance. The error is an objection.
func parseFile(content []byte) (manifest.Parsed, error) {
	parsed, err := manifest.Parse(content)
	if err != nil {
		return parsed, objection("The file cannot be read: " + err.Error())
	}
	if parsed.Spec == nil {
		return parsed, objection("The file cannot be read: " + parsed.SpecError.Error())
	}
	if !isID(parsed.InstanceID) {
		return parsed, objection("The file does not say which instance it belongs to. A new one needs a UUID of its own as its ID.")
	}
	if parsed.Namespace == "" {
		return parsed, objection("The resource has no namespace.")
	}
	return parsed, nil
}

// isID reports whether text is a UUID as Nanaki writes it.
func isID(text string) bool {
	id, err := uuid.Parse(text)
	return err == nil && id.String() == text
}

// printable makes text acceptable to PostgreSQL. People can write anything into a file.
func printable(text string) string {
	const replacement = string(utf8.RuneError)
	return strings.ReplaceAll(strings.ToValidUTF8(text, replacement), "\x00", replacement)
}
