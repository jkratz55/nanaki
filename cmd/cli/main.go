// Command cli is the developer command line client, built as "nanaki" (SPEC §16).
//
// Only --version works so far; the rest arrives with WP-70 (SPEC §21).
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
		fmt.Println("nanaki", buildinfo.Get())
		return
	}
	fmt.Fprintln(os.Stderr, "nanaki: not implemented yet")
	os.Exit(1)
}
