package artifacts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func TestAggregatesHTTPDeadline(t *testing.T) {
	oldCache := aggCache
	t.Cleanup(func() { aggCache = oldCache })

	const path = "/api/artifacts/aggregates"
	r := chi.NewRouter()
	Mount(r, &Service{store: &pgstore.Store{}})
	for _, name := range []string{"cold load deadline", "request deadline while waiting"} {
		t.Run(name, func(t *testing.T) {
			buf := captureLogs(t)
			ctx := context.Background()
			pending := &aggregatesLoad{done: make(chan struct{})}
			if name == "cold load deadline" {
				pending.err = fmt.Errorf("query: %w", context.DeadlineExceeded)
				close(pending.done)
			} else {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, -time.Second)
				defer cancel()
			}
			aggCache = &aggregatesCache{loading: map[string]*aggregatesLoad{"": pending}}

			rr := httptest.NewRecorder()
			r.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx))

			if rr.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503; body = %s", rr.Code, rr.Body.String())
			}
			var body Error
			if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Code != "timeout" || body.Detail != "aggregates request timed out" {
				t.Errorf("response = %+v, want a timeout without internal details", body)
			}
			log := buf.String()
			for _, want := range []string{"level=WARN", "route=" + path, "context deadline exceeded"} {
				if !strings.Contains(log, want) {
					t.Errorf("log = %q, missing %q", log, want)
				}
			}
			t.Logf("status = %d, code = %s", rr.Code, body.Code)
		})
	}
}
