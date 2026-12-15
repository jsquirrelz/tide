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
	"flag"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// Development qualification is explicit and confined to the manager's watched
// namespace. Empty/default configuration cannot enable new Stage work.
func developmentStageNamespace(enabled bool, watchNamespace string) (string, error) {
	if !enabled {
		return "", nil
	}
	if problems := validation.IsDNS1123Label(watchNamespace); len(problems) != 0 {
		return "", fmt.Errorf("stage runtime requires a valid nonempty --watch-namespace: %s",
			strings.Join(problems, "; "))
	}
	return watchNamespace, nil
}

// The legacy development switch enables both gates. Explicit per-gate flags
// win, including an explicit false during a rolling rollback.
func stageRuntimeGates(flags *flag.FlagSet, development, admit, dispatch bool,
	namespace string,
) (bool, bool, string, error) {
	if development {
		admit, dispatch = true, true
		flags.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "stage-admission-enabled":
				admit = f.Value.String() == "true"
			case "stage-dispatch-enabled":
				dispatch = f.Value.String() == "true"
			}
		})
	}
	scope, err := developmentStageNamespace(admit || dispatch, namespace)
	if err != nil {
		return false, false, "", err
	}
	if !admit {
		scope = ""
	}
	return admit, dispatch, scope, nil
}
