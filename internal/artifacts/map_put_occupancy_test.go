//go:build integration

package artifacts_test

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

// occupancyCounter counts the per-map COUNT/SUM occupancy queries a pool runs.
type occupancyCounter struct{ n atomic.Int64 }

func (c *occupancyCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "name: CountMapEntries") {
		c.n.Add(1)
	}
	return ctx
}

func (c *occupancyCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func tracedPool(tb testing.TB) (*pgxpool.Pool, *occupancyCounter) {
	tb.Helper()
	url := os.Getenv("ARTI_TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable"
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		tb.Fatal(err)
	}
	counter := &occupancyCounter{}
	cfg.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(pool.Close)
	return pool, counter
}

// seededMap creates a map holding n one-byte entries and returns its slug.
func seededMap(tb testing.TB, svc *artifacts.Service, st *pgstore.Store, pool *pgxpool.Pool, n int) string {
	tb.Helper()
	ctx := context.Background()
	slug := unique("mapbench")
	out, _, err := svc.MapPut(ctx, slug, artifacts.MapPutRequest{
		Title:   "bench",
		Entries: []artifacts.MapPutEntry{{Key: "k:000000", Value: jsonVal(`1`)}},
	}, "alice@example.com")
	if err != nil {
		tb.Fatal(err)
	}
	art, err := st.GetLatestBySlugAnyState(ctx, &slug)
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO artifact_map_entry (map_id, key, value, size_bytes, updated_by)
		SELECT $1, 'k:' || lpad(g::text, 6, '0'), '1'::jsonb, 1, 'alice@example.com'
		FROM generate_series(1, $2::int) g`, art.MapID, n-int(out.Stats.Keys)); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM artifact_map_entry WHERE map_id = $1`, art.MapID)
	})
	return slug
}

// BenchmarkMapPut measures one single-key overwrite through the service, the
// path the HTTP routes and the MCP map_put tool share. Overwriting keeps the
// map at its seeded size for every iteration.
func BenchmarkMapPut(b *testing.B) {
	for _, size := range []struct {
		name string
		n    int
	}{{"keys=10", 10}, {"keys=10000", pgstore.MapMaxKeysPerSlug}} {
		b.Run(size.name, func(b *testing.B) {
			pool, counter := tracedPool(b)
			st := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{})
			svc := artifacts.NewService(st, "http://localhost", nil, nil)
			svc.SetMapEnabled(true)
			slug := seededMap(b, svc, st, pool, size.n)
			req := artifacts.MapPutRequest{Entries: []artifacts.MapPutEntry{{Key: "k:000001", Value: jsonVal(`2`)}}}
			ctx := context.Background()

			counter.n.Store(0)
			b.ResetTimer()
			for b.Loop() {
				if _, _, err := svc.MapPut(ctx, slug, req, "alice@example.com"); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(counter.n.Load())/float64(b.N), "counts/op")
		})
	}
}

// A write measures the map's occupancy once, under the slug lock, and the
// stats it returns are that measurement: identical to a fresh read after the
// commit, for an upsert, a lost guard and a refused batch alike.
func TestMapPut_MeasuresOccupancyOnce(t *testing.T) {
	pool, counter := tracedPool(t)
	st := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	svc.SetMapEnabled(true)
	ctx := context.Background()
	slug := seededMap(t, svc, st, pool, pgstore.MapMaxKeysPerSlug-1)
	art, err := st.GetLatestBySlugAnyState(ctx, &slug)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name         string
		entries      []artifacts.MapPutEntry
		wantConflict bool
		wantErr      string
	}{
		{"new key lands on the cap", []artifacts.MapPutEntry{{Key: "fill", Value: jsonVal(`"abc"`)}}, false, ""},
		{"overwrite at the cap", []artifacts.MapPutEntry{{Key: "k:000001", Value: jsonVal(`"longer"`)}}, false, ""},
		{"lost guard", []artifacts.MapPutEntry{{Key: "k:000002", Value: jsonVal(`1`), IfAbsent: true}}, true, ""},
		{"key over the cap", []artifacts.MapPutEntry{{Key: "one-too-many", Value: jsonVal(`1`)}}, false, "keys per map"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			counter.n.Store(0)
			out, anyConflict, err := svc.MapPut(ctx, slug, artifacts.MapPutRequest{Entries: tc.entries}, "alice@example.com")
			if got := counter.n.Load(); got != 1 {
				t.Fatalf("occupancy measured %d times, want 1", got)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want an error naming %q, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if anyConflict != tc.wantConflict || out.Results[0].Conflict != tc.wantConflict {
				t.Fatalf("conflict = %v (result %+v), want %v", anyConflict, out.Results[0], tc.wantConflict)
			}
			fresh, err := st.MapStats(ctx, art.MapID)
			if err != nil {
				t.Fatal(err)
			}
			if out.Stats.Keys != fresh.Keys || out.Stats.Bytes != fresh.Bytes {
				t.Fatalf("returned stats %+v, committed map holds %+v", out.Stats, fresh)
			}
			if out.Stats.MaxKeys != pgstore.MapMaxKeysPerSlug || out.Stats.MaxBytes != pgstore.MapMaxBytesPerSlug {
				t.Fatalf("stats lost their limits: %+v", out.Stats)
			}
		})
	}
}
