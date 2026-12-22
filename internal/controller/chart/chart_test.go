package chart

import (
	"io/fs"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func TestLoad_ReadsTheVendoredVersion(t *testing.T) {
	chart, err := Load()
	require.NoError(t, err)
	content, err := os.ReadFile("embedded/CHART.lock")
	require.NoError(t, err)
	var lock struct{ Version string }
	require.NoError(t, yaml.Unmarshal(content, &lock))
	assert.Equal(t, lock.Version, chart.Version())
}

// Rendering has to be a pure function, or every reconcile would find changes. If
// this fails after a chart upgrade, the assumption of SPEC §8.3.2 is broken.
func TestChart_UsesNoImpureTemplateFunctions(t *testing.T) {
	impure := regexp.MustCompile(`\b(lookup|rand[A-Z]\w*|uuidv4|now|genCA\w*|genPrivateKey|genSelfSigned\w*|genSignedCert\w*)\b|\.Release\.(IsUpgrade|IsInstall|Revision)`)
	action := regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	comment := regexp.MustCompile(`(?s)^\{\{-?\s*/\*`)
	files := 0
	err := fs.WalkDir(embedded, embeddedRoot+"/templates", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files++
		content, err := embedded.ReadFile(path)
		if err != nil {
			return err
		}
		for _, code := range action.FindAllString(string(content), -1) {
			if !comment.MatchString(code) {
				assert.False(t, impure.MatchString(code), "%s: %s", path, code)
			}
		}
		return nil
	})
	require.NoError(t, err)
	assert.Greater(t, files, 20)
}
