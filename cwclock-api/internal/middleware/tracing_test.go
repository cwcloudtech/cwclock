package middleware_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwclock-api/internal/metrics"
	"cwclock-api/internal/middleware"
	"cwclock-api/internal/store"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace/noop"
)

// Bots' addresses (bytes that are not UTF-8, unknown paths and methods) must
// neither break the metrics page nor add a series each.
func TestMetricsSurviveBots(t *testing.T) {
	// Nothing listens there: the gauges read from the database are left out.
	pool, err := pgxpool.New(context.Background(), "postgres://test:test@127.0.0.1:1/test?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	m, err := metrics.Setup(context.Background(), metrics.Config{}, store.NewOrgStore(pool, nil), store.NewClientStore(pool), store.NewProjectStore(pool), store.NewTimeEntryStore(pool))
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Use(middleware.Instrument(noop.NewTracerProvider().Tracer("test"), slog.New(slog.NewTextHandler(io.Discard, nil)), m.Observe, nil))
	r.Get("/items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Method(http.MethodGet, "/metrics", m.Handler)
	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	call("GET", "/%c0")
	call("GET", "/items/%c0")
	call("GET", "/wp-config.php")
	call("BREW", "/items/1")
	w := call("GET", "/metrics")
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d: %s", w.Code, body)
	}
	for _, want := range []string{`route="/items/{id}"`, `route="unmatched"`, `method="OTHER"`} {
		if !strings.Contains(body, want) {
			t.Errorf("%s is missing", want)
		}
	}
	for _, no := range []string{"wp-config", "BREW"} {
		if strings.Contains(body, no) {
			t.Errorf("%q must not be a label", no)
		}
	}
}
