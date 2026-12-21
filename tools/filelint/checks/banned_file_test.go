package checks

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestBannedFile(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), BannedFile, "bannedfile")
}
