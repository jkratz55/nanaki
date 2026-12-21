package checks

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestTestFile(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), TestFile,
		"testfile", "testfile/onlytestmain", "testfile/crowdedmain", "testfile/test/e2e")
}
