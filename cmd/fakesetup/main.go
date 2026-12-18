// Command fakesetup builds deterministic fake SaveHub installations for dry runs.
//
//	go run ./cmd/fakesetup -out ./fake            # all scenarios -> ./fake/<scenario>
//	go run ./cmd/fakesetup -out ./fake -scenario migration
//
// Then point SaveHub at one:
//
//	DB_PATH=fake/migration/config/savehub.db DATA_DIR=fake/migration/data \
//	DEVICES_DIR=fake/migration/devices savehub simulate
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"savehub/internal/fakesetup"
)

func main() {
	out := flag.String("out", "fake", "output directory")
	scenario := flag.String("scenario", "all", "scenario name or 'all'")
	flag.Parse()
	names := fakesetup.Names()
	if *scenario != "all" {
		names = []string{*scenario}
	}
	for _, n := range names {
		dir := filepath.Join(*out, n)
		if err := fakesetup.Build(context.Background(), dir, n); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		fmt.Printf("%-14s %s\n               %s\n", n, dir, fakesetup.Description(n))
	}
}
