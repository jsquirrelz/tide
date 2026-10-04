package main

import (
	"strings"
	"testing"
)

func TestDevelopmentStageRuntimeRequiresIsolatedNamespace(t *testing.T) {
	for _, namespace := range []string{"", "qualification", "INVALID"} {
		got, err := developmentStageNamespace(false, namespace)
		if err != nil || got != "" {
			t.Fatalf("disabled development runtime enabled admission: %q, %v", got, err)
		}
	}
	for _, namespace := range []string{"", " ", "qualification/other", "INVALID", strings.Repeat("a", 64)} {
		if got, err := developmentStageNamespace(true, namespace); err == nil || got != "" {
			t.Fatalf("unsafe development namespace was accepted: %q, %v", got, err)
		}
	}
	if got, err := developmentStageNamespace(true, "stage-qualification"); err != nil || got != "stage-qualification" {
		t.Fatalf("explicit development namespace was rejected: %q, %v", got, err)
	}
}
