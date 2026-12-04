//go:build integration

package pgstore

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/angellist/arti-oss/internal/store/blob"
)

func bookmarkPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable"
	}
	p, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestBookmarkCandidatesMatchArtifactFirst(t *testing.T) {
	ctx := context.Background()
	p := bookmarkPool(t, os.Getenv("ARTI_TEST_DATABASE_URL"))
	s := New(p, blob.NewInMemory(), Config{})
	key := uuid.NewString()
	email := key + "@example.com"
	insert := func(slug *string, version int, typ string, access []string, archived bool, bookmarked bool) string {
		t.Helper()
		id := uuid.NewString()
		_, err := p.Exec(ctx, `INSERT INTO artifacts
 (artifact_id,artifact_type,named_slug,version,title,content_type,inline_content,creator,allowed_access,labels,deleted_at)
 VALUES($1,$2,$3,$4,$5,'text/plain','body','owner@example.com',$6,$7,CASE WHEN $8 THEN now() END)`,
			id, typ, slug, version, fmt.Sprintf("title-%d", version), access, []string{key}, archived)
		if err != nil {
			t.Fatal(err)
		}
		if bookmarked {
			viewKey := id
			if slug != nil {
				viewKey = *slug
			}
			if err := s.SetBookmark(ctx, viewKey, email, true); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	public, denied, group := []string{"*"}, []string{}, []string{"group:readers"}
	slug := key + "-versions"
	old := insert(&slug, 1, "TEXT", public, false, true)
	latest := insert(&slug, 2, "APP", public, false, true)
	archived := insert(&slug, 3, "TEXT", public, true, true)
	archivedTie := insert(&slug, 3, "TEXT", public, true, true)
	nullVersion := insert(&slug, 99, "TEXT", public, false, true)
	if _, err := p.Exec(ctx, `UPDATE artifacts SET version=NULL WHERE artifact_id=$1`, nullVersion); err != nil {
		t.Fatal(err)
	}
	aclSlug := key + "-acl"
	aclOld := insert(&aclSlug, 1, "TEXT", public, false, true)
	deniedLatest := insert(&aclSlug, 2, "TEXT", denied, false, true)
	slugless := insert(nil, 1, "TEXT", public, false, true)
	groupID := insert(nil, 1, "TEXT", group, false, true)
	otherID := insert(nil, 1, "TEXT", public, false, false)
	if err := s.SetBookmark(ctx, otherID, "other-"+email, true); err != nil {
		t.Fatal(err)
	}
	blockedSlug := key + "-blocked"
	insert(&blockedSlug, 1, "TEXT", public, false, true)
	if _, err := p.Exec(ctx, `INSERT INTO artifact_blocks(pattern,reason,created_by) VALUES($1,'test','owner@example.com')`, blockedSlug); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = p.Exec(ctx, `DELETE FROM artifact_blocks WHERE pattern=$1`, blockedSlug)
	})
	text := "TEXT"
	for _, tc := range []struct {
		name string
		edit func(*ListInput)
		want []string
	}{
		{"reader", func(*ListInput) {}, []string{latest, slugless}},
		{"admin", func(in *ListInput) { in.CallerEmail = "" }, []string{latest, deniedLatest, slugless, groupID}},
		{"groups", func(in *ListInput) { in.CallerGroups = []string{"group:readers"} }, []string{latest, slugless, groupID}},
		{"type does not fall back", func(in *ListInput) { in.ArtifactType = &text }, []string{slugless}},
		{"include archived", func(in *ListInput) { in.IncludeArchived = true }, []string{archived, archivedTie, slugless}},
		{"all versions", func(in *ListInput) { in.LatestPerSlug = false }, []string{old, latest, nullVersion, aclOld, slugless}},
		{"archived only", func(in *ListInput) { in.OnlyArchived = true }, []string{archived, archivedTie}},
		{"all including archived", func(in *ListInput) { in.LatestPerSlug = false; in.IncludeArchived = true }, nil},
		{"no bookmarks", func(in *ListInput) { none := "none-" + email; in.BookmarkedBy = &none }, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := ListInput{BookmarkedBy: &email, CallerEmail: email, LatestPerSlug: true, Labels: []string{key}, Limit: 100, OrderBy: "title", OrderDir: "asc"}
			tc.edit(&in)
			where, args := buildWhere(in)
			block, pats, err := s.blockFilterSQL(ctx, len(args)+1)
			if err != nil {
				t.Fatal(err)
			}
			if block != "" {
				where = append(where, block)
				args = append(args, pats)
			}
			rs, err := p.Query(ctx, "SELECT artifact_id::text FROM artifacts WHERE "+strings.Join(where, " AND ")+" ORDER BY title ASC, artifact_id", args...)
			if err != nil {
				t.Fatal(err)
			}
			baseline := []string{}
			for rs.Next() {
				var id string
				if err := rs.Scan(&id); err != nil {
					t.Fatal(err)
				}
				baseline = append(baseline, id)
			}
			if err := rs.Err(); err != nil {
				t.Fatal(err)
			}
			rs.Close()
			got, err := s.List(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			ids := []string{}
			for _, row := range got.Rows {
				ids = append(ids, UUIDFromPG(row.ArtifactID).String())
			}
			if !reflect.DeepEqual(ids, baseline) || got.Total != int64(len(baseline)) {
				t.Fatalf("rows = %v, total = %d; baseline = %v", ids, got.Total, baseline)
			}
			if tc.want != nil {
				if len(ids) != len(tc.want) {
					t.Fatalf("rows = %v; want %v", ids, tc.want)
				}
				for _, want := range tc.want {
					if !strings.Contains(strings.Join(ids, ","), want) {
						t.Fatalf("missing %s from %v", want, ids)
					}
				}
			}
			in.CountOnly = true
			count, err := s.List(ctx, in)
			if err != nil || count.Total != got.Total || len(count.Rows) != 0 {
				t.Fatalf("count only = %+v, %v", count, err)
			}
		})
	}
}
