// Command agent reports a cluster's instances to the Portal and runs operations on them (SPEC §11).
//
// Only --version works so far; the rest arrives with WP-30 (SPEC §21).
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/jkratz55/nanaki/internal/buildinfo"
)

func main() {
	showVersion := flag.Bool("version", false, "print the build version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("nanaki-agent", buildinfo.Get())
		return
	}
	fmt.Fprintln(os.Stderr, "nanaki-agent: not implemented yet")
	os.Exit(1)
}
