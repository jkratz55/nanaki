package chart

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"helm.sh/helm/v4/pkg/chart/loader/archive"
	helmchart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
)

const embeddedRoot = "embedded/redis-ha"

// Without "all:", files starting with an underscore would silently be left out,
// and with them every named template of the chart.
//
//go:embed all:embedded/redis-ha
var embedded embed.FS

// Chart is the embedded redis-ha chart. It is safe for concurrent use.
type Chart struct {
	chart *helmchart.Chart
}

// Load parses the embedded chart. It is meant to be called once at startup.
func Load() (*Chart, error) {
	var files []*archive.BufferedFile
	err := fs.WalkDir(embedded, embeddedRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := embedded.ReadFile(path)
		if err != nil {
			return err
		}
		files = append(files, &archive.BufferedFile{Name: strings.TrimPrefix(path, embeddedRoot+"/"), Data: data})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the embedded chart: %w", err)
	}
	chart, err := loader.LoadFiles(files)
	if err != nil {
		return nil, fmt.Errorf("load the embedded chart: %w", err)
	}
	return &Chart{chart: chart}, nil
}

// Version is the version of the chart, as reported in an instance's status.
func (c *Chart) Version() string {
	return c.chart.Metadata.Version
}
