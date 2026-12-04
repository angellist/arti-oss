//go:build integration

package artifacts_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

type aggregateQueryTracer struct {
	counts [5]atomic.Int32
}

func (tr *aggregateQueryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	query := strings.Join(strings.Fields(data.SQL), " ")
	for i, prefix := range []string{
		"SELECT split_part(s, ':', 1) AS scope_type, COUNT(*) AS n",
		"SELECT s AS scope, COUNT(*) AS n",
		"SELECT label, COUNT(*) AS n",
		"SELECT content_type, COUNT(*) AS n",
	} {
		if strings.HasPrefix(query, prefix) {
			if i == 2 && strings.Contains(query, "lower(creator) = lower($2)") && !strings.Contains(query, "allowed_access") {
				i = 4
			}
			tr.counts[i].Add(1)
			break
		}
	}
	return ctx
}

func (*aggregateQueryTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestAggregatesConcurrentColdHTTPQueriesOnce(t *testing.T) {
	url := os.Getenv("ARTI_TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable"
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	tracer := &aggregateQueryTracer{}
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	st := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	router := chi.NewRouter()
	artifacts.Mount(router, svc)
	caller := uniqueSlug("cold-aggregates") + "@example.com"
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			<-start
			req := withAuth(httptest.NewRequest(http.MethodGet, "/api/artifacts/aggregates", nil), caller)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != http.StatusOK {
				t.Errorf("status = %d, body = %s", res.Code, res.Body.String())
			}
		})
	}
	close(start)
	wg.Wait()
	for i, name := range []string{"scope types", "scopes", "labels", "content types", "my labels"} {
		if got := tracer.counts[i].Load(); got != 1 {
			t.Errorf("%s queries = %d, want 1", name, got)
		}
	}
}
