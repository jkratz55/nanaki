// Command crdwrap turns generated CRDs into templates of the nanaki-cluster Helm
// chart (SPEC §19.3).
//
// Helm installs files in a chart's crds directory once and never upgrades them.
// As templates the CRDs are upgraded with the chart, can be switched off with
// crds.enabled, and are kept when the chart is uninstalled, because deleting a
// CRD deletes every instance.
//
// Usage:
//
//	go run ./tools/crdwrap -in api/crds -out charts/nanaki-cluster/templates/crds
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	in := flag.String("in", "api/crds", "directory of generated CRDs")
	out := flag.String("out", "charts/nanaki-cluster/templates/crds", "directory to write templates to")
	flag.Parse()

	if err := run(*in, *out); err != nil {
		fmt.Fprintln(os.Stderr, "crdwrap:", err)
		os.Exit(1)
	}
}

// run writes one template to out for every CRD in in.
func run(in, out string) error {
	sources, err := filepath.Glob(filepath.Join(in, "*.yaml"))
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		return fmt.Errorf("no CRDs in %s", in)
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return err
	}
	written := make(map[string]bool, len(sources))
	for _, source := range sources {
		crd, err := os.ReadFile(source) //nolint:gosec // The Makefile chooses the directory.
		if err != nil {
			return err
		}
		template, err := wrap(string(crd))
		if err != nil {
			return fmt.Errorf("%s: %w", source, err)
		}
		target := filepath.Join(out, filepath.Base(source))
		if err := os.WriteFile(target, []byte(template), 0o600); err != nil { //nolint:gosec // As above.
			return err
		}
		written[target] = true
	}
	return removeStale(out, written)
}

// removeStale deletes the templates of CRDs that no longer exist. It touches only
// files that start with this command's own header, so that a mistaken -out
// cannot destroy anything else.
func removeStale(out string, written map[string]bool) error {
	templates, err := filepath.Glob(filepath.Join(out, "*.yaml"))
	if err != nil {
		return err
	}
	for _, path := range templates {
		if written[path] {
			continue
		}
		content, err := os.ReadFile(path) //nolint:gosec // Listed from the output directory.
		if err != nil {
			return err
		}
		if !strings.HasPrefix(string(content), header) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove stale template: %w", err)
		}
	}
	return nil
}
