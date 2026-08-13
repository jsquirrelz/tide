# internal/pricing/testdata — cross-language price-table golden

`pricing_table_golden.json` pins cross-language price-table parity: every
compiled vendor table in `internal/pricing/pricing.go`, each vendor's
conservative tier, the global conservative tier, and the
`CacheWriteMultNum`/`CacheWriteMultDen` pair, serialized once and read by
BOTH sides of the Go↔Python boundary — the repo's one-golden convention
(`pkg/dispatch/testdata/README.md`) applied to a second kind of contract.

- **Emitted by:** `internal/pricing/pricing_test.go`'s
  `TestPricingTableGolden_MatchesCompiledTables`, from
  `internal/pricing/pricing.go`'s compiled `anthropicTable`/`openaiTable`,
  `conservativeTiers`, `globalConservativeTier`, and
  `CacheWriteMultNum`/`CacheWriteMultDen` — never hand-authored.
- **Also read by:** `cmd/tide-langgraph-verifier/verifier/tests/test_pricing.py`,
  via the `PRICING_TABLE_GOLDEN_FIXTURE` path constant in
  `cmd/tide-langgraph-verifier/verifier/tests/conftest.py`.
- **Regenerate with:**
  `go test ./internal/pricing/... -run TestPricingTableGolden -update`

## The rule

A price change touches THREE things in ONE commit: the Go table
(`internal/pricing/pricing.go`), this golden (regenerated via `-update`),
and the hand-ported Python mirror
(`cmd/tide-langgraph-verifier/verifier/pricing.py`). Editing only the Go
table turns `TestPricingTableGolden_MatchesCompiledTables` red, naming the
drifted vendor and model; editing only this golden without also updating
`pricing.py` turns `test_pricing_table_matches_go_golden` red on the Python
side. Neither side is ever hand-typed independently of the Go source.
