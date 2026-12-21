package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// wantMarker introduces the name of the linter expected to report a line.
const wantMarker = "// want "

// checkedLinters are the linters whose configuration the fixtures cover. Other
// findings in the fixtures are irrelevant and ignored.
var checkedLinters = []string{"depguard", "forbidigo"}

// Checker lints a tree of fixtures and compares the findings with their markers.
type Checker struct {
	Linter string // path of the golangci-lint binary
	Root   string // directory holding one package per fixture
}

// finding is one reported or expected problem: which linter, and where.
type finding struct {
	linter string
	file   string
	line   int
}

// String renders the finding the way compilers do, so that editors can link it.
func (f finding) String() string {
	return fmt.Sprintf("%s:%d: %s", f.file, f.line, f.linter)
}

// report is the part of golangci-lint's JSON output that Checker uses.
type report struct {
	Issues []struct {
		FromLinter string
		Pos        struct {
			Filename string
			Line     int
		}
	}
}

// Run returns a description of every difference between what the fixtures expect
// and what the linter reports. An empty result means the rules work.
func (c Checker) Run() ([]string, error) {
	packages, err := c.packages()
	if err != nil {
		return nil, err
	}
	want, err := expectedFindings(packages)
	if err != nil {
		return nil, err
	}
	output, err := c.lint(packages)
	if err != nil {
		return nil, err
	}
	got, err := parseReport(output)
	if err != nil {
		return nil, err
	}
	return compare(want, got), nil
}

// packages lists the fixture directories. They are passed to the linter by
// name, because "./..." skips testdata.
func (c Checker) packages() ([]string, error) {
	entries, err := os.ReadDir(c.Root)
	if err != nil {
		return nil, fmt.Errorf("list fixtures: %w", err)
	}
	var packages []string
	for _, entry := range entries {
		if entry.IsDir() {
			packages = append(packages, filepath.Join(c.Root, entry.Name()))
		}
	}
	if len(packages) == 0 {
		return nil, fmt.Errorf("no fixtures in %s", c.Root)
	}
	return packages, nil
}

// lint runs the linter with the repository's configuration and returns its JSON
// report.
func (c Checker) lint(packages []string) ([]byte, error) {
	// Without --allow-parallel-runners it would fail while "make -j lint" checks
	// the rest of the code at the same time.
	args := []string{"run", "--allow-parallel-runners", "--output.json.path=stdout", "--show-stats=false"}
	for _, dir := range packages {
		args = append(args, "./"+filepath.ToSlash(dir))
	}
	command := exec.Command(c.Linter, args...) //nolint:gosec // The Makefile chooses the binary.
	output, err := command.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return output, nil // Findings were reported, which is what the fixtures are for.
	}
	if err != nil {
		if exit != nil {
			return nil, fmt.Errorf("run %s: %w\n%s", c.Linter, err, exit.Stderr)
		}
		return nil, fmt.Errorf("run %s: %w", c.Linter, err)
	}
	return output, nil
}

// parseReport extracts the findings of the checked linters.
func parseReport(output []byte) ([]finding, error) {
	var parsed report
	if err := json.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("parse the linter's report: %w", err)
	}
	var findings []finding
	for _, issue := range parsed.Issues {
		if slices.Contains(checkedLinters, issue.FromLinter) {
			findings = append(findings, finding{
				linter: issue.FromLinter,
				file:   filepath.ToSlash(issue.Pos.Filename),
				line:   issue.Pos.Line,
			})
		}
	}
	return findings, nil
}

// expectedFindings collects the markers in all Go files of the packages.
func expectedFindings(packages []string) ([]finding, error) {
	var findings []finding
	for _, dir := range packages {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", dir, err)
		}
		for _, file := range files {
			content, err := os.ReadFile(file) //nolint:gosec // Fixtures of this tool.
			if err != nil {
				return nil, fmt.Errorf("read fixture: %w", err)
			}
			findings = append(findings, markedLines(filepath.ToSlash(file), string(content))...)
		}
	}
	return findings, nil
}

// markedLines returns one finding per marker in content.
func markedLines(file, content string) []finding {
	var findings []finding
	number := 0
	for line := range strings.Lines(content) {
		number++
		if _, linter, marked := strings.Cut(line, wantMarker); marked {
			findings = append(findings, finding{linter: strings.TrimSpace(linter), file: file, line: number})
		}
	}
	return findings
}

// compare describes the findings present in only one of the two lists.
func compare(want, got []finding) []string {
	var problems []string
	for _, expected := range want {
		if !slices.Contains(got, expected) {
			problems = append(problems, fmt.Sprintf("%s should have reported this line; its rule in .golangci.yml is broken", expected))
		}
	}
	for _, reported := range got {
		if !slices.Contains(want, reported) {
			problems = append(problems, fmt.Sprintf("%s reported a line that is allowed", reported))
		}
	}
	return problems
}
