package output

import "fmt"

// Format is how results are written. It is the value of a flag.
type Format string

// All formats.
const (
	FormatTable Format = "table" // for people
	FormatJSON  Format = "json"
	FormatYAML  Format = "yaml"
)

// Formats lists all formats, for messages and shell completion.
func Formats() []string {
	return []string{string(FormatTable), string(FormatJSON), string(FormatYAML)}
}

// String returns the name of the format.
func (f *Format) String() string {
	return string(*f)
}

// Set reads the value of the flag.
func (f *Format) Set(text string) error {
	switch format := Format(text); format {
	case FormatTable, FormatJSON, FormatYAML:
		*f = format
		return nil
	default:
		return fmt.Errorf("use one of %v", Formats())
	}
}

// Type names the kind of value in the usage text.
func (f *Format) Type() string {
	return "format"
}
