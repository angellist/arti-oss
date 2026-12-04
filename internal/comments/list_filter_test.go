//go:build integration

package comments

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func listFixture(t testing.TB, resolved, open int) (*Service, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	url := os.Getenv("ARTI_TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable"
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	art := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{})
	row, err := art.Put(ctx, pgstore.PutInput{ArtifactType: pgstore.TypeText, Title: "list fixture", ContentType: "text/plain", Content: []byte("document"), Creator: "owner@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := pool.Exec(ctx, "DELETE FROM artifacts WHERE artifact_id = $1", row.ArtifactID)
		if err != nil {
			t.Error(err)
		}
	})
	_, err = pool.Exec(ctx, `INSERT INTO comment_threads (thread_id, artifact_id, created_by, status, created_at)
	SELECT gen_random_uuid(), $1, 'owner@example.com', CASE WHEN n <= $2 THEN 'resolved' ELSE 'open' END,
	'2026-01-01'::timestamptz + n * interval '1 second'
	FROM generate_series(1, $2::int + $3::int) n`, row.ArtifactID, resolved, open)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO comments (comment_id, thread_id, author, body, created_at, deleted_at)
	SELECT gen_random_uuid(), thread_id, 'owner@example.com', repeat('body ', 100),
	created_at + n * interval '1 millisecond', CASE WHEN n = 6 THEN now() END
	FROM comment_threads CROSS JOIN generate_series(1, 6) n WHERE artifact_id = $1`, row.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(pool, art, nil), uuidFrom(row.ArtifactID)
}

func assertListFilter(t testing.TB, svc *Service, id uuid.UUID, total, open int) {
	t.Helper()
	all, err := svc.fetchThreads(context.Background(), id, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Threads) != total {
		t.Fatalf("all threads: got %d, want %d", len(all.Threads), total)
	}
	want := ListResponse{Threads: []Thread{}}
	for _, thread := range all.Threads {
		if len(thread.Comments) != 5 {
			t.Fatalf("live comments: got %d, want 5", len(thread.Comments))
		}
		if thread.Status != "resolved" {
			want.Threads = append(want.Threads, thread)
		}
	}
	got, err := svc.fetchThreads(context.Background(), id, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Threads) != open || !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered result differs from Go-filtered full result")
	}
	t.Logf("equal ordered threads and comments: all=%d unresolved=%d", total, open)
}

func TestFetchThreadsFilter(t *testing.T) {
	for _, tc := range []struct {
		name           string
		resolved, open int
	}{{"mixed", 3, 2}, {"empty", 0, 0}, {"all resolved", 3, 0}, {"all open", 0, 3}} {
		t.Run(tc.name, func(t *testing.T) {
			svc, id := listFixture(t, tc.resolved, tc.open)
			assertListFilter(t, svc, id, tc.resolved+tc.open, tc.open)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := svc.fetchThreads(ctx, id, false); err == nil {
				t.Fatal("canceled query must fail")
			}
		})
	}
}

func BenchmarkFetchThreadsExcludeResolved(b *testing.B) {
	svc, id := listFixture(b, 1000, 50)
	assertListFilter(b, svc, id, 1050, 50)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.fetchThreads(context.Background(), id, false); err != nil {
			b.Fatal(err)
		}
	}
}

type resolveAfterThreads struct {
	resolve func()
}

type threadQueryKey struct{}

func (r resolveAfterThreads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, threadQueryKey{}, strings.HasPrefix(data.SQL, "-- name: ListThreadsByArtifact"))
}

func (r resolveAfterThreads) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if ctx.Value(threadQueryKey{}) == true {
		r.resolve()
	}
}

func TestFetchThreadsResolvedBetweenQueries(t *testing.T) {
	svc, id := listFixture(t, 0, 1)
	config := svc.pool.Config()
	resolved := false
	config.ConnConfig.Tracer = resolveAfterThreads{resolve: func() {
		_, err := svc.pool.Exec(context.Background(), "UPDATE comment_threads SET status = 'resolved' WHERE artifact_id = $1", pgUUID(id))
		if err != nil {
			t.Fatal(err)
		}
		resolved = true
	}}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	svc.q = sqlc.New(pool)
	got, err := svc.fetchThreads(context.Background(), id, false)
	if err != nil {
		t.Fatal(err)
	}
	if !resolved || len(got.Threads) != 1 || got.Threads[0].Status != "open" || len(got.Threads[0].Comments) != 5 {
		t.Fatalf("thread snapshot lost comments after resolution: %+v", got)
	}
}
