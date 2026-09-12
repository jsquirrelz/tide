// Print the production schema digest for one JSON schema file. Used by the
// third-party runner to pin live public metadata exactly as the Go catalog
// engine would compute it; acceptance here is a probe input, not approval.
package main

import (
	"fmt"
	"os"

	"github.com/jsquirrelz/tide/internal/mcp"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "requires one schema file")
		os.Exit(1)
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	digest, err := mcp.SchemaDigest(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema rejected:", err)
		os.Exit(1)
	}
	fmt.Println(digest)
}
