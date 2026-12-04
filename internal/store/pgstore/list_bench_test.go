//go:build integration

package pgstore_test

import (
	"context"
	"math"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

// countingConn tallies the bytes Postgres sends back, so a benchmark can
// report what a query costs on the wire as well as in Go allocations.
type countingConn struct {
	net.Conn
	read *atomic.Int64
}

func (c countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func newCountingPool(b *testing.B, read *atomic.Int64) *pgxpool.Pool {
	b.Helper()
	url := mustEnv(b, "ARTI_TEST_DATABASE_URL",
		"postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable")
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		b.Fatal(err)
	}
	var d net.Dialer
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return countingConn{Conn: c, read: read}, nil
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	return pool
}

// BenchmarkCatalogPage measures one catalog page (List) and one search
// hydration (GetByIDs) over inline TEXT artifacts whose bodies are spread
// log-uniformly between 256 B and the 64 KiB inline cap.
//
//	go test -tags integration -run '^$' -bench CatalogPage -benchmem ./internal/store/pgstore/
func BenchmarkCatalogPage(b *testing.B) {
	const seeded = 1000
	ctx := context.Background()
	var read atomic.Int64
	st := pgstore.New(newCountingPool(b, &read), blob.NewInMemory(), pgstore.Config{})

	creator := unique("bench") + "@example.com"
	rng := rand.New(rand.NewPCG(1, 2))
	words := strings.Fields("the quick brown fox jumps over a lazy dog while seven artifacts render in the catalog grid")
	ids := make([]uuid.UUID, 0, seeded)
	for i := range seeded {
		size := int(math.Exp(math.Log(256) + rng.Float64()*(math.Log(64<<10)-math.Log(256))))
		var body strings.Builder
		for body.Len() < size {
			body.WriteString(words[rng.IntN(len(words))])
			body.WriteByte(' ')
		}
		row, err := st.Put(ctx, pgstore.PutInput{
			ArtifactType: pgstore.TypeText,
			Title:        unique("bench-" + string(rune('a'+i%26))),
			ContentType:  "text/markdown",
			Content:      []byte(body.String()[:size]),
			Creator:      creator,
		})
		if err != nil {
			b.Fatal(err)
		}
		ids = append(ids, pgstore.UUIDFromPG(row.ArtifactID))
	}

	report := func(b *testing.B, start int64) {
		b.ReportMetric(float64(read.Load()-start)/float64(b.N), "wire-B/op")
	}
	for _, limit := range []int32{50, 200} {
		b.Run("List/limit="+strconv.Itoa(int(limit)), func(b *testing.B) {
			in := pgstore.ListInput{Creator: &creator, Limit: limit}
			start := read.Load()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				res, err := st.List(ctx, in)
				if err != nil || len(res.Rows) != int(limit) {
					b.Fatalf("list: %d rows, err=%v", len(res.Rows), err)
				}
			}
			report(b, start)
		})
		b.Run("GetByIDs/n="+strconv.Itoa(int(limit)), func(b *testing.B) {
			page := ids[:limit]
			start := read.Load()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				rows, err := st.GetByIDs(ctx, page)
				if err != nil || len(rows) != int(limit) {
					b.Fatalf("get by ids: %d rows, err=%v", len(rows), err)
				}
			}
			report(b, start)
		})
	}
}
