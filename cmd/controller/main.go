// Command controller reconciles RedisInstance and InstanceCredential resources (SPEC §8).
//
// Only --version works so far; the rest arrives with WP-11 (SPEC §21).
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
		fmt.Println("nanaki-controller", buildinfo.Get())
		return
	}
	fmt.Fprintln(os.Stderr, "nanaki-controller: not implemented yet")
	os.Exit(1)
}
