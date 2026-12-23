package assistant

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func TestPromptLanguage(t *testing.T) {
	for lng, want := range map[string]string{
		"": "en", "en": "en", "fr": "fr", "FR": "fr", " fr ": "fr", "fr-FR": "fr", "fr_FR": "fr",
		"ar": "en", "de": "en", "../fr": "en", "prompt": "en",
	} {
		if got := PromptLanguage(lng); got != want {
			t.Errorf("PromptLanguage(%q) = %q; want %q", lng, got, want)
		}
	}
}

var curlBody = regexp.MustCompile(`(?s)-d '(.*?)'\n`)

func TestExternalPrompt(t *testing.T) {
	const url, key = "https://api.example.com/v1/ai/mcp", "cwclock_secret"
	for lng, ending := range map[string]string{
		"en": "## Write your instructions here ##\n",
		"fr": "## Écrivez vos instructions ici ##\n",
		"ar": "## Write your instructions here ##\n",
	} {
		p, err := ExternalPrompt(lng, url, key)
		if err != nil {
			t.Fatalf("%s: %v", lng, err)
		}
		if !strings.HasSuffix(p, ending) {
			t.Errorf("%s: doesn't end with %q", lng, ending)
		}
		if n := strings.Count(p, "```shell\ncurl -sS -X POST '"+url+"'"); n != 2 {
			t.Errorf("%s: %d curl commands in a shell block; want 2", lng, n)
		}
		if n := strings.Count(p, "-H 'X-Api-Key: "+key+"'"); n != 2 {
			t.Errorf("%s: %d X-Api-Key headers; want 2", lng, n)
		}
		bodies := curlBody.FindAllStringSubmatch(p, -1)
		if len(bodies) != 2 {
			t.Fatalf("%s: %d bodies; want 2", lng, len(bodies))
		}
		for _, b := range bodies {
			if !json.Valid([]byte(b[1])) {
				t.Errorf("%s: invalid JSON body %s", lng, b[1])
			}
		}
	}
}
