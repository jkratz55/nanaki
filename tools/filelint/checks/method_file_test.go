package checks

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestMethodFile(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), MethodFile, "methodfile")
}
