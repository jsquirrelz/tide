package dispatch

import (
	"encoding/json"
	"os"
	"testing"
)

func TestMCPGrantGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/mcp_grant_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var grant MCPGrant
	if err := json.Unmarshal(raw, &grant); err != nil {
		t.Fatal(err)
	}
	if grant.WithDigest().Digest != grant.Digest {
		t.Fatal("Go-issued grant golden digest changed")
	}
	encoded, err := json.Marshal(grant)
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual any
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &actual); err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(expected)
	got, _ := json.Marshal(actual)
	if string(got) != string(want) {
		t.Fatal("MCP grant wire fields changed")
	}
}
