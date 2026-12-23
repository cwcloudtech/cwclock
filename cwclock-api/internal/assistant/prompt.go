package assistant

import (
	"embed"
	"strings"
	"text/template"
)

// The external prompt: the beginning of a prompt to paste in any chat, which
// tells the LLM how to call the MCP server with plain HTTP requests. One Go
// template per language, prompt/<language>.md.tmpl.

//go:embed prompt/*.md.tmpl
var promptFiles embed.FS

var promptTemplates = template.Must(template.New("prompt").Option("missingkey=error").ParseFS(promptFiles, "prompt/*.md.tmpl"))

const defaultPromptLanguage = "en"

// PromptLanguage is the language of the template served for lng ("fr-FR" is
// French); English when it's missing or has no template (Arabic for instance).
func PromptLanguage(lng string) string {
	lng, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(lng)), "-")
	lng, _, _ = strings.Cut(lng, "_")
	if lng != "" && promptTemplates.Lookup(lng+".md.tmpl") != nil {
		return lng
	}
	return defaultPromptLanguage
}

// ExternalPrompt renders the prompt in a language given by PromptLanguage.
func ExternalPrompt(lng, mcpURL, apiKey string) (string, error) {
	var b strings.Builder
	err := promptTemplates.ExecuteTemplate(&b, PromptLanguage(lng)+".md.tmpl", struct{ URL, Key string }{mcpURL, apiKey})
	return b.String(), err
}
