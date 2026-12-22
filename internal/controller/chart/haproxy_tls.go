package chart

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/jkratz55/nanaki/internal/naming"
)

var (
	// sectionStart matches the lines that begin a section of haproxy.cfg.
	sectionStart = regexp.MustCompile(`^\s*(global|defaults|frontend|backend|listen|resolvers)\b`)
	certificate  = regexp.MustCompile(`\bssl crt \S+`)
)

// PatchReadOnlyFrontendTLS makes the read-only port of an haproxy.cfg use the
// same certificate as the primary port. The chart sets up TLS for the primary
// port only, which would leave reads in plain text.
//
// It returns an error if the file does not look as expected, because guessing
// wrong would expose that port.
func PatchReadOnlyFrontendTLS(config string) (string, error) {
	lines := strings.Split(config, "\n")
	suffix := ""
	var readOnly []int
	inFrontend := false
	for i, line := range lines {
		if section := sectionStart.FindStringSubmatch(line); section != nil {
			inFrontend = section[1] == "frontend"
			continue
		}
		switch {
		case !inFrontend:
		case bindsPort(line, naming.PortPrimary):
			suffix = certificate.FindString(line)
		case bindsPort(line, naming.PortReadOnly):
			readOnly = append(readOnly, i)
		}
	}
	if suffix == "" {
		return "", errors.New("haproxy.cfg has no certificate on the primary port")
	}
	if len(readOnly) == 0 {
		return "", errors.New("haproxy.cfg does not bind the read-only port")
	}
	for _, i := range readOnly {
		if strings.Contains(lines[i], " ssl ") {
			return "", errors.New("haproxy.cfg already uses TLS on the read-only port, so this patch is obsolete")
		}
		lines[i] = strings.TrimRight(lines[i], " ") + " " + suffix
	}
	return strings.Join(lines, "\n"), nil
}

// bindsPort reports whether line is a bind directive for port, such as
// "bind [::]:6380 v4v6".
func bindsPort(line string, port int) bool {
	fields := strings.Fields(line)
	return len(fields) >= 2 && fields[0] == "bind" && strings.HasSuffix(fields[1], ":"+strconv.Itoa(port))
}
