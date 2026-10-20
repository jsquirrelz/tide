package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jsquirrelz/tide/test/qualification/stagecpu/nativeaudit"
)

func TestMissingAuditInputRefuses(t *testing.T) {
	var b bytes.Buffer
	if run(nil, &b, &b) != 2 {
		t.Fatal("missing audit input passed")
	}
}

func TestPrintCompiledBindingIsInertAndExclusive(t *testing.T) {
	var out, err bytes.Buffer
	if run([]string{"--expected-source-binding"}, &out, &err) != 0 {
		t.Fatal("compiled binding unavailable", err.String())
	}
	var binding nativeaudit.SourceBinding
	if json.Unmarshal(out.Bytes(), &binding) != nil || binding.ApplicationSource != nativeaudit.ExpectedSourceBinding().ApplicationSource || len(binding.Files) != 7 {
		t.Fatal("invalid compiled binding")
	}
	for _, args := range [][]string{{"--capture"}, {"--repo=missing"}, {"--snapshot=missing"}, {"--kubeconfig=missing"}, {"positional"}} {
		out.Reset()
		if run(append([]string{"--expected-source-binding"}, args...), &out, &err) != 2 || out.Len() != 0 {
			t.Fatal("mixed mode passed", args)
		}
	}
}
