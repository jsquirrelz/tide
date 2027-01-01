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

package credproxy

import (
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const (
	PlannerRequestBytesEnv = "TIDE_PLANNER_REQUEST_BYTES"
	endpointRequestLimit   = 2 << 20
	omittedRead            = "\n[TIDE: repository output omitted to fit the planning window. Use narrower reads if needed. Finish the plan from available evidence.]"
)

// The installation budgets serialized input bytes, leaving room for the
// provider's chat template and a full reply. No tokenizer or provider calls.
func PlannerRequestLimit(raw string, endpoint *dispatch.InferenceEndpoint) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 4096 || n > endpointRequestLimit || endpoint == nil || endpoint.Protocol != dispatch.ProtocolOpenAIChat {
		return 0, errors.New("planner request bytes require a named openai-chat endpoint and 4096..2097152 bytes")
	}
	return n, nil
}

// boundPlannerChat works on a fresh outbound copy only. A model may need
// the exact validation error, plan draft or call arguments many turns later.
// Only repository text, attributable to a specific pending read, is replaceable.
// Keep the complete tool exchange (including every ID) and newest results first.
func boundPlannerChat(raw []byte, limit int) ([]byte, error) {
	if limit == 0 || len(raw) <= limit {
		return raw, nil
	}
	var body map[string]json.RawMessage
	var messages []map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil || json.Unmarshal(body["messages"], &messages) != nil {
		return nil, errors.New("invalid planner chat")
	}
	type reading struct {
		index   int
		content json.RawMessage
	}
	var reads []reading
	pending := map[string]bool{}
	marker, _ := json.Marshal(omittedRead)
	for i, m := range messages {
		switch string(m["role"]) {
		case `"assistant"`:
			clear(pending)
			var calls []struct {
				ID       string
				Function struct{ Name string }
			}
			if data := m["tool_calls"]; len(data) > 0 {
				if err := json.Unmarshal(data, &calls); err != nil {
					return nil, err
				}
			}
			for _, c := range calls {
				pending[c.ID] = c.ID != "" && (c.Function.Name == "git_read" || c.Function.Name == "read_file")
			}
		case `"tool"`:
			var id string
			if json.Unmarshal(m["tool_call_id"], &id) != nil || !pending[id] {
				continue
			}
			delete(pending, id)
			content := m["content"]
			if len(content) > len(marker) && content[0] == '"' {
				reads = append(reads, reading{i, content})
				m["content"] = marker
			}
		default:
			clear(pending)
		}
	}
	// JSON is already canonicalized by enforceEndpointRequest. Compute the
	// new size once, then spend the spare bytes in reverse chronological order.
	encode := func() ([]byte, error) {
		b, err := json.Marshal(messages)
		if err != nil {
			return nil, err
		}
		body["messages"] = b
		return json.Marshal(body)
	}
	compact, err := encode()
	if err != nil || len(compact) > limit {
		return nil, errors.New("planner input exceeds window without repository reads")
	}
	room := limit - len(compact)
	for i := len(reads) - 1; i >= 0; i-- {
		r := reads[i]
		cost := len(r.content) - len(marker)
		if cost <= room {
			messages[r.index]["content"] = r.content
			room -= cost
			continue
		}
		messages[r.index]["content"] = clipRead(r.content, room+len(marker))
		break
	}
	out, err := encode()
	if err != nil || len(out) > limit {
		return nil, errors.New("planner request exceeds byte budget")
	}
	return out, nil
}

// Clip decoded text at a UTF-8 boundary, accounting for JSON escaping.
func clipRead(content json.RawMessage, budget int) json.RawMessage {
	var s string
	_ = json.Unmarshal(content, &s)
	for n := min(len(s), budget); n > 0; n /= 2 {
		for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
			n--
		}
		if b, _ := json.Marshal(s[:n] + omittedRead); len(b) <= budget {
			return b
		}
	}
	b, _ := json.Marshal(omittedRead)
	return b
}
