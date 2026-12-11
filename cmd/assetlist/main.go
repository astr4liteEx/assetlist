// Command assetlist keeps one project's assets, components and the evidence
// about them in a single local JSON Lines file. See README.md.
package main

import (
	"context"
	"os"

	"github.com/astr4liteEx/assetlist/internal/app"
)

func main() {
	os.Exit(app.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
