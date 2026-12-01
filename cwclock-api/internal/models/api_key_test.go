package models

import "testing"

func TestIsAIToolKey(t *testing.T) {
	for desc, want := range map[string]bool{
		"ai-agent-abc123": true,
		"AI-Agent-ABC123": true,
		"ai-agent-":       true,
		"ai-agent":        false,
		"my ai-agent-key": false,
		"CI deploy":       false,
		"":                false,
	} {
		if got := IsAIToolKey(desc); got != want {
			t.Errorf("IsAIToolKey(%q) = %v; want %v", desc, got, want)
		}
	}
}
