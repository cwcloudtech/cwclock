package notify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

type unreachable struct{}

func (unreachable) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no route to host")
}

// The token is in the URL, which the errors of net/http quote.
func TestErrorsHideTheToken(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	for _, d := range []*Discord{NewDiscord("123/secret-token"), NewDiscord("123/secret-token\nx")} {
		d.http = &http.Client{Transport: unreachable{}}
		err := d.post(context.Background(), nil)
		if err == nil {
			t.Fatal("the failure isn't reported")
		}
		if got := err.Error() + logs.String(); strings.Contains(got, "secret-token") {
			t.Errorf("the token leaks: %s", got)
		}
	}
}
