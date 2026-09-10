package tide

import rego.v1

# Component probe only. Production must resolve schemas from a trusted grant,
# authenticate identity, bound input and charge a durable dispatch ledger.
default allow := false

allow if {
    [valid, _] := json.match_schema(input.arguments, input.schema)
    valid
}
