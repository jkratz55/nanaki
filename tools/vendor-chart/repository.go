package main

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"sigs.k8s.io/yaml"
)

// maxDownload is far more than an index or a chart needs.
const maxDownload = 20 << 20

// repository is a Helm chart repository.
type repository struct {
	url    string
	client *http.Client
}

// index is the part of a repository's index.yaml this command needs.
type index struct {
	Entries map[string][]struct {
		Version string   `json:"version"`
		URLs    []string `json:"urls"`
	} `json:"entries"`
}

// fetch downloads the archive of one chart version.
func (r repository) fetch(ctx context.Context, name, version string) ([]byte, error) {
	content, err := r.get(ctx, r.url+"/index.yaml")
	if err != nil {
		return nil, err
	}
	var charts index
	if err := yaml.Unmarshal(content, &charts); err != nil {
		return nil, fmt.Errorf("read the repository index: %w", err)
	}
	for _, entry := range charts.Entries[name] {
		if entry.Version == version && len(entry.URLs) > 0 {
			return r.get(ctx, entry.URLs[0])
		}
	}
	return nil, fmt.Errorf("%s has no chart %s %s", r.url, name, version)
}

func (r repository) get(ctx context.Context, url string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := r.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close() //nolint:errcheck // Nothing was written.
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, response.Status)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	if len(content) > maxDownload {
		return nil, fmt.Errorf("GET %s: more than %d bytes", url, maxDownload)
	}
	return content, nil
}
