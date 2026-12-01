package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"cwclock-api/internal/models"
)

// fakeToolKeys records what the tool-key flow asks of the API-key store.
type fakeToolKeys struct {
	calls     []string // "purge", "create", "delete", in order
	createErr error
	deleteErr error

	userID      string
	description string
	expiresAt   *time.Time
	deletedID   string
	deleteCtxOK bool
	purgePrefix string
}

func (f *fakeToolKeys) Create(_ context.Context, userID, description string, expiresAt *time.Time) (models.ApiKey, string, error) {
	f.calls = append(f.calls, "create")
	if f.createErr != nil {
		return models.ApiKey{}, "", f.createErr
	}
	f.userID, f.description, f.expiresAt = userID, description, expiresAt
	return models.ApiKey{ID: "key-1", UserID: userID, Description: description, ExpiresAt: expiresAt}, "tool-token", nil
}

func (f *fakeToolKeys) Delete(ctx context.Context, userID, id string) error {
	f.calls = append(f.calls, "delete")
	f.deletedID = id
	f.deleteCtxOK = ctx.Err() == nil
	return f.deleteErr
}

func (f *fakeToolKeys) PurgeExpiredByPrefix(_ context.Context, _ string, prefix string) (int64, error) {
	f.calls = append(f.calls, "purge")
	f.purgePrefix = prefix
	return 1, nil
}

var toolKeyName = regexp.MustCompile(`^ai-agent-[a-z0-9]{6}$`)

func TestWithToolKeyMintsNamedKeyWithTTLAndDeletesItAfterSuccess(t *testing.T) {
	keys := &fakeToolKeys{}
	h := (&AIHandler{}).WithToolKeys(keys, 3*time.Hour)

	before := time.Now()
	var got string
	h.withToolKey(context.Background(), "user-1", func(apiKey string) {
		got = apiKey
		if keys.deletedID != "" {
			t.Fatal("the key was deleted before the prompt finished")
		}
	})

	if got != "tool-token" {
		t.Errorf("fn got %q; want the minted token", got)
	}
	if !toolKeyName.MatchString(keys.description) {
		t.Errorf("key name %q does not match ai-agent-[a-z0-9]{6}", keys.description)
	}
	if keys.userID != "user-1" {
		t.Errorf("key minted for %q; want the caller", keys.userID)
	}
	if keys.expiresAt == nil {
		t.Fatal("key minted without an expiration")
	}
	if d := keys.expiresAt.Sub(before); d < 3*time.Hour-time.Second || d > 3*time.Hour+time.Second {
		t.Errorf("key lives %v; want 3h", d)
	}
	if keys.deletedID != "key-1" {
		t.Errorf("deleted %q; want key-1", keys.deletedID)
	}
	if want := "purge,create,delete"; strings.Join(keys.calls, ",") != want {
		t.Errorf("calls = %v; want %s", keys.calls, want)
	}
	if keys.purgePrefix != models.AIToolKeyPrefix {
		t.Errorf("purged prefix %q; want %q", keys.purgePrefix, models.AIToolKeyPrefix)
	}
}

func TestWithToolKeyDefaultsToTwoHours(t *testing.T) {
	keys := &fakeToolKeys{}
	h := (&AIHandler{}).WithToolKeys(keys, 0)
	before := time.Now()
	h.withToolKey(context.Background(), "user-1", func(string) {})
	if d := keys.expiresAt.Sub(before); d < 2*time.Hour-time.Second || d > 2*time.Hour+time.Second {
		t.Errorf("key lives %v; want the 2h default", d)
	}
}

func TestWithToolKeyDeletesAfterFailureAndCancelledRequest(t *testing.T) {
	keys := &fakeToolKeys{}
	h := (&AIHandler{}).WithToolKeys(keys, time.Hour)

	// The provider failed and the client hung up: the key is still deleted, on a
	// context that outlives the request.
	ctx, cancel := context.WithCancel(context.Background())
	h.withToolKey(ctx, "user-1", func(string) { cancel() })

	if keys.deletedID != "key-1" {
		t.Fatalf("deleted %q; want key-1", keys.deletedID)
	}
	if !keys.deleteCtxOK {
		t.Error("the deletion ran on the cancelled request context")
	}
}

func TestWithToolKeyDeletesAfterPanic(t *testing.T) {
	keys := &fakeToolKeys{}
	h := (&AIHandler{}).WithToolKeys(keys, time.Hour)

	func() {
		defer func() { _ = recover() }()
		h.withToolKey(context.Background(), "user-1", func(string) { panic("boom") })
	}()

	if keys.deletedID != "key-1" {
		t.Errorf("deleted %q after a panic; want key-1", keys.deletedID)
	}
}

func TestWithToolKeyDeleteFailureIsTolerated(t *testing.T) {
	keys := &fakeToolKeys{deleteErr: errors.New("db down")}
	h := (&AIHandler{}).WithToolKeys(keys, time.Hour)
	ran := false
	h.withToolKey(context.Background(), "user-1", func(string) { ran = true })
	if !ran || keys.deletedID != "key-1" {
		t.Errorf("ran=%v deleted=%q; want the prompt answered and a delete attempted", ran, keys.deletedID)
	}
}

func TestWithToolKeyFailsClosedWhenMintingFails(t *testing.T) {
	keys := &fakeToolKeys{createErr: errors.New("db down")}
	h := (&AIHandler{}).WithToolKeys(keys, time.Hour)

	got := "unset"
	h.withToolKey(context.Background(), "user-1", func(apiKey string) { got = apiKey })
	if got != "" {
		t.Errorf("fn got %q; want no credential at all", got)
	}
	if keys.deletedID != "" {
		t.Errorf("deleted %q; nothing was minted", keys.deletedID)
	}
}

func TestWithToolKeyWithoutStoreGivesNoCredential(t *testing.T) {
	got := "unset"
	(&AIHandler{}).withToolKey(context.Background(), "user-1", func(apiKey string) { got = apiKey })
	if got != "" {
		t.Errorf("fn got %q; want no credential", got)
	}
}

func TestAIToolKeyNameIsRandom(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		name, err := aiToolKeyName()
		if err != nil {
			t.Fatal(err)
		}
		if !toolKeyName.MatchString(name) {
			t.Fatalf("name %q does not match ai-agent-[a-z0-9]{6}", name)
		}
		seen[name] = true
	}
	if len(seen) < 45 {
		t.Errorf("only %d distinct names out of 50", len(seen))
	}
}

// The tool sends the prompt's key as X-Api-Key and nothing else: the caller's own
// JWT and API key on the chat request never reach the tool call.
func TestToolCwclockAPISendsOnlyTheToolKey(t *testing.T) {
	var gotKey, gotAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotAuth = r.Header.Get("X-Api-Key"), r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer api.Close()

	h := &AIHandler{apiBaseURL: api.URL}
	chat := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)
	chat.Header.Set("Authorization", "Bearer caller-jwt")
	chat.Header.Set("X-Api-Key", "caller-api-key")

	result := h.toolCwclockAPI(chat, "tool-token", http.MethodGet, "/v1/organizations", nil)

	if gotKey != "tool-token" {
		t.Errorf("X-Api-Key = %q; want the tool key", gotKey)
	}
	if gotAuth != "" {
		t.Errorf("Authorization = %q; the caller's JWT must never be forwarded", gotAuth)
	}
	if !strings.Contains(result, `"status":200`) {
		t.Errorf("result = %s; want the 200 relayed", result)
	}
}

func TestToolCwclockAPIWithoutKeySendsNoCredential(t *testing.T) {
	var gotKey, gotAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotAuth = r.Header.Get("X-Api-Key"), r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer api.Close()

	h := &AIHandler{apiBaseURL: api.URL}
	chat := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)
	chat.Header.Set("Authorization", "Bearer caller-jwt")
	chat.Header.Set("X-Api-Key", "caller-api-key")

	result := h.toolCwclockAPI(chat, "", http.MethodGet, "/v1/organizations", nil)

	if gotKey != "" || gotAuth != "" {
		t.Errorf("X-Api-Key=%q Authorization=%q; want no credential (fail closed)", gotKey, gotAuth)
	}
	if !strings.Contains(result, `"forbidden":true`) {
		t.Errorf("result = %s; want the 401 relayed as data", result)
	}
}

func TestApiKeyCreateRefusesTheReservedPrefix(t *testing.T) {
	h := NewApiKeyHandler(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/apikeys", strings.NewReader(`{"description":"AI-Agent-abc123"}`))
	rec := httptest.NewRecorder()
	h.Create(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), CodeApiKeyReservedPrefix) {
		t.Errorf("status %d body %s; want 400 %s", rec.Code, rec.Body.String(), CodeApiKeyReservedPrefix)
	}
}
