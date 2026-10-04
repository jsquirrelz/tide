package main

import (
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
		return "", fmt.Errorf("--development-stage-runtime requires a valid nonempty --watch-namespace: %s",
			strings.Join(problems, "; "))
	}
	return watchNamespace, nil
}
