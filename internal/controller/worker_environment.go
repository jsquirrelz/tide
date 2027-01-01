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

package controller

import (
	"fmt"
	"regexp"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

const verificationImageAnnotation = "tideproject.k8s/verification-image"

type workerPair struct {
	executor string
	verifier string
}

// WorkerEnvironments contains only operator-approved immutable pairs. A
// Project may request a pair. It cannot provide a new source of authority.
type WorkerEnvironments map[workerPair]struct{}

var environmentPin = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*(:[0-9]{1,5})?(/[a-z0-9]+([._-]+[a-z0-9]+)*)+@sha256:[a-f0-9]{64}$`)

// ParseWorkerEnvironments accepts one executor and verifier pin per line.
// Omit raw input from diagnostics because it comes from deployment settings.
func ParseWorkerEnvironments(raw string) (WorkerEnvironments, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 64<<10 {
		return nil, fmt.Errorf("worker environment registry exceeds 64 KiB")
	}
	pairs := WorkerEnvironments{}
	for n, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) > 512 || len(fields[1]) > 512 || !environmentPin.MatchString(fields[0]) || !environmentPin.MatchString(fields[1]) {
			return nil, fmt.Errorf("worker environment line %d requires two digest-pinned images", n+1)
		}
		key := workerPair{fields[0], fields[1]}
		if _, ok := pairs[key]; ok {
			return nil, fmt.Errorf("duplicate worker environment on line %d", n+1)
		}
		pairs[key] = struct{}{}
	}
	return pairs, nil
}

// Confirm all applicable executor overrides before starting work. A missing
// registration holds the Project even if a global verifier could be resolved.
func (env WorkerEnvironments) verifier(project *tidev1.Project, task *tidev1.Task, fallback string) (string, error) {
	if project == nil {
		return fallback, nil
	}
	requested, selected := project.Annotations[verificationImageAnnotation]
	if !selected {
		return fallback, nil
	}
	sub := project.Spec.Subagent
	if _, ok := env[workerPair{sub.Image, requested}]; !ok {
		return "", fmt.Errorf("unregistered Project worker environment: review the executor and verifier pins")
	}
	for _, cfg := range []*tidev1.LevelConfig{sub.Levels.Stage, sub.Levels.Task} {
		if cfg != nil && cfg.Image != "" && cfg.Image != sub.Image {
			return "", fmt.Errorf("level image conflicts with Project worker environment")
		}
	}
	if task != nil && task.Spec.DispatchOverride != nil {
		if image := task.Spec.DispatchOverride.Image; image != "" && image != sub.Image {
			return "", fmt.Errorf("requested Task image conflicts with Project worker environment")
		}
	}
	return requested, nil
}
