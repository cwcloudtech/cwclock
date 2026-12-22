package mcp

import (
	"cwclock/cmd/ai/agent"
	"net/http/httptest"
	"strings"
	"testing"

	mcp_golang "github.com/metoro-io/mcp-golang"
	mcp_http_transport "github.com/metoro-io/mcp-golang/transport/http"
)

// The agent sends its own API key to the MCP server: it only gets past the initialization with the right one.
func TestAgentPropagatesAPIKeyToMCP(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CWCLOCK_OPENAI_API_KEY", "unused")
	for _, c := range []struct {
		server, agent string
		ok            bool
	}{{"", "", true}, {"s3cret", "s3cret", true}, {"s3cret", "", false}, {"s3cret", "wrong", false}} {
		transport := mcp_http_transport.NewGinTransport()
		if err := mcp_golang.NewServer(transport).Serve(); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(mcpHandler(transport, "/mcp", c.server))
		t.Setenv("CWCLOCK_CLI_AI_API_KEY", c.agent)
		_, err := agent.NewLLMAgent(srv.URL+"/mcp", "m", "openai").ProcessPrompt("hello")
		srv.Close()
		// Without any tool the agent stops right after the initialization: that error means the key was accepted.
		refused := err != nil && strings.Contains(err.Error(), "401")
		if refused == c.ok {
			t.Errorf("server %q, agent %q: %v", c.server, c.agent, err)
		}
		if c.ok && (err == nil || !strings.Contains(err.Error(), "no tools available")) {
			t.Errorf("server %q, agent %q: %v", c.server, c.agent, err)
		}
	}
}
