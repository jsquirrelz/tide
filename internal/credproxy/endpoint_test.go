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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestNamedEndpointTLSPathCredentialsAndDenials(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider dispatch.ProviderSpec
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	calls := 0
	entered := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer selected-key" {
			t.Errorf("wrong path/key: %s", r.URL.Path)
		}
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		if body["hold"] == true {
			close(entered)
			<-release
		}
		if body["model"] != "fixture-coder" {
			t.Error("model drift")
		}
		if body["redirect"] == true {
			w.Header().Set("Location", "https://unapproved.invalid/v1/chat/completions")
			w.WriteHeader(302)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()
	// Local TLS fixture has a generated root; hostname/certificate verification
	// remains enabled by its transport. Production uses the default transport.
	oldTransport := http.DefaultTransport
	http.DefaultTransport = upstream.Client().Transport
	defer func() { http.DefaultTransport = oldTransport }()
	e := *provider.Endpoint
	e.BaseURL, e.MaxConcurrent = upstream.URL+"/api/v1", 1
	e = e.WithDigest()
	key := []byte("12345678901234567890123456789012")
	token, err := Sign(key, "dispatch", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	p := &Proxy{Endpoint: &e, SigningKey: key, ExpectedTaskUID: "dispatch", ProviderKeys: map[string]string{"/openai": "selected-key", "/anthropic": "unrelated-key"}}
	h, err := p.Handler()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, body, token string
		status            int
	}{
		{"/openai/v1/chat/completions", `{"model":"fixture-coder","messages":[]}`, token, 200},
		{"/openai/v1/chat/completions", `{"model":"fixture-coder","redirect":true}`, token, 502},
		{"/anthropic/v1/messages", `{"model":"fixture-coder"}`, token, 403},
		{"/v1/messages", `{"model":"fixture-coder"}`, token, 403},
		{"/openai/v1/responses", `{"model":"fixture-coder"}`, token, 403},
		{"/openai/v1/chat/completions/extra", `{"model":"fixture-coder"}`, token, 403},
		{"/openai/v1/chat/completions", `{"model":"other"}`, token, 403},
		{"/openai/v1/chat/completions", `{"model":"fixture-coder","models":["other"]}`, token, 403},
		{"/openai/v1/chat/completions", `{"model":"fixture-coder","fallbacks":["other"]}`, token, 403},
		{"/openai/v1/chat/completions", `{"model":"fixture-coder","route":"fallback"}`, token, 403},
		{"/openai/v1/chat/completions", `{"model":"fixture-coder","provider":{"order":["other"]}}`, token, 403},
		{"/openai/v1/chat/completions", `{"model":"fixture-coder"}`, "wrong-token", 401},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != tc.status {
			t.Errorf("%s got %d want %d: %s", tc.path, out.Code, tc.status, out.Body.String())
		}
	}
	if calls != 2 {
		t.Errorf("upstream calls=%d want 2", calls)
	}
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		req := httptest.NewRequest("POST", "/openai/v1/chat/completions", strings.NewReader(`{"model":"fixture-coder","hold":true}`))
		req.Header.Set("Authorization", "Bearer "+token)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first inference did not start")
	}
	req := httptest.NewRequest("POST", "/openai/v1/chat/completions", strings.NewReader(`{"model":"fixture-coder"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	recorded := httptest.NewRecorder()
	h.ServeHTTP(recorded, req)
	close(release)
	<-firstDone
	if recorded.Code != 429 {
		t.Fatalf("concurrent request bypassed endpoint capacity: %d", recorded.Code)
	}

}

// Incident: a check asks several short questions at once. The proxy let one request
// through at a time, whatever the profile allowed, and the check failed.
func TestJobHoldsAsManyRequestsAsItsProfileAllows(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider dispatch.ProviderSpec
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	for allowed, want := range map[int]int{1: 1, 3: 3, 50: dispatch.MaxRequestsPerJob} {
		t.Run(fmt.Sprint(allowed), func(t *testing.T) {
			entered, release := make(chan struct{}, 64), make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				entered <- struct{}{}
				<-release
				w.WriteHeader(http.StatusOK)
			}))
			defer upstream.Close()
			e := *provider.Endpoint
			e.MaxConcurrent = allowed
			key := []byte("12345678901234567890123456789012")
			token, err := Sign(key, "dispatch", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			e.BaseURL = strings.Replace(upstream.URL, "http://", "https://", 1) + "/api/v1"
			e = e.WithDigest()
			p := &Proxy{Endpoint: &e, SigningKey: key, ExpectedTaskUID: "dispatch", ProviderKeys: map[string]string{"/openai": "selected-key"}}
			old := http.DefaultTransport
			http.DefaultTransport = plainTransport{}
			defer func() { http.DefaultTransport = old }()
			h, err := p.Handler()
			if err != nil {
				t.Fatal(err)
			}
			ask := func() int {
				req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(`{"model":"fixture-coder"}`))
				req.Header.Set("Authorization", "Bearer "+token)
				out := httptest.NewRecorder()
				h.ServeHTTP(out, req)
				return out.Code
			}
			codes, free := make(chan int, want+1), sync.OnceFunc(func() { close(release) })
			defer free()
			for range want {
				go func() { codes <- ask() }()
			}
			for n := range want {
				select {
				case <-entered:
				case code := <-codes:
					t.Fatalf("request %d of %d was refused with %d", n+1, want, code)
				case <-time.After(5 * time.Second):
					t.Fatalf("only %d of %d requests are open", n, want)
				}
			}
			if code := ask(); code != http.StatusTooManyRequests {
				t.Errorf("one more than the profile allows got %d", code)
			}
			// The worker has its answer a moment before the proxy frees the slot, and
			// asks the next question at once. That one waits and is not refused.
			go func() { codes <- ask() }()
			time.Sleep(requestSlotGrace / 10)
			free()
			for range want + 1 {
				if code := <-codes; code != http.StatusOK {
					t.Errorf("a permitted request got %d", code)
				}
			}
		})
	}
}

// The worker asks no more questions at once than the proxy lets through.
func TestWorkerAndProxyShareTheRequestLimit(t *testing.T) {
	worker, err := os.ReadFile("../../cmd/tide-langgraph-verifier/verifier/__main__.py")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("\nMAX_COMPARISONS_AT_ONCE = %d\n", dispatch.MaxRequestsPerJob); !strings.Contains(string(worker), want) {
		t.Fatalf("the worker does not declare %q", strings.TrimSpace(want))
	}
}

// plainTransport sends to the plain test server what is addressed to https.
type plainTransport struct{}

func (plainTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme = "http"
	return (&http.Transport{}).RoundTrip(r)
}

func TestProfilesShareAServerWithoutSharingRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../examples/inference/shared-server-endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := dispatch.ParseInferenceEndpoints(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, e := range profiles {
		keys[e.Model] = "fixture-" + e.SecretName
	}
	gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.URL.Path != "/v1/chat/completions" ||
			keys[body.Model] == "" || r.Header.Get("Authorization") != "Bearer "+keys[body.Model] {
			t.Error("incorrect model, path or credential at shared gateway")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer gateway.Close()
	old := http.DefaultTransport
	http.DefaultTransport = gateway.Client().Transport
	defer func() { http.DefaultTransport = old }()
	key := []byte("12345678901234567890123456789012")
	for _, e := range profiles {
		e.BaseURL = gateway.URL + "/v1"
		e = e.WithDigest()
		token, err := Sign(key, e.Name, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		p := Proxy{Endpoint: &e, SigningKey: key, ExpectedTaskUID: e.Name, ProviderKeys: map[string]string{"/openai": keys[e.Model]}}
		handler, err := p.Handler()
		if err != nil {
			t.Fatal(err)
		}
		for model := range keys {
			body, _ := json.Marshal(map[string]string{"model": model})
			req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(string(body)))
			req.Header.Set("Authorization", "Bearer "+token)
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			want := http.StatusForbidden
			if model == e.Model {
				want = http.StatusOK
			}
			if out.Code != want {
				t.Fatalf("profile %s returned %d, want %d", e.Name, out.Code, want)
			}
		}
	}
}

func TestOpenRouterRoutingIsEnforcedAtProxy(t *testing.T) {
	e := &dispatch.InferenceEndpoint{Protocol: "openai-chat", Model: "pinned-model", OpenRouterProvider: "pinned-provider"}
	p := &Proxy{Endpoint: e}
	r := httptest.NewRequest("POST", "/openai/v1/chat/completions", strings.NewReader(`{"model":"pinned-model","provider":{"allow_fallbacks":true,"order":["other"]}}`))
	if !p.enforceEndpointRequest(httptest.NewRecorder(), r, "/v1/chat/completions") {
		t.Fatal("request refused")
	}
	body, _ := io.ReadAll(r.Body)
	if strings.Contains(string(body), "other") || !strings.Contains(string(body), `"allow_fallbacks":false`) || !strings.Contains(string(body), `"only":["pinned-provider"]`) {
		t.Fatal("profile pin not enforced")
	}
}

func TestPlannerWindow(t *testing.T) {
	p := Proxy{Endpoint: &dispatch.InferenceEndpoint{Protocol: dispatch.ProtocolOpenAIChat, Model: "fixture"}, ChatWindow: ChatWindow{Bytes: 220000}}
	messages := []map[string]any{{"role": "system", "content": "immutable contract"}, {"role": "user", "content": "pinned planning input"}}
	for i := range 28 {
		id := fmt.Sprintf("call-%d", i)
		name := "git_read"
		if i%2 > 0 {
			name = "read_file"
		}
		messages = append(messages, map[string]any{"role": "assistant", "content": "decision", "tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]string{"name": name, "arguments": "{}"}}}}, map[string]any{"role": "tool", "tool_call_id": id, "content": strings.Repeat("src/日\n", 4500)})
	}
	messages = append(messages, map[string]any{"role": "assistant", "content": "draft", "tool_calls": []any{map[string]any{"id": "draft", "type": "function", "function": map[string]string{"name": "add_task", "arguments": "{}"}}}}, map[string]any{"role": "tool", "tool_call_id": "draft", "content": "preserve this validation"})
	send := func(limit int) ([]byte, int) {
		t.Helper()
		p.ChatWindow.Bytes = limit
		b, _ := json.Marshal(map[string]any{"messages": messages, "model": "fixture", "max_tokens": 16384})
		r := httptest.NewRequest("POST", "/openai/v1/chat/completions", strings.NewReader(string(b)))
		w := httptest.NewRecorder()
		if !p.enforceEndpointRequest(w, r, openAIChatPath) {
			return nil, w.Code
		}
		out, _ := io.ReadAll(r.Body)
		if r.ContentLength != int64(len(out)) {
			t.Fatal("incorrect length")
		}
		return out, 200
	}
	got, status := send(220000)
	if status != 200 || len(got) > 220000 {
		t.Fatalf("planner request 29: status=%d, bytes=%d", status, len(got))
	}
	var wire struct {
		Messages []map[string]any
		Max      int `json:"max_tokens"`
	}
	if err := json.Unmarshal(got, &wire); err != nil || len(wire.Messages) != len(messages) || wire.Max != 16384 {
		t.Fatal("damaged chat or output reserve")
	}
	for i, m := range wire.Messages {
		if m["role"] == "tool" && i < len(messages)-3 && m["content"] != messages[i]["content"] {
			if !strings.Contains(m["content"].(string), "omitted") {
				t.Fatal("silent data loss")
			}
			m["content"] = messages[i]["content"]
		}
		a, _ := json.Marshal(m)
		b, _ := json.Marshal(messages[i])
		if string(a) != string(b) {
			t.Fatalf("message %d changed", i)
		}
	}
	original, status := send(0)
	if status != 200 || len(original) < 900000 {
		t.Fatal("opt-out changed")
	}
	messages = messages[:2]
	messages[0]["content"] = strings.Repeat("x", 300000)
	if _, status = send(220000); status != 413 {
		t.Fatal("unshrinkable request should fail locally")
	}
}

func TestPlannerWindowSingleRead(t *testing.T) {
	const limit = 8192
	contents := strings.Repeat("日<>&\r\n", 20000)
	build := func(tool, id string) []byte {
		b, err := json.Marshal(map[string]any{
			"model": "fixture",
			"messages": []any{
				map[string]any{"role": "assistant", "tool_calls": []any{
					map[string]any{"id": "a", "type": "function", "function": map[string]string{"name": tool}},
					map[string]any{"id": "b", "type": "function", "function": map[string]string{"name": "validate"}},
				}},
				map[string]string{"role": "tool", "tool_call_id": "b", "content": "required evidence"},
				map[string]string{"role": "tool", "tool_call_id": id, "content": contents},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	raw := build("git_read", "a")
	out, err := (ChatWindow{Bytes: limit}).bound(raw)
	if err != nil || len(out) > limit {
		t.Fatal("large read did not fit", err)
	}
	var parsed struct{ Messages []struct{ Content string } }
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Messages) != 3 || parsed.Messages[1].Content != "required evidence" {
		t.Fatal("damaged parallel calls", err)
	}
	clipped := parsed.Messages[2].Content
	prefix, ok := strings.CutSuffix(clipped, omittedRead)
	if !ok || prefix == "" || !strings.HasPrefix(contents, prefix) {
		t.Fatal("invalid or unmarked prefix")
	}
	for _, bad := range [][]byte{build("git_read", "unmatched"), build("draft", "a")} {
		if _, err := (ChatWindow{Bytes: limit}).bound(bad); err == nil {
			t.Fatal("trimmed protected result")
		}
	}
	if unchanged, err := (ChatWindow{Bytes: len(raw)}).bound(raw); err != nil || string(unchanged) != string(raw) {
		t.Fatal("changed exact fit")
	}
}

func TestExecutorWindow(t *testing.T) {
	const limit = 212992
	p := Proxy{Endpoint: &dispatch.InferenceEndpoint{Protocol: dispatch.ProtocolOpenAIChat, Model: "fixture"}}
	const rounds = 181
	messages := make([]map[string]any, 2, 2+2*rounds)
	messages[0] = map[string]any{"role": "system", "content": "immutable contract"}
	messages[1] = map[string]any{"role": "user", "content": "repair findings"}
	for i := range rounds {
		id := fmt.Sprintf("call-%d", i)
		name := []string{"run_command", "git_read", "read_file", "run_gate_command"}[i%4]
		result := strings.Repeat("src/日\n", 720)
		if strings.HasPrefix(name, "run_") {
			result = fmt.Sprintf("exit_code=%d\nstdout:\n%sstderr:\nlast diagnostic %d", i%3, result, i)
		}
		messages = append(messages, map[string]any{"role": "assistant", "content": "decision", "tool_calls": []any{map[string]any{
			"id": id, "type": "function", "function": map[string]string{"name": name, "arguments": "{}"},
		}}}, map[string]any{"role": "tool", "tool_call_id": id, "content": result})
	}
	raw, _ := json.Marshal(map[string]any{"model": "fixture", "max_tokens": 8192, "messages": messages})
	send := func() []byte {
		t.Helper()
		r := httptest.NewRequest("POST", "/openai/v1/chat/completions", strings.NewReader(string(raw)))
		w := httptest.NewRecorder()
		if !p.enforceEndpointRequest(w, r, openAIChatPath) {
			t.Fatalf("status=%d: %s", w.Code, w.Body.String())
		}
		out, _ := io.ReadAll(r.Body)
		if r.ContentLength != int64(len(out)) {
			t.Fatal("incorrect length")
		}
		return out
	}
	original := send()
	p.ChatWindow = ChatWindow{Bytes: limit, Executor: true}
	got := send()
	t.Logf("181 exchanges: original=%d outbound=%d limit=%d", len(original), len(got), limit)
	if len(original) < 900000 || len(got) > limit {
		t.Fatal("oversized executor request")
	}
	var wire struct {
		Messages []map[string]any
		Max      int `json:"max_tokens"`
	}
	if err := json.Unmarshal(got, &wire); err != nil || len(wire.Messages) != len(messages) || wire.Max != 8192 {
		t.Fatal("lost exchange or changed output reserve")
	}
	for i, m := range wire.Messages {
		if m["role"] == "tool" && m["content"] != messages[i]["content"] {
			old := messages[i]["content"].(string)
			content := m["content"].(string)
			status, _, _ := strings.Cut(old, "\n")
			if i == len(messages)-1 || !strings.Contains(content, "omitted") || (strings.HasPrefix(status, "exit_code=") && !strings.HasPrefix(content, status+"\n")) {
				t.Fatalf("lost recent output, omission marker or status at %d", i)
			}
			m["content"] = old
		}
		a, _ := json.Marshal(m)
		b, _ := json.Marshal(messages[i])
		if string(a) != string(b) {
			t.Fatalf("altered exchange %d", i)
		}
	}
}

func TestExecutorWindowProtectedContent(t *testing.T) {
	endpoint := &dispatch.InferenceEndpoint{Protocol: dispatch.ProtocolOpenAIChat, Model: "fixture"}
	for _, pair := range [][2]string{{"4096", "8192"}, {"", "4095"}, {"", "2097153"}, {"", "invalid"}} {
		if _, err := NewChatWindow(pair[0], pair[1], endpoint); err == nil {
			t.Fatal("accepted invalid proxy settings")
		}
	}
	if _, err := NewChatWindow("", "4096", nil); err == nil {
		t.Fatal("accepted unnamed endpoint")
	}
	window, err := NewChatWindow("", "4096", endpoint)
	if err != nil || !window.Executor || window.Bytes != 4096 {
		t.Fatal("lost configured bound", err)
	}
	long := strings.Repeat("日<>&\r\n", 5000)
	build := func(name, id, content string, duplicate bool) []byte {
		calls := []any{map[string]any{"id": "a", "function": map[string]string{"name": name}}, map[string]any{"id": "b", "function": map[string]string{"name": "validate"}}}
		if duplicate {
			calls[1] = calls[0]
		}
		raw, _ := json.Marshal(map[string]any{"model": "fixture", "messages": []any{
			map[string]any{"role": "assistant", "tool_calls": calls},
			map[string]string{"role": "tool", "tool_call_id": "b", "content": "preserve this"},
			map[string]string{"role": "tool", "tool_call_id": id, "content": content},
		}})
		return raw
	}
	command := "exit_code=-9\nstdout:\n" + long + "stderr:\nfailed at line 8"
	raw := build("run_gate_command", "a", command, false)
	out, err := window.bound(raw)
	var parsed struct{ Messages []struct{ Content string } }
	if err != nil || len(out) > window.Bytes || json.Unmarshal(out, &parsed) != nil || len(parsed.Messages) != 3 || parsed.Messages[1].Content != "preserve this" {
		t.Fatal("damaged parallel exchange", err)
	}
	got := parsed.Messages[2].Content
	if !strings.HasPrefix(got, "exit_code=-9\n[TIDE:") || !strings.HasSuffix(got, "stderr:\nfailed at line 8") || strings.Contains(got, "�") {
		t.Fatal("missing exit status or invalid diagnostic tail")
	}
	planner, err := NewChatWindow("4096", "", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = planner.bound(raw); err == nil {
		t.Fatal("planner shortened a command")
	}
	p := Proxy{Endpoint: endpoint, ChatWindow: window}
	for _, bad := range [][]byte{
		build("run_command", "a", long, false),
		build("run_command", "a", "exit_code=unknown\nstdout:\n"+long, false),
		build("run_command", "unknown", command, false),
		build("validate", "a", command, false),
		build("read_file", "a", long, true),
	} {
		r := httptest.NewRequest("POST", "/openai/v1/chat/completions", strings.NewReader(string(bad)))
		w := httptest.NewRecorder()
		if p.enforceEndpointRequest(w, r, openAIChatPath) || w.Code != 413 {
			t.Fatalf("failed to stop oversized protected content locally: %d", w.Code)
		}
	}
}

func TestExecutorWindowAcknowledgedEdits(t *testing.T) {
	window := ChatWindow{Bytes: 4096, Executor: true}
	long := strings.Repeat("日", 4000)
	exchange := func(id, name string, args map[string]string, result string) []any {
		raw, _ := json.Marshal(args)
		return []any{map[string]any{"role": "assistant", "content": "decision", "tool_calls": []any{
			map[string]any{"id": id, "type": "function", "extension": "keep", "function": map[string]string{"name": name, "arguments": string(raw)}},
		}}, map[string]string{"role": "tool", "tool_call_id": id, "content": result}}
	}
	write := exchange("first", "write_file", map[string]string{"path": "one", "content": long}, "write_file: wrote 12000 bytes to one")
	edit := exchange("second", "edit_file", map[string]string{"path": "two", "old": "before", "new": long}, "edit_file: applied 1 replacement in two")
	last := exchange("last", "write_file", map[string]string{"path": "three", "content": "latest"}, "write_file: wrote 6 bytes to three")
	build := func(groups ...[]any) []byte {
		var messages []any
		for _, group := range groups {
			messages = append(messages, group...)
		}
		b, _ := json.Marshal(map[string]any{"messages": messages})
		return b
	}
	raw := build(write, edit, last)
	out, err := window.bound(raw)
	if err != nil || len(out) > window.Bytes || string(raw) != string(build(write, edit, last)) {
		t.Fatal("failed to fit historical edit payloads", err)
	}
	var got struct{ Messages []map[string]any }
	if json.Unmarshal(out, &got) != nil || len(got.Messages) != 6 {
		t.Fatal("invalid compacted transcript")
	}
	for i, group := range [][]any{write, edit, last} {
		original, _ := json.Marshal(group)
		pair := got.Messages[2*i : 2*i+2]
		if i < 2 {
			fn := pair[0]["tool_calls"].([]any)[0].(map[string]any)["function"].(map[string]any)
			old := group[0].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)["function"].(map[string]string)["arguments"]
			var args, expected map[string]string
			if json.Unmarshal([]byte(fn["arguments"].(string)), &args) != nil || json.Unmarshal([]byte(old), &expected) != nil || args["path"] != expected["path"] || len(args) != len(expected) {
				t.Fatal("damaged file arguments")
			}
			for key := range expected {
				if key != "path" && !strings.Contains(args[key], "omitted") {
					t.Fatal("unmarked edit")
				}
			}
			fn["arguments"] = old
		}
		actual, _ := json.Marshal(pair)
		if string(actual) != string(original) {
			t.Fatalf("altered protected exchange %d", i)
		}
	}
	failed := exchange("first", "write_file", map[string]string{"path": "one", "content": long}, "write_file: could not write")
	wrong := exchange("first", "write_file", map[string]string{"path": "one", "content": long}, "write_file: wrote 12000 bytes to other")
	for _, protected := range [][]byte{build(write), build(edit), build(failed, last), build(wrong, last)} {
		if _, err := window.bound(protected); err == nil {
			t.Fatal("shortened a failed, mismatched, or latest edit")
		}
	}
}
