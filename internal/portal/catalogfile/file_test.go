package catalogfile

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParse_Refuses(t *testing.T) {
	for content, want := range map[string]string{
		"":                                     "formatVersion is 0",
		"formatVersion: 2":                     "formatVersion is 2",
		"formatVersion: 1\nteam: []":           `unknown field "team"`,
		"formatVersion: 1\nteams: [{slag: a}]": `unknown field "slag"`,
		"formatVersion: 1\nformatVersion: 1":   "already set",
		"formatVersion: 1\nadmins: {a: b":      "read the catalog file",
	} {
		_, err := Parse([]byte(content))
		require.ErrorContains(t, err, want, content)
	}
}

// Codes that look like numbers must survive an export.
func TestFile_Encode_QuotesNumbers(t *testing.T) {
	content, err := File{FormatVersion: 1, CostCenters: []CostCenter{{Code: "0123"}, {Code: "1e3"}}}.Encode()
	require.NoError(t, err)
	file, err := Parse(content)
	require.NoError(t, err)
	require.Equal(t, "0123", file.CostCenters[0].Code)
	require.Equal(t, "1e3", file.CostCenters[1].Code)
}
