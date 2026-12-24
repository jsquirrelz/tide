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

package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jsquirrelz/tide/internal/credproxy"
)

func TestCredentialBindingStartup(t *testing.T) {
	if os.Getenv("TIDE_BINDING_STARTUP_HELPER") == "1" {
		flag.CommandLine = flag.NewFlagSet("credproxy", flag.ExitOnError)
		os.Args = []string{"credproxy", "-upstream-overrides=invalid"}
		if os.Getenv("TIDE_BINDING_REQUIRE") == "1" {
			os.Args = append(os.Args, "-require-stage-credentials")
		}
		main()
		return
	}
	key := strings.Repeat("k", 32)
	binding, err := credproxy.SignCredentialBinding([]byte(key), "stage", "attempt", map[string]string{"/anthropic": "fixture-key"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"same", "rotated", "missing markers", "wrong attempt", "legacy"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCredentialBindingStartup$")
			provider, attempt, receipt, required := "fixture-key", "attempt", binding, "1"
			switch scenario {
			case "rotated":
				provider = "changed-key"
			case "wrong attempt":
				attempt = "other"
			case "missing markers":
				attempt = ""
				receipt = ""
			case "legacy":
				attempt = ""
				receipt = ""
				required = "0"
			}
			cmd.Env = []string{"TIDE_BINDING_STARTUP_HELPER=1", "TIDE_BINDING_REQUIRE=" + required, "TIDE_TASK_UID=stage", "TIDE_SIGNING_KEY=" + key, "ANTHROPIC_API_KEY=" + provider, "TIDE_STAGE_EXECUTION_ID=" + attempt, "TIDE_STAGE_CREDENTIAL_BINDING=" + receipt}
			output, err := cmd.CombinedOutput()
			if err == nil || ctx.Err() != nil {
				t.Fatal("startup did not stop at the expected validation boundary")
			}
			want := "stage credential binding failed"
			if scenario == "same" || scenario == "legacy" {
				want = "failed to parse -upstream-overrides"
			}
			if !strings.Contains(string(output), want) {
				t.Fatal("startup reached an unexpected boundary")
			}
			for _, secret := range []string{key, provider, binding} {
				if strings.Contains(string(output), secret) {
					t.Fatal("startup output exposed credential material")
				}
			}
		})
	}
}
