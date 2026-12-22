// Command vendor-chart downloads the pinned redis-ha Helm chart and unpacks it
// where the Controller embeds it (SPEC §8.3.1). The result is committed, so
// builds never download it. To upgrade the chart, change the pin below and
// follow SPEC §8.16.
//
// Usage:
//
//	go run ./tools/vendor-chart -out internal/controller/chart/embedded
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"sigs.k8s.io/yaml"
)

// pin identifies the exact chart archive to vendor.
type pin struct {
	name, version, sha256 string
}

const repositoryURL = "https://dandydeveloper.github.io/charts"

var pinned = pin{
	name:    "redis-ha",
	version: "4.52.0",
	sha256:  "ae79030ba6665f6d66fdb114831617b46ce760f634e8375c2692758f168cfe0a",
}

// lock is the content of CHART.lock.
type lock struct {
	Version    string `json:"version"`
	AppVersion string `json:"appVersion"`
	SHA256     string `json:"sha256"`
}

func main() {
	out := flag.String("out", "internal/controller/chart/embedded", "directory to unpack the chart into")
	flag.Parse()

	repo := repository{url: repositoryURL, client: &http.Client{Timeout: 2 * time.Minute}}
	if err := run(context.Background(), repo, pinned, *out); err != nil {
		fmt.Fprintln(os.Stderr, "vendor-chart:", err)
		os.Exit(1)
	}
}

// run replaces out/<chart> and out/CHART.lock. Nothing is changed unless the
// archive has the pinned digest and unpacks cleanly.
func run(ctx context.Context, repo repository, chart pin, out string) error {
	archive, err := repo.fetch(ctx, chart.name, chart.version)
	if err != nil {
		return err
	}
	if digest := sha256.Sum256(archive); hex.EncodeToString(digest[:]) != chart.sha256 {
		return fmt.Errorf("%s %s has SHA-256 %x, expected %s", chart.name, chart.version, digest, chart.sha256)
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(out, ".staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging) //nolint:errcheck // Only leaves an empty directory behind.
	if err := extract(archive, staging); err != nil {
		return err
	}
	metadata, err := readMetadata(filepath.Join(staging, chart.name))
	if err != nil {
		return err
	}
	content, err := yaml.Marshal(lock{Version: metadata.Version, AppVersion: metadata.AppVersion, SHA256: chart.sha256})
	if err != nil {
		return err
	}
	if err := replaceChart(filepath.Join(staging, chart.name), filepath.Join(out, chart.name), chart.name); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "CHART.lock"), content, 0o600)
}

// metadata is the part of Chart.yaml this command needs.
type metadata struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	AppVersion string `json:"appVersion"`
}

func readMetadata(chart string) (metadata, error) {
	var result metadata
	content, err := os.ReadFile(filepath.Join(chart, "Chart.yaml")) //nolint:gosec // Below the output directory.
	if err != nil {
		return result, err
	}
	return result, yaml.Unmarshal(content, &result)
}

// replaceChart moves the directory from to target. An existing target is only
// deleted if it holds the same chart, so that a mistaken -out cannot destroy
// anything else.
func replaceChart(from, target, name string) error {
	if _, err := os.Stat(target); err == nil {
		existing, err := readMetadata(target)
		if err != nil || existing.Name != name {
			return fmt.Errorf("%s does not contain the chart %s, not replacing it", target, name)
		}
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	return os.Rename(from, target)
}
