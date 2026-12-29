package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"cwclock-api/internal/middleware"
	"cwclock-api/internal/models"
	"cwclock-api/internal/store"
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

// A Web CLI terminal token takes a signed-in session: an X-Api-Key request is
// refused, so an API key can't mint a terminal credential (no modal would ever
// revoke it).
func TestTerminalTokenRefusesApiKeyAuth(t *testing.T) {
	h := NewApiKeyHandler(&fakeApiKeys{}, nil)
	req := asUser(httptest.NewRequest(http.MethodPost, "/v1/users/me/terminal-token", nil), "u1")
	req.Header.Set("X-Api-Key", "some-key")
	rec := httptest.NewRecorder()
	h.TerminalToken(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), CodeSessionRequired) {
		t.Errorf("status %d body %s; want 403 %s", rec.Code, rec.Body.String(), CodeSessionRequired)
	}
}

// From a session it mints a web-cli-* key and returns its id (to revoke on
// close), the plaintext token and the 2h lifetime.
func TestTerminalTokenMintsShortLivedKey(t *testing.T) {
	keys := &fakeApiKeys{}
	h := NewApiKeyHandler(keys, nil)
	req := asUser(httptest.NewRequest(http.MethodPost, "/v1/users/me/terminal-token", nil), "u1")
	rec := httptest.NewRecorder()
	h.TerminalToken(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d body %s; want 201", rec.Code, rec.Body.String())
	}
	var out terminalTokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.ID == "" || out.Token == "" {
		t.Errorf("want a key id and token, got %+v", out)
	}
	if out.ExpiresIn != int((2 * time.Hour).Seconds()) {
		t.Errorf("expiresIn = %d; want %d", out.ExpiresIn, int((2 * time.Hour).Seconds()))
	}
	if len(keys.keys) != 1 || !models.IsWebCLIKey(keys.keys[0].Description) {
		t.Errorf("want one web-cli-* key minted, got %+v", keys.keys)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q; want no-store", rec.Header().Get("Cache-Control"))
	}
}

// fakeApiKeys is an in-memory API-key store for the API-key endpoints.
type fakeApiKeys struct {
	keys []models.ApiKey
}

func (f *fakeApiKeys) ListByUser(_ context.Context, userID string) ([]models.ApiKey, error) {
	out := []models.ApiKey{}
	for _, k := range f.keys {
		if k.UserID == userID {
			out = append(out, k)
		}
	}
	return out, nil
}

func (f *fakeApiKeys) Create(_ context.Context, userID, description string, expiresAt *time.Time) (models.ApiKey, string, error) {
	k := models.ApiKey{ID: "new", UserID: userID, Description: description, ExpiresAt: expiresAt}
	f.keys = append(f.keys, k)
	return k, "token", nil
}

func (f *fakeApiKeys) CreateWebCLIKey(_ context.Context, userID string, ttl time.Duration) (models.ApiKey, string, error) {
	expiresAt := time.Now().Add(ttl)
	k := models.ApiKey{ID: "web-cli", UserID: userID, Description: models.WebCLIKeyPrefix + "abc123", ExpiresAt: &expiresAt}
	f.keys = append(f.keys, k)
	return k, "web-cli-token", nil
}

func (f *fakeApiKeys) Delete(_ context.Context, userID, id string) error {
	for i, k := range f.keys {
		if k.ID == id && k.UserID == userID {
			f.keys = append(f.keys[:i], f.keys[i+1:]...)
			return nil
		}
	}
	return store.ErrNotFound
}

func (f *fakeApiKeys) PurgeExpiredByPrefix(context.Context, string, string) (int64, error) {
	return 0, nil
}

func asUser(r *http.Request, userID string) *http.Request {
	return r.WithContext(middleware.WithUserID(r.Context(), userID))
}

// The assistant's tool keys are listed like any other key (transparency).
func TestApiKeyListShowsToolKeys(t *testing.T) {
	expires := time.Now().Add(2 * time.Hour)
	keys := &fakeApiKeys{keys: []models.ApiKey{
		{ID: "1", UserID: "user-1", Description: "CI deploy"},
		{ID: "2", UserID: "user-1", Description: "ai-agent-x7k2p9", ExpiresAt: &expires},
	}}
	h := NewApiKeyHandler(keys, nil)

	rec := httptest.NewRecorder()
	h.List(rec, asUser(httptest.NewRequest(http.MethodGet, "/v1/apikeys", nil), "user-1"))

	var got []models.ApiKey
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Description != "ai-agent-x7k2p9" || got[1].ExpiresAt == nil {
		t.Errorf("listing = %+v; want both keys, the tool key with its expiration", got)
	}
}

// The user revokes a tool key through the normal delete endpoint, even while the
// assistant is still answering; the agent's deferred delete then finds it gone.
func TestUserCanRevokeToolKeyMidPrompt(t *testing.T) {
	keys := &fakeApiKeys{}
	h := (&AIHandler{}).WithToolKeys(keys, time.Hour)
	userKeys := NewApiKeyHandler(keys, nil)

	h.withToolKey(context.Background(), "user-1", func(apiKey string) {
		if len(keys.keys) != 1 || !models.IsAIToolKey(keys.keys[0].Description) {
			t.Fatalf("keys = %+v; want the minted tool key", keys.keys)
		}
		routeCtx := chi.NewRouteContext()
		routeCtx.URLParams.Add("id", keys.keys[0].ID)
		req := httptest.NewRequest(http.MethodDelete, "/v1/apikeys/"+keys.keys[0].ID, nil)
		req = asUser(req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx)), "user-1")
		rec := httptest.NewRecorder()
		userKeys.Delete(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("delete status %d body %s; want 200", rec.Code, rec.Body.String())
		}
	})

	if len(keys.keys) != 0 {
		t.Errorf("keys = %+v; want none left", keys.keys)
	}
}

// A deferred delete of a key the user already revoked is not an error.
func TestWithToolKeyToleratesAlreadyDeletedKey(t *testing.T) {
	keys := &fakeToolKeys{deleteErr: store.ErrNotFound}
	h := (&AIHandler{}).WithToolKeys(keys, time.Hour)

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo})))
	defer slog.SetDefault(prev)

	h.withToolKey(context.Background(), "user-1", func(string) {})

	if keys.deletedID != "key-1" {
		t.Errorf("deleted %q; want a delete attempted", keys.deletedID)
	}
	if strings.Contains(logs.String(), "tool key") && strings.Contains(logs.String(), "delete") {
		t.Errorf("already-deleted key logged above DEBUG: %s", logs.String())
	}
}

// A 401 while the tool sent its key means the key was revoked mid-prompt: the
// model is told to stop and tell the user, not to retry.
func TestToolCwclockAPIRevokedKeyNote(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer api.Close()

	h := &AIHandler{apiBaseURL: api.URL}
	chat := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)
	result := h.toolCwclockAPI(chat, "revoked-token", http.MethodGet, "/v1/organizations", nil)

	if !strings.Contains(result, `"revoked":true`) || !strings.Contains(result, "revoked") ||
		!strings.Contains(result, "do not retry") || !strings.Contains(result, "tell the user") {
		t.Errorf("result = %s; want the revoked-key note", result)
	}
}
