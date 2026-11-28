package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCwcloudLoopRunsToolsAndFeedsResultsBack(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "tok" {
			t.Errorf("missing X-Auth-Token")
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		w.WriteHeader(http.StatusCreated)
		if len(bodies) == 1 {
			_, _ = w.Write([]byte(`{"status":"ok","response":"","finish_reason":"tool_calls",` +
				`"tool_calls":[{"id":"c9","name":"run_cwclock_command","args":{"command":"client"}}],"usage":{"prompt":1,"completion":2,"total":3}}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","response":["You have","2 clients"],"finish_reason":"stop","usage":{"prompt":4,"completion":5,"total":9}}`))
	}))
	defer srv.Close()

	agent := &LLMAgent{modelName: "claude-sonnet", provider: "cwcloud", httpClient: srv.Client(), apiKey: "tok", providerBaseUrl: srv.URL}
	var ran []string
	callTool := func(_ context.Context, name string, args map[string]interface{}) (string, error) {
		ran = append(ran, name+":"+args["command"].(string))
		return "acme, globex", nil
	}
	tools := []CwcloudTool{{Name: "run_cwclock_command", Description: "run", Parameters: map[string]any{"type": "object"}}}

	result, err := agent.cwcloudLoop(context.Background(), []AgentConversationMessage{
		{Role: "system", Message: "be brief"},
		{Role: "user", Message: "my clients?"},
	}, 512, tools, callTool)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if result.Response != "You have\n2 clients" {
		t.Errorf("response = %q", result.Response)
	}
	if result.Usage.Prompt != 5 || result.Usage.Completion != 7 || result.Usage.Total != 12 {
		t.Errorf("usage = %+v (want summed 5/7/12)", result.Usage)
	}
	if len(ran) != 1 || ran[0] != "run_cwclock_command:client" {
		t.Errorf("tools run = %v", ran)
	}
	if len(bodies) != 2 {
		t.Fatalf("calls = %d", len(bodies))
	}

	first := bodies[0]
	if first["system"] != "be brief" || first["adapter"] != "claude-sonnet" || first["enable_history"] != false {
		t.Errorf("first request = %v", first)
	}
	if ts, ok := first["tools"].([]any); !ok || len(ts) != 1 {
		t.Errorf("tools = %#v", first["tools"])
	}
	if msgs := first["messages"].([]any); len(msgs) != 1 || msgs[0].(map[string]any)["role"] != "user" {
		t.Errorf("first messages = %v (no system turn expected)", msgs)
	}

	msgs := bodies[1]["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("second messages = %v", msgs)
	}
	assistant := msgs[1].(map[string]any)
	call := assistant["tool_calls"].([]any)[0].(map[string]any)
	if assistant["role"] != "assistant" || call["id"] != "c9" || call["name"] != "run_cwclock_command" {
		t.Errorf("assistant turn = %v", assistant)
	}
	if args, ok := call["args"].(map[string]any); !ok || args["command"] != "client" {
		t.Errorf("args must be an object: %#v", call["args"])
	}
	tool := msgs[2].(map[string]any)
	if tool["role"] != "tool" || tool["tool_call_id"] != "c9" || tool["tool_name"] != "run_cwclock_command" || tool["message"] != "acme, globex" {
		t.Errorf("tool turn = %v", tool)
	}
}

func TestCwcloudLoopAlwaysSendsToolsArray(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"ok","response":"hi"}`))
	}))
	defer srv.Close()

	agent := &LLMAgent{modelName: "m", httpClient: srv.Client(), apiKey: "tok", providerBaseUrl: srv.URL}
	if _, err := agent.cwcloudLoop(context.Background(), []AgentConversationMessage{{Role: "user", Message: "x"}}, 10, nil, nil); err != nil {
		t.Fatalf("err: %v", err)
	}
	if ts, ok := body["tools"].([]any); !ok || len(ts) != 0 {
		t.Errorf("tools = %#v (want [] — absent makes CWCloud run its own assistant)", body["tools"])
	}
	if _, has := body["system"]; has {
		t.Errorf("no system expected when none given")
	}
}
