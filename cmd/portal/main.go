// Command portal serves the Nanaki web UI, REST API and agent hub (SPEC §13).
//
// Only --version works so far; the rest arrives with WP-20 (SPEC §21).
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
		fmt.Println("nanaki-portal", buildinfo.Get())
		return
	}
	fmt.Fprintln(os.Stderr, "nanaki-portal: not implemented yet")
	os.Exit(1)
}
