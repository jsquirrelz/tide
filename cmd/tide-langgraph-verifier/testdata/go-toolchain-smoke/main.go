// Phase 60 MIG-05 / 60-REVIEW.md WR-01: the smoke fixture is a `package
// main` module ON PURPOSE — it must match the real fixture's package kind
// (examples/tide-demo-fixture, also package main). For a single main
// package, `go build ./...` WRITES the output binary into cwd; a non-main
// package discards the object and writes nothing, which let the original
// probe (d) pass trivially without ever exercising the
// binary-write-under-read-only-mount path the real gate command triggers.
package main

import "fmt"

// Add returns a + b — the one behavior TestAdd pins.
func Add(a, b int) int {
	return a + b
}

func main() {
	fmt.Println(Add(2, 3))
}
