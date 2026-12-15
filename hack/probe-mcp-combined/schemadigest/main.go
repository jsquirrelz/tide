/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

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
