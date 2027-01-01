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

import "testing"

func TestWorkerRetentionScope(t *testing.T) {
	for _, tc := range []struct{ ns, age string }{
		{"", "1h"}, {"outside", "1h"}, {"watched", "5m"}, {"watched", ""}, {"watched", "0s"}, {"*", "1h"},
	} {
		t.Setenv("TIDE_WORKER_POD_NAMESPACE", tc.ns)
		t.Setenv("TIDE_WORKER_POD_RETENTION", tc.age)
		if err := registerWorkerRetention(nil, "watched"); err == nil {
			t.Fatal("invalid cleanup scope passed")
		}
	}
	t.Setenv("TIDE_WORKER_POD_NAMESPACE", "")
	t.Setenv("TIDE_WORKER_POD_RETENTION", "")
	if err := registerWorkerRetention(nil, ""); err != nil {
		t.Fatal("default should leave workers unchanged", err)
	}
}
