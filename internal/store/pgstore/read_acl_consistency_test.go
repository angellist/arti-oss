//go:build integration

package pgstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func TestReadACLConsistentAcrossSQLSurfaces(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	st := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{})
	for _, tc := range []struct {
		name    string
		creator string
		caller  string
		access  []string
		visible bool
	}{
		{"mixed-case creator", "Probe.Owner@example.com", "probe.owner@example.com", []string{"denied@example.net"}, true},
		{"unrelated caller", "Probe.Owner@example.com", "probe.stranger@example.com", []string{"denied@example.net"}, false},
		{"literal backslash", "acl-owner@example.net", `probe\reader@example.com`, []string{`probe\*@example.com`}, true},
		{"backslash cannot grant percent", "acl-owner@example.net", "probe%@example.com", []string{`probe\*@example.com`}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slug := unique("acl-probe")
			label := unique("acl-probe-label")
			row, err := st.Put(ctx, pgstore.PutInput{
				NamedSlug: &slug, ArtifactType: pgstore.TypeText, Title: "Read access",
				ContentType: "text/plain", Content: []byte("body"), Creator: tc.creator,
				AllowedAccess: tc.access, Labels: []string{label}, Scopes: []string{"test:" + label},
			})
			if err != nil {
				t.Fatal(err)
			}
			id := pgstore.UUIDFromPG(row.ArtifactID)
			if _, err := pool.Exec(ctx, `UPDATE artifacts SET creator = $2 WHERE artifact_id = $1`, id, tc.creator); err != nil {
				t.Fatal(err)
			}
			wantCount := 0
			if tc.visible {
				wantCount = 1
			}
			t.Run("list", func(t *testing.T) {
				list, err := st.List(ctx, pgstore.ListInput{Slug: &slug, CallerEmail: tc.caller, Limit: 10, LatestPerSlug: true})
				if err != nil || len(list.Rows) != wantCount || list.Total != int64(wantCount) {
					t.Fatalf("list: %+v, %v, want %d rows", list, err, wantCount)
				}
			})
			t.Run("get-latest", func(t *testing.T) {
				latest, err := st.GetLatestBySlugForCaller(ctx, slug, tc.caller)
				if tc.visible {
					if err != nil || pgstore.UUIDFromPG(latest.ArtifactID) != id || latest.Creator != tc.creator {
						t.Fatalf("get-latest: %+v, %v", latest, err)
					}
				} else if !errors.Is(err, pgstore.ErrNotFound) {
					t.Fatalf("get-latest error: %v, want not found", err)
				}
			})
			t.Run("aggregates", func(t *testing.T) {
				agg, err := st.Aggregates(ctx, pgstore.AggregatesInput{CallerEmail: tc.caller, Limit: 100})
				if err != nil {
					t.Fatal(err)
				}
				count := int64(0)
				for _, value := range agg.Labels {
					if value.Label == label {
						count = value.Count
					}
				}
				if count != int64(wantCount) {
					t.Fatalf("aggregate count: %d, want %d", count, wantCount)
				}
			})
			t.Run("browse-aggregates", func(t *testing.T) {
				agg, err := st.BrowseAggregates(ctx, pgstore.BrowseAggregatesInput{Facet: "label", CallerEmail: tc.caller, Limit: 500})
				if err != nil {
					t.Fatal(err)
				}
				count := int64(0)
				for _, value := range agg.Values {
					if value.Value == label {
						count = value.Count
					}
				}
				if count != int64(wantCount) {
					t.Fatalf("browse aggregate count: %d, want %d", count, wantCount)
				}
			})
			t.Run("versions", func(t *testing.T) {
				rows, err := st.VersionsPage(ctx, slug, tc.caller, nil, 1, nil)
				if err != nil || len(rows) != wantCount {
					t.Fatalf("versions: %d rows, %v, want %d", len(rows), err, wantCount)
				}
			})
		})
	}
}
