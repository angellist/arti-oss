//go:build integration

package pgstore

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The catalog sort drops NULLS LAST for these columns, which only preserves
// the order while the schema keeps them NOT NULL.
func TestNotNullSortColumns_MatchSchema(t *testing.T) {
	url := os.Getenv("ARTI_TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable"
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	sortable := map[string]bool{}
	for _, col := range sortableColumns {
		sortable[col] = true
	}
	for col := range notNullSortColumns {
		if !sortable[col] {
			t.Errorf("%s is not a sortableColumns value", col)
		}
		var nullable string
		if err := pool.QueryRow(ctx,
			`SELECT is_nullable FROM information_schema.columns WHERE table_name = 'artifacts' AND column_name = $1`,
			col).Scan(&nullable); err != nil {
			t.Fatalf("%s: %v", col, err)
		}
		if nullable != "NO" {
			t.Errorf("%s is nullable; it cannot sort without NULLS LAST", col)
		}
	}
}
