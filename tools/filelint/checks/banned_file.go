package checks

import (
	"golang.org/x/tools/go/analysis"
)

// bannedFileNames say nothing about their contents and attract unrelated code.
var bannedFileNames = map[string]bool{
	"util.go":    true,
	"utils.go":   true,
	"helpers.go": true,
	"common.go":  true,
	"misc.go":    true,
}

// BannedFile reports files with catch-all names (SPEC §4.2.1).
var BannedFile = &analysis.Analyzer{
	Name: "bannedfile",
	Doc:  "report files with catch-all names such as util.go",
	Run:  runBannedFile,
}

func runBannedFile(pass *analysis.Pass) (any, error) {
	for _, file := range handWrittenFiles(pass) {
		if bannedFileNames[file.name] {
			pass.Reportf(file.syntax.Package, "%s is a catch-all name: name the file after what it contains", file.name)
		}
	}
	return nil, nil
}
