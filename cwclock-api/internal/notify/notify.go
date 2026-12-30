// Package notify posts the notices of the API to Discord and Slack webhooks. Both
// take the messages of Slack and are independent: with the two tokens, each
// notice goes to both. A token that is blank or the "changeit" sentinel disables
// its webhook, so a deployment without any silently sends nothing.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	disableSentinel = "changeit"
	discordWebhooks = "https://discord.com/api/webhooks/"
	slackWebhooks   = "https://hooks.slack.com/services/"
	// limitSize is the Discord message length cap, the lowest one; longer notices
	// are truncated.
	limitSize = 2000
	// infoBlue is the attachment colour for every notice - the "info" blue the
	// comwork tooling uses, so the alerts read as one family.
	infoBlue = "#95C8F3"
)

// slackEscape keeps the text of a user from being read as a mention or a link:
// "<!channel>" would ping everyone.
var slackEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// Notifier posts each notice to every webhook that has a token.
type Notifier struct {
	webhooks []webhook
	http     *http.Client
}

type webhook struct {
	name, url string
	escape    *strings.Replacer
}

// New builds the notifier from the tokens of the webhooks, or their whole
// addresses: {id}/{token} for Discord (DISCORD_TOKEN), T.../B.../... for Slack
// (SLACK_TOKEN).
func New(discordToken, slackToken string) *Notifier {
	n := &Notifier{http: &http.Client{Timeout: 15 * time.Second}}
	if token := clean(discordToken, discordWebhooks); token != "" {
		n.webhooks = append(n.webhooks, webhook{name: "discord", url: discordWebhooks + token + "/slack", escape: strings.NewReplacer()})
	}
	if token := clean(slackToken, slackWebhooks); token != "" {
		n.webhooks = append(n.webhooks, webhook{name: "slack", url: slackWebhooks + token, escape: slackEscape})
	}
	return n
}

func clean(token, webhooks string) string {
	token = strings.Trim(strings.TrimPrefix(strings.TrimSpace(token), webhooks), "/")
	if strings.Contains(token, disableSentinel) {
		return ""
	}
	return token
}

// Enabled reports whether at least one webhook is configured.
func (n *Notifier) Enabled() bool { return n != nil && len(n.webhooks) > 0 }

// SendText posts a notice as a coloured attachment: the "[TAG] :emoji:" prefix
// becomes the attachment title and the rest becomes the body. Truncated to the
// Discord limit. A no-op when disabled, and safe on a nil receiver; errors are
// swallowed by callers that treat alerting as best-effort.
func (n *Notifier) SendText(ctx context.Context, text string) error {
	if !n.Enabled() {
		return nil
	}
	if len(text) > limitSize {
		text = text[:limitSize]
	}
	title, bodyText := splitNotice(text)
	return n.each(func(w webhook) error {
		body, err := json.Marshal(map[string]any{
			"attachments": []map[string]any{{
				"color": infoBlue,
				"title": w.escape.Replace(title),
				"text":  w.escape.Replace(bodyText),
			}},
		})
		if err != nil {
			return err
		}
		return n.post(ctx, w, body)
	})
}

// each runs send for every webhook at once: one that is slow or down neither
// stops nor delays the others.
func (n *Notifier) each(send func(webhook) error) error {
	failures := make([]error, len(n.webhooks))
	var wg sync.WaitGroup
	for i, w := range n.webhooks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			failures[i] = send(w)
		}()
	}
	wg.Wait()
	return errors.Join(failures...)
}

// splitNotice turns a "[TAG] :emoji: rest" line into an attachment title
// ("TAG :emoji:") and body ("rest"). A line that doesn't open with a [tag] has
// no title and becomes the body as-is.
func splitNotice(text string) (title, body string) {
	s := strings.TrimSpace(text)
	if !strings.HasPrefix(s, "[") {
		return "", s
	}
	closeIdx := strings.IndexByte(s, ']')
	if closeIdx < 0 {
		return "", s
	}
	tag := strings.TrimSpace(s[1:closeIdx])
	rest := strings.TrimSpace(s[closeIdx+1:])
	// An optional :emoji: right after the tag joins it in the title.
	if strings.HasPrefix(rest, ":") {
		if end := strings.IndexByte(rest[1:], ':'); end >= 0 {
			tag += " " + rest[:end+2]
			rest = strings.TrimSpace(rest[end+2:])
		}
	}
	return tag, rest
}

func (n *Notifier) post(ctx context.Context, w webhook, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid %s webhook token", w.name)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.http.Do(req)
	if err != nil {
		err = withoutURL(err)
		slog.Default().Error("webhook transport error", "webhook", w.name, "err", err)
		return fmt.Errorf("%s webhook: %w", w.name, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	// The webhook URL carries the secret token, so it is deliberately NOT logged.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Default().Error("webhook response", "webhook", w.name, "status", resp.StatusCode, "body", string(b))
		return fmt.Errorf("%s webhook responded %d: %s", w.name, resp.StatusCode, string(b))
	}
	return nil
}

// withoutURL keeps the cause of an error of net/http: its message quotes the
// URL of the webhook, which carries the secret token.
func withoutURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
