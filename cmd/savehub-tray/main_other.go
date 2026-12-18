//go:build !windows

// Command savehub-tray is the Windows desktop app; elsewhere use `savehub serve`.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "savehub-tray runs on Windows only; use `savehub serve` (or the Docker image) elsewhere")
	os.Exit(1)
}
