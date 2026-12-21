package checks

import "golang.org/x/tools/go/analysis"

// All returns every filelint analyzer.
func All() []*analysis.Analyzer {
	return []*analysis.Analyzer{MethodFile, TestFile, TestName, BannedFile, PackageDoc}
}
