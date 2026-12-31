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

package podjob

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
)

// envelopeVariableBytes is the most that one variable holds of a base64 envelope.
// Linux allows 128 KiB for a variable with its name, "=" and a final zero byte, and
// refuses to start the program otherwise. It divides by four, so that every part is
// base64 by itself.
const envelopeVariableBytes = 128<<10 - 20

// envelopeVariableName names the parts from 1: the first one has no number.
func envelopeVariableName(n int) string {
	if n == 1 {
		return envelopeInBase64Env
	}
	return envelopeInBase64Env + "_" + strconv.Itoa(n)
}

// envelopeVariables carries an encoded envelope to a worker that reads it from its
// environment. One that fits the first variable stays in it whole, so every worker
// image that could start with an envelope still reads it.
func envelopeVariables(encoded string) []corev1.EnvVar {
	parts := make([]corev1.EnvVar, 0, 1+len(encoded)/envelopeVariableBytes)
	for part := range slices.Chunk([]byte(encoded), envelopeVariableBytes) {
		parts = append(parts, corev1.EnvVar{Name: envelopeVariableName(len(parts) + 1), Value: string(part)})
	}
	return parts
}

// EnvelopeValue is the whole base64 envelope that a container carries, whatever the
// order of its variables. A missing, repeated or indirect part is an error.
func EnvelopeValue(container *corev1.Container) (string, error) {
	parts := map[string]string{}
	for _, env := range container.Env {
		if env.Name != envelopeInBase64Env && !strings.HasPrefix(env.Name, envelopeInBase64Env+"_") {
			continue
		}
		if _, repeated := parts[env.Name]; repeated || env.ValueFrom != nil {
			return "", fmt.Errorf("dispatch envelope transport is ambiguous")
		}
		parts[env.Name] = env.Value
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("dispatch envelope is absent")
	}
	var whole strings.Builder
	for n := 1; n <= len(parts); n++ {
		part, ok := parts[envelopeVariableName(n)]
		if !ok {
			return "", fmt.Errorf("dispatch envelope transport is incomplete")
		}
		whole.WriteString(part)
	}
	return whole.String(), nil
}

// ReplaceEnvelopeValue preserves the canonical number, order and size of
// transport parts when sealing an unpersisted Task candidate.
func ReplaceEnvelopeValue(container *corev1.Container, before, after string) error {
	current, err := EnvelopeValue(container)
	if err != nil || current != before || len(before) != len(after) || before == "" {
		return fmt.Errorf("dispatch envelope changed before sealing")
	}
	parts := envelopeVariables(after)
	for i := range container.Env {
		for _, part := range parts {
			if container.Env[i].Name == part.Name {
				container.Env[i].Value = part.Value
			}
		}
	}
	if value, err := EnvelopeValue(container); err != nil || value != after {
		return fmt.Errorf("dispatch envelope sealing failed")
	}
	return nil
}
