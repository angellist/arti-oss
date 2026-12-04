//go:build integration

package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/mcp"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

type metadataTraceKey struct{}

type metadataQueries struct {
	total, owner, idp int
}

type metadataQueryTracer struct{}

func (metadataQueryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if queries, ok := ctx.Value(metadataTraceKey{}).(*metadataQueries); ok {
		queries.total++
		switch {
		case strings.HasPrefix(data.SQL, "SELECT owner_email FROM artifact_owners"):
			queries.owner++
		case strings.Contains(data.SQL, "SELECT groups FROM user_idp_groups"):
			queries.idp++
		}
	}
	return ctx
}

func (metadataQueryTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type metadataRoute struct {
	name, method, path, payload string
	handler                     http.Handler
}

func (r metadataRoute) request(caller string, queries *metadataQueries) *httptest.ResponseRecorder {
	req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.payload))
	req = req.WithContext(context.WithValue(auth.WithIdentity(req.Context(), caller), metadataTraceKey{}, queries))
	rec := httptest.NewRecorder()
	r.handler.ServeHTTP(rec, req)
	return rec
}

func (r metadataRoute) info(t testing.TB, rec *httptest.ResponseRecorder) artifacts.ArtifactInfo {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.Bytes()
	if r.method == http.MethodPost {
		var reply struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		if err := json.Unmarshal(body, &reply); err != nil || reply.Result.IsError || len(reply.Result.Content) != 1 {
			t.Fatalf("unexpected MCP response: %s", body)
		}
		body = []byte(reply.Result.Content[0].Text)
	}
	var info artifacts.ArtifactInfo
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatal(err)
	}
	return info
}

func newMetadataRoutes(t testing.TB, warmAuthz bool) (routes []metadataRoute, owner, reader string, store *pgstore.Store) {
	t.Helper()
	url := os.Getenv("ARTI_TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5436/arti_test?sslmode=disable"
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Tracer = metadataQueryTracer{}
	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	st := pgstore.New(pool, blob.NewInMemory(), pgstore.Config{IdPGroupsMaxAge: time.Hour})
	if warmAuthz {
		t.Cleanup(st.StartInvalidationBus(ctx))
		deadline := time.Now().Add(5 * time.Second)
		for !st.InvalidationBusHealthy() {
			if time.Now().After(deadline) {
				t.Fatal("invalidation listener did not become healthy")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	svc.SetShareConfig(artifacts.ShareConfig{Enabled: true})
	slug := uniqueSlug("metadata-lookups")
	owner, reader = "owner-"+slug+"@example.com", "reader-"+slug+"@example.com"
	if err := st.UpsertIdPGroups(ctx, reader, []string{"metadata-readers"}); err != nil {
		t.Fatal(err)
	}
	info, err := svc.Create(ctx, artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Metadata lookups", ContentType: "text/markdown", Content: "test",
		AllowedAccess: &[]string{pgstore.IdPToken("metadata-readers")}, AllowedWrite: &[]string{},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	artifacts.Mount(router, svc)
	mcpHandler := mcp.NewServer(svc, nil).Handler()
	return []metadataRoute{
		{name: "HTTP_ID", method: http.MethodGet, path: "/api/artifacts/" + info.ArtifactID + "/meta", handler: router},
		{name: "HTTP_Slug", method: http.MethodGet, path: "/api/artifacts/by-slug/" + slug, handler: router},
		{name: "HTTP_PinnedSlug", method: http.MethodGet, path: "/api/artifacts/by-slug/" + slug + "?version=1", handler: router},
		{name: "MCP_Slug", method: http.MethodPost, path: "/mcp", handler: mcpHandler,
			payload: `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_artifact","arguments":{"ident":"` + slug + `"}}}`},
	}, owner, reader, st
}

func TestMetadataAuthorityLookups(t *testing.T) {
	routes, owner, reader, st := newMetadataRoutes(t, false)
	admin := uniqueSlug("metadata-admin") + "@example.com"
	if err := st.EnsureAdminAssignments(context.Background(), []string{admin}); err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		t.Run(route.name, func(t *testing.T) {
			for _, caller := range []string{owner, reader, admin} {
				var queries metadataQueries
				info := route.info(t, route.request(caller, &queries))
				if info.Owner == nil || *info.Owner != owner {
					t.Fatalf("owner = %v, want %q", info.Owner, owner)
				}
				for name, flag := range map[string]*bool{
					"can_write": info.CanWrite, "can_archive": info.CanArchive,
					"can_manage_comments": info.CanManageComments,
					"can_edit_metadata":   info.CanEditMetadata, "can_share": info.CanShare,
				} {
					if want := caller != reader; flag == nil || *flag != want {
						t.Errorf("%s for %s = %v, want %t", name, caller, flag, want)
					}
				}
				if queries.owner != 1 || queries.idp != 1 {
					t.Errorf("owner/idp queries = %d/%d, want 1/1", queries.owner, queries.idp)
				}
			}
		})
	}
}

func BenchmarkMetadataAuthorityLookups(b *testing.B) {
	routes, owner, _, _ := newMetadataRoutes(b, true)
	for _, route := range routes {
		b.Run(route.name, func(b *testing.B) {
			var queries metadataQueries
			if info := route.info(b, route.request(owner, &queries)); info.CanShare == nil || !*info.CanShare {
				b.Fatal("expected the owner to be able to share")
			}
			queries = metadataQueries{}
			for b.Loop() {
				if rec := route.request(owner, &queries); rec.Code != http.StatusOK {
					b.Fatalf("metadata request failed: %s", rec.Body.String())
				}
			}
			b.ReportMetric(float64(queries.total)/float64(b.N), "queries/op")
			b.ReportMetric(float64(queries.owner)/float64(b.N), "owner-queries/op")
			b.ReportMetric(float64(queries.idp)/float64(b.N), "idp-queries/op")
		})
	}
}
