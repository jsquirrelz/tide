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
	"strings"
	"unicode/utf8"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const (
	PlannerRequestBytesEnv  = "TIDE_PLANNER_REQUEST_BYTES"
	ExecutorRequestBytesEnv = "TIDE_EXECUTOR_REQUEST_BYTES"
	endpointRequestLimit    = 2 << 20
	omittedRead             = "\n[TIDE: repository output omitted to fit the planning window. Use narrower reads if needed. Finish the plan from available evidence.]"
)

// The installation budgets serialized input bytes, leaving room for the
// provider's chat template and a full reply. No tokenizer or provider calls.
func ChatRequestLimit(raw string, endpoint *dispatch.InferenceEndpoint) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 4096 || n > endpointRequestLimit || endpoint == nil || endpoint.Protocol != dispatch.ProtocolOpenAIChat {
		return 0, errors.New("chat request bytes require a named openai-chat endpoint and 4096..2097152 bytes")
	}
	return n, nil
}

// ChatWindow applies to one named endpoint sidecar. A planner setting must
// never silently opt a Task or an independent review into compaction.
type ChatWindow struct {
	Bytes    int
	Executor bool
}

func NewChatWindow(planner, executor string, endpoint *dispatch.InferenceEndpoint) (ChatWindow, error) {
	if planner != "" && executor != "" {
		return ChatWindow{}, errors.New("conflicting chat request budgets")
	}
	raw := planner
	if executor != "" {
		raw = executor
	}
	n, err := ChatRequestLimit(raw, endpoint)
	return ChatWindow{Bytes: n, Executor: executor != ""}, err
}

type chatMessage = map[string]json.RawMessage

type toolResult struct {
	message  chatMessage
	original json.RawMessage
	marker   string
	tail     bool
}

// bound edits only the outbound copy. Keep instructions, decisions, IDs,
// output allowance and tool structure. Reserve room for the newest results
// first. The worker's original transcript remains authoritative.
func (w ChatWindow) bound(raw []byte) ([]byte, error) {
	if w.Bytes == 0 || len(raw) <= w.Bytes {
		return raw, nil
	}
	var body map[string]json.RawMessage
	var messages []chatMessage
	if json.Unmarshal(raw, &body) != nil || json.Unmarshal(body["messages"], &messages) != nil {
		return nil, errors.New("invalid chat")
	}
	results, edits := w.compact(messages)
	encode := func() ([]byte, error) {
		b, err := json.Marshal(messages)
		if err != nil {
			return nil, err
		}
		body["messages"] = b
		return json.Marshal(body)
	}
	compact, err := encode()
	if err != nil {
		return nil, err
	}
	room := w.Bytes - len(compact)
	// Only touch acknowledged edits when even omitting all replaceable
	// results is insufficient. Keep the latest successful mutation intact.
	for i := 0; room < 0 && i+1 < len(edits); i++ {
		room += omitEdit(edits[i])
	}
	if room < 0 {
		return nil, errors.New("protected chat exceeds window")
	}
	for i := len(results) - 1; i >= 0; i-- {
		r := results[i]
		size := len(r.message["content"])
		if cost := len(r.original) - size; cost <= room {
			r.message["content"] = r.original
			room -= cost
			continue
		}
		r.message["content"] = r.clipped(room + size)
		break
	}
	out, err := encode()
	if err != nil || len(out) > w.Bytes {
		return nil, errors.New("chat request exceeds byte budget")
	}
	return out, nil
}

// Match only complete, unambiguous tool exchanges. A new assistant turn
// starts a fresh ID namespace. Calls in a batch may return out of order.
func pairedTools(assistant chatMessage, tools []chatMessage) []string {
	var calls []struct {
		ID       string
		Function struct{ Name string }
	}
	if json.Unmarshal(assistant["tool_calls"], &calls) != nil || len(calls) != len(tools) {
		return nil
	}
	pending := make(map[string]string, len(calls))
	for _, c := range calls {
		if c.ID == "" || c.Function.Name == "" || pending[c.ID] != "" {
			return nil
		}
		pending[c.ID] = c.Function.Name
	}
	names := make([]string, len(tools))
	for i, m := range tools {
		var id string
		if json.Unmarshal(m["tool_call_id"], &id) != nil || pending[id] == "" {
			return nil
		}
		names[i] = pending[id]
		delete(pending, id)
	}
	return names
}

func (w ChatWindow) compact(messages []chatMessage) ([]toolResult, []editExchange) {
	var results []toolResult
	var edits []editExchange
	for i, m := range messages {
		if string(m["role"]) != "\"assistant\"" {
			continue
		}
		end := i + 1
		for end < len(messages) && string(messages[end]["role"]) == "\"tool\"" {
			end++
		}
		tools := messages[i+1 : end]
		for j, name := range pairedTools(m, tools) {
			tool := tools[j]
			var content string
			if json.Unmarshal(tool["content"], &content) != nil {
				continue
			}
			if w.Executor && len(tools) == 1 && (name == "write_file" || name == "edit_file") {
				if edit, ok := acknowledgedEdit(m, name, content); ok {
					edits = append(edits, edit)
				}
				continue
			}
			marker, tail := w.omission(name, content)
			if marker == "" {
				continue
			}
			b, _ := json.Marshal(marker)
			if len(tool["content"]) > len(b) {
				results = append(results, toolResult{tool, tool["content"], marker, tail})
				tool["content"] = b
			}
		}
	}
	return results, edits
}

func (w ChatWindow) omission(name, content string) (string, bool) {
	if name == "read_file" || name == "git_read" {
		if w.Executor {
			return "\n[TIDE: repository output omitted. Re-read a narrower range if needed.]", false
		}
		return omittedRead, false
	}
	if !w.Executor || (name != "run_command" && name != "run_gate_command") {
		return "", false
	}
	line, rest, _ := strings.Cut(content, "\n")
	code, ok := strings.CutPrefix(line, "exit_code=")
	if _, err := strconv.ParseInt(code, 10, 32); !ok || err != nil || !strings.HasPrefix(rest, "stdout:\n") {
		return "", false
	}
	return line + "\n[TIDE: command output omitted to fit the context window.]\n", true
}

// Clip decoded text at a UTF-8 boundary, accounting for JSON escaping.
// Reads keep a prefix. Command output keeps the exit status and a diagnostic tail.
func (r toolResult) clipped(budget int) json.RawMessage {
	var s string
	_ = json.Unmarshal(r.original, &s)
	if r.tail {
		_, s, _ = strings.Cut(s, "\n")
	}
	for n := min(len(s), budget); n > 0; n /= 2 {
		var text string
		if r.tail {
			start := len(s) - n
			for start < len(s) && !utf8.RuneStart(s[start]) {
				start++
			}
			text = r.marker + s[start:]
		} else {
			for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
				n--
			}
			text = s[:n] + r.marker
		}
		if b, _ := json.Marshal(text); len(b) <= budget {
			return b
		}
	}
	return r.message["content"]
}

type editExchange struct {
	message  chatMessage
	calls    []chatMessage
	function chatMessage
	args     map[string]string
}

// Only single, successful file mutations with the worker's exact acknowledgment
// qualify. Preserve the path and all outer fields, including provider extensions.
func acknowledgedEdit(m chatMessage, name, result string) (editExchange, bool) {
	e := editExchange{message: m}
	var raw string
	if json.Unmarshal(m["tool_calls"], &e.calls) != nil || len(e.calls) != 1 ||
		json.Unmarshal(e.calls[0]["function"], &e.function) != nil ||
		json.Unmarshal(e.function["arguments"], &raw) != nil ||
		dispatch.RejectDuplicateJSONKeys([]byte(raw)) != nil || json.Unmarshal([]byte(raw), &e.args) != nil || e.args["path"] == "" {
		return editExchange{}, false
	}
	if name == "write_file" {
		content, ok := e.args["content"]
		return e, ok && len(e.args) == 2 && result == "write_file: wrote "+strconv.Itoa(len(content))+" bytes to "+e.args["path"]
	}
	_, oldOK := e.args["old"]
	_, newOK := e.args["new"]
	return e, oldOK && newOK && len(e.args) == 3 && result == "edit_file: applied 1 replacement in "+e.args["path"]
}

func omitEdit(e editExchange) int {
	for key := range e.args {
		if key != "path" {
			e.args[key] = "[TIDE: previous edit omitted. Read the current file.]"
		}
	}
	args, _ := json.Marshal(e.args)
	e.function["arguments"], _ = json.Marshal(string(args))
	e.calls[0]["function"], _ = json.Marshal(e.function)
	updated, _ := json.Marshal(e.calls)
	if saved := len(e.message["tool_calls"]) - len(updated); saved > 0 {
		e.message["tool_calls"] = updated
		return saved
	}
	return 0
}
