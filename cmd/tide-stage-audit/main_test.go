package main

import (
	"bytes"
	"testing"
)

func TestMissingAuditInputRefuses(t *testing.T) {
	var b bytes.Buffer
	if run(nil, &b, &b) != 2 {
		t.Fatal("missing audit input passed")
	}
}
