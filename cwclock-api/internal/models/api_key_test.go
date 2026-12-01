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

// The assistant's tool keys never appear in a user's (or anyone's) listing.
func TestVisibleApiKeysHidesToolKeys(t *testing.T) {
	keys := []ApiKey{
		{ID: "1", Description: "CI deploy"},
		{ID: "2", Description: "ai-agent-x7k2p9"},
		{ID: "3", Description: "mobile"},
	}
	got := VisibleApiKeys(keys)
	if len(got) != 2 || got[0].ID != "1" || got[1].ID != "3" {
		t.Errorf("VisibleApiKeys = %+v; want keys 1 and 3", got)
	}
}
