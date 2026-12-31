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

package stage

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const outcomeOutputNull = "null"

// Go zero values must not manufacture process success from omitted wire data.
func outcomeOutputRequiredFields(raw []byte) error {
	if !utf8.Valid(raw) {
		return fmt.Errorf("stage outcome output is not UTF-8")
	}
	if err := runtimeOutputRequiredFields(raw); err != nil {
		return err
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	result := envelope["stageOutcomeCheck"]
	if len(result) == 0 || string(result) == outcomeOutputNull {
		return nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(result, &fields); err != nil {
		return err
	}
	for _, key := range []string{"version", "id", "inputDigest", "subject", "jobUID", "checkedCommit", "commands", "artifacts", "criteria"} {
		if len(fields[key]) == 0 || string(fields[key]) == outcomeOutputNull {
			return fmt.Errorf("stage outcome output omitted %s", key)
		}
	}
	return processFields(fields)
}

// An absent process exit cannot stand for a successful command.
func processFields(fields map[string]json.RawMessage) error {
	var commands []json.RawMessage
	if err := json.Unmarshal(fields["commands"], &commands); err != nil {
		return err
	}
	if gate := fields["integrationGateResult"]; len(gate) != 0 && string(gate) != outcomeOutputNull {
		commands = append(commands, gate)
	}
	for _, command := range commands {
		var process map[string]json.RawMessage
		if err := json.Unmarshal(command, &process); err != nil {
			return err
		}
		for _, key := range []string{"command", "exitCode"} {
			if len(process[key]) == 0 || string(process[key]) == outcomeOutputNull {
				return fmt.Errorf("stage outcome process omitted %s", key)
			}
		}
	}
	return nil
}
