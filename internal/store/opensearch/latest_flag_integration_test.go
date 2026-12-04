//go:build integration

package opensearch

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

type latestFlagQueries struct {
	mu         sync.Mutex
	statements []string
}

func (q *latestFlagQueries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	q.mu.Lock()
	q.statements = append(q.statements, data.SQL)
	q.mu.Unlock()
	return ctx
}

func (*latestFlagQueries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestUpdateLatestFlags_LatestIDOnly(t *testing.T) {
	for _, mode := range []string{
		"latest", "archived-latest", "all-archived", "missing", "blocked",
		"conflict-rereads", "retry-budget", "http-error", "lookup-error", "empty-slug",
	} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			url := os.Getenv("ARTI_TEST_DATABASE_URL")
			if url == "" {
				url = "postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable"
			}
			cfg, err := pgxpool.ParseConfig(url)
			if err != nil {
				t.Fatal(err)
			}
			queries := &latestFlagQueries{}
			cfg.ConnConfig.Tracer = queries
			pool, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			st := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{})
			slug := "latest-flags-" + uuid.NewString()
			put := func() (uuid.UUID, error) {
				row, err := st.Put(ctx, pgstore.PutInput{
					ArtifactType: pgstore.TypeText, NamedSlug: &slug, Title: "Latest flags",
					ContentType: "text/plain", Content: []byte(strings.Repeat("body", 15*1024)),
					Creator: "writer@example.com",
				})
				return pgstore.UUIDFromPG(row.ArtifactID), err
			}
			var first, latest uuid.UUID
			if mode != "missing" && mode != "empty-slug" {
				first, err = put()
				if err != nil {
					t.Fatal(err)
				}
				latest, err = put()
				if err != nil {
					t.Fatal(err)
				}
			}
			wantID := latest.String()
			switch mode {
			case "archived-latest":
				_, err = st.ArchiveByID(ctx, latest)
				wantID = first.String()
			case "all-archived":
				_, err = st.ArchiveBySlug(ctx, slug)
				wantID = ""
			case "missing":
				wantID = ""
			case "blocked":
				err = st.AddBlock(ctx, slug, "test block", "admin@example.com")
				defer func() {
					if _, err := st.RemoveBlock(context.Background(), slug); err != nil {
						t.Error(err)
					}
				}()
				wantID = ""
			case "lookup-error":
				pool.Close()
			case "empty-slug":
				slug = ""
			}
			if err != nil {
				t.Fatal(err)
			}
			queries.mu.Lock()
			queries.statements = nil
			queries.mu.Unlock()
			ids := make(chan string, latestFlagAttempts)
			var replacement uuid.UUID
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Script struct {
						Params struct {
							Latest string `json:"latest"`
						} `json:"params"`
					} `json:"script"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				ids <- body.Script.Params.Latest
				if mode == "http-error" {
					http.Error(w, "failure", http.StatusInternalServerError)
					return
				}
				conflicts := 0
				if mode == "retry-budget" {
					conflicts = 1
				}
				if mode == "conflict-rereads" && len(ids) == 1 {
					var err error
					replacement, err = put()
					if err != nil {
						t.Error(err)
						http.Error(w, "put failed", http.StatusInternalServerError)
						return
					}
					conflicts = 1
				}
				_ = json.NewEncoder(w).Encode(map[string]int{"version_conflicts": conflicts})
			}))
			defer srv.Close()
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			ix := NewIndexer(New(Config{Endpoint: srv.URL}, logger), st, logger)
			ix.UpdateLatestFlags(ctx, slug)
			srv.Close()
			wantCalls := 1
			switch mode {
			case "conflict-rereads":
				wantCalls = 2
			case "retry-budget":
				wantCalls = latestFlagAttempts
			case "lookup-error", "empty-slug":
				wantCalls = 0
			}
			if len(ids) != wantCalls {
				t.Fatalf("update requests = %d, want %d", len(ids), wantCalls)
			}
			for n := 0; n < wantCalls; n++ {
				if mode == "conflict-rereads" && n == 1 {
					wantID = replacement.String()
				}
				if got := <-ids; got != wantID {
					t.Errorf("attempt %d: latest = %q, want %q", n+1, got, wantID)
				}
			}
			queries.mu.Lock()
			defer queries.mu.Unlock()
			reads := 0
			for _, statement := range queries.statements {
				if strings.HasPrefix(statement, "-- name: GetLatestArtifactIDBySlug :one") {
					reads++
					if !strings.Contains(statement, "SELECT artifact_id FROM artifacts") {
						t.Errorf("latest lookup loads more than the ID: %s", statement)
					}
				}
				if strings.HasPrefix(statement, "-- name: ListArtifactVersions :many") {
					t.Error("latest flag update loaded sibling rows")
				}
			}
			wantReads := wantCalls
			if mode == "blocked" {
				wantReads = 0
			}
			if reads != wantReads {
				t.Errorf("latest-ID reads = %d, want %d", reads, wantReads)
			}
		})
	}
}
