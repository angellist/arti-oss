//go:build integration

package pgstore

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// summaryColumns is scanned by position into sqlc.Artifact, as SELECT * is. A
// column added, dropped or reordered in one but not the other would scan, or
// fail to scan, into the wrong fields.
func TestSummaryColumns_MatchSelectStar(t *testing.T) {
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

	names := func(sql string) []string {
		rows, err := pool.Query(ctx, sql)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for _, fd := range rows.FieldDescriptions() {
			out = append(out, fd.Name)
		}
		return out
	}
	star := names("SELECT * FROM artifacts LIMIT 0")
	summary := names("SELECT " + summaryColumns + " FROM artifacts LIMIT 0")
	if !slices.Equal(star, summary) {
		t.Errorf("summaryColumns = %v\nSELECT * = %v", summary, star)
	}
}
