//go:build integration

package artifacts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/rbac"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func TestVersionsPaginationMatchesAccessLoop(t *testing.T) {
	ctx := context.Background()
	api := newDenialAPI(t)
	pool := newPool(t)
	st := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{})
	slug := uniqueSlug("versions-page")
	group := uniqueSlug("versions-readers")
	reader := "versions-reader@example.com"
	owner := "versions-owner@example.com"
	admin := "versions-admin@example.com"
	if _, err := st.CreateGroup(ctx, group, "Readers", []string{reader}, owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.DeleteGroup(ctx, group) })
	if err := st.AssignRole(ctx, rbac.PrincipalUser, admin, rbac.RoleAdmin, owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.UnassignRole(ctx, rbac.PrincipalUser, admin, rbac.RoleAdmin) })
	grants := [][]string{
		{"*"}, {"denied@example.net"}, {"group:" + group}, {"versions-?eader@*.com"},
		{"denied@example.net"}, {"denied@example.net"}, {strings.ToUpper(reader)}, {"*"}, {"*"},
	}
	for i, access := range grants {
		row, err := st.Put(ctx, pgstore.PutInput{
			NamedSlug: &slug, ArtifactType: pgstore.TypeText, Title: fmt.Sprintf("v%d", i+1),
			ContentType: "text/plain", Content: []byte("private body"), Creator: owner,
			AllowedAccess: access, Metadata: json.RawMessage(`{"source":"test"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		if i == 7 {
			if _, err := st.ArchiveByID(ctx, pgstore.UUIDFromPG(row.ArtifactID)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, access := range grants {
		if _, err := pool.Exec(ctx, `UPDATE artifacts SET allowed_access = $3, allowed_write = NULL WHERE named_slug = $1 AND version = $2`, slug, i+1, access); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE artifacts SET creator = $2 WHERE named_slug = $1 AND version = 6`, slug, strings.ToUpper(reader)); err != nil {
		t.Fatal(err)
	}
	for _, caller := range []string{reader, owner, admin, "stranger@example.net"} {
		t.Run(caller, func(t *testing.T) {
			baseline, err := api.svc.Versions(ctx, slug, caller)
			if err != nil {
				t.Fatal(err)
			}
			if caller == reader {
				var versions []int32
				for _, row := range baseline {
					versions = append(versions, *row.Version)
				}
				if !reflect.DeepEqual(versions, []int32{9, 7, 6, 4, 3, 1}) {
					t.Fatalf("fixture versions = %v", versions)
				}
			}
			if caller == admin && len(baseline) != 8 {
				t.Fatalf("admin should see eight live versions, got %d", len(baseline))
			}
			path := "/api/artifacts/by-slug/" + slug + "/versions"
			full := api.get(path, denialSession(caller))
			want, _ := json.Marshal(artifacts.VersionsResponse{Versions: baseline})
			if full.Code != http.StatusOK || strings.TrimSpace(full.Body.String()) != string(want) {
				t.Fatalf("omitted limit changed: %d %s, want %s", full.Code, full.Body.String(), want)
			}
			for _, limit := range []int{1, 2, 3, 500} {
				got := []artifacts.ArtifactInfo{}
				pagePath := fmt.Sprintf("%s?limit=%d", path, limit)
				for n := 0; ; n++ {
					if n > len(baseline) {
						t.Fatal("cursor did not advance")
					}
					rec := api.get(pagePath, denialSession(caller))
					var page artifacts.VersionsResponse
					if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil {
						t.Fatalf("page: %d %s", rec.Code, rec.Body.String())
					}
					if len(page.Versions) != min(limit, len(baseline)-len(got)) {
						t.Fatalf("short page: %+v", page)
					}
					for _, row := range page.Versions {
						if row.DeletedAt != nil || *row.Version == 8 {
							t.Fatal("archived version returned")
						}
					}
					got = append(got, page.Versions...)
					if page.NextBeforeVersion == nil {
						break
					}
					if len(page.Versions) == 0 || *page.NextBeforeVersion != *page.Versions[len(page.Versions)-1].Version {
						t.Fatalf("incorrect cursor: %+v", page)
					}
					pagePath = fmt.Sprintf("%s?limit=%d&before_version=%d", path, limit, *page.NextBeforeVersion)
				}
				gotJSON, _ := json.Marshal(got)
				baselineJSON, _ := json.Marshal(baseline)
				if !bytes.Equal(gotJSON, baselineJSON) {
					t.Fatalf("limit %d: paginated rows differ from checkAccess loop\ngot %s\nwant %s", limit, gotJSON, baselineJSON)
				}
			}
			for _, query := range []string{"?limit=2&before_version=1", "?limit=2&before_version=0", "?limit=2&before_version=-1"} {
				rec := api.get(path+query, denialSession(caller))
				if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"versions":[]}` {
					t.Fatalf("end of list: %d %s", rec.Code, rec.Body.String())
				}
			}
			rec := api.get(path+"?before_version=4", denialSession(caller))
			var filtered []artifacts.ArtifactInfo
			for _, row := range baseline {
				if *row.Version < 4 {
					filtered = append(filtered, row)
				}
			}
			if filtered == nil {
				filtered = []artifacts.ArtifactInfo{}
			}
			want, _ = json.Marshal(artifacts.VersionsResponse{Versions: filtered})
			if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != string(want) {
				t.Fatalf("cursor without limit: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
	rows, err := st.VersionsPage(ctx, slug, "", nil, 2, nil)
	if err != nil || len(rows) != 3 {
		t.Fatalf("lookahead: %d rows, %v", len(rows), err)
	}
	for _, row := range rows {
		if row.InlineContent != nil || row.BlobRef != nil {
			t.Fatal("page loaded content columns")
		}
	}
	if err := st.AddBlock(ctx, slug, "test", admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = st.RemoveBlock(ctx, slug) })
	for _, caller := range []string{owner, admin, reader} {
		rec := api.get("/api/artifacts/by-slug/"+slug+"/versions?limit=2", denialSession(caller))
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"versions":[]}` {
			t.Fatalf("blocked: %d %s", rec.Code, rec.Body.String())
		}
	}
}

func TestVersionsPaginationInvalidAndEmpty(t *testing.T) {
	api := newDenialAPI(t)
	path := "/api/artifacts/by-slug/" + uniqueSlug("versions-missing") + "/versions"
	for _, query := range []string{
		"limit=0", "limit=-1", "limit=501", "limit=", "limit=x", "limit=1.5", "limit=9999999999999999999999",
		"limit=2&before_version=x", "limit=2&before_version=", "limit=2&before_version=1.5",
		"limit=2&before_version=2147483648", "before_version=x",
	} {
		rec := api.get(path+"?"+query, denialSession(denialOwner))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", query, rec.Code, rec.Body.String())
		}
	}
	for _, query := range []string{"", "?limit=1", "?limit=500"} {
		rec := api.get(path+query, denialSession(denialOwner))
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"versions":[]}` {
			t.Errorf("%s: %d %s", query, rec.Code, rec.Body.String())
		}
	}
}

func TestVersionsOmittedLimitLogging(t *testing.T) {
	api := newDenialAPI(t)
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	path := "/api/artifacts/by-slug/" + uniqueSlug("versions-log") + "/versions"
	api.get(path, denialSession(denialOwner))
	api.get(path+"?limit=2", denialSession(denialOwner))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected one log, got %s", buf.String())
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &fields); err != nil {
		t.Fatal(err)
	}
	if fields["p"] != "/api/artifacts/by-slug/{slug}/versions" || fields["email"] != denialOwner || fields["m"] != "GET" {
		t.Fatalf("missing access-log identity/route: %v", fields)
	}
}

func TestVersionsPaginationLookupFailure(t *testing.T) {
	api := newDenialAPI(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/artifacts/by-slug/missing/versions?limit=2", nil)
	req = req.WithContext(auth.WithTestClaims(ctx, denialSession(denialOwner)))
	rec := httptest.NewRecorder()
	api.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("lookup failure: %d %s", rec.Code, rec.Body.String())
	}
}

func TestVersionsPaginationGlobEquivalence(t *testing.T) {
	ctx := context.Background()
	api := newDenialAPI(t)
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	for _, tc := range []struct {
		pattern string
		caller  string
		allowed bool
	}{
		{`literal\*@example.com`, `literal\reader@example.com`, true},
		{`literal\*@example.com`, `literal%@example.com`, false},
		{`literal_*@example.com`, `literal_reader@example.com`, true},
		{`literal_*@example.com`, `literalXreader@example.com`, false},
		{`literal%*@example.com`, `literal%reader@example.com`, true},
		{`literal%*@example.com`, `literalreader@example.com`, false},
	} {
		t.Run(tc.caller+tc.pattern, func(t *testing.T) {
			slug := uniqueSlug("versions-glob")
			if _, err := st.Put(ctx, pgstore.PutInput{
				NamedSlug: &slug, ArtifactType: pgstore.TypeText, Title: "Glob",
				ContentType: "text/plain", Content: []byte("body"), Creator: "glob-owner@example.net",
				AllowedAccess: []string{tc.pattern},
			}); err != nil {
				t.Fatal(err)
			}
			baseline, err := api.svc.Versions(ctx, slug, tc.caller)
			if err != nil || (len(baseline) == 1) != tc.allowed {
				t.Fatalf("baseline: %d rows, %v", len(baseline), err)
			}
			page, err := api.svc.VersionsPage(ctx, slug, tc.caller, 1, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(page.Versions)
			want, _ := json.Marshal(baseline)
			if !bytes.Equal(got, want) {
				t.Fatalf("SQL/glob mismatch: got %s, want %s", got, want)
			}
		})
	}
}
