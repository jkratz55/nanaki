// Package buildinfo reports which build of Nanaki is running.
//
// Release builds stamp the version, commit and date into the binary with the
// linker's -X flag (see the Makefile). Builds without those flags, such as
// "go run" and "go test", fall back to what the Go toolchain records itself.
//
// The entry point is Get.
package buildinfo
