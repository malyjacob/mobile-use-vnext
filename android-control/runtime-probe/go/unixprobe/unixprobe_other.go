//go:build !linux

// Command unixprobe is a Linux-only probe peer. This stub keeps
// `go build ./...` and `go vet ./...` working on the Windows development host.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println("error=unsupported;errno=-1")
	os.Exit(9)
}
