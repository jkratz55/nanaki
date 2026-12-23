package db

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

const replacement = string(utf8.RuneError)

// StorableText makes text acceptable to PostgreSQL, which refuses invalid UTF-8 and NUL.
func StorableText(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, replacement), "\x00", replacement)
}

// StorableJSON makes a JSON document acceptable to PostgreSQL, which refuses the character
// NUL even if it is escaped.
func StorableJSON(document []byte) []byte {
	return bytes.ReplaceAll(document, []byte(`\u0000`), []byte(`\ufffd`))
}
