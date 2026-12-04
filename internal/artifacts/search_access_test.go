//go:build integration

package artifacts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/opensearch"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

// An `access:` token must stay on the Postgres path even when free text is
// present: the OpenSearch index has no creator-or-ACL-membership field for
// it, so routing there would silently drop the filter and answer with other
// people's documents. The fake OpenSearch below always errors (so the
// service falls back to Postgres either way); the hit count is what proves
// the access query never went there.
func TestSearch_AccessTokenStaysOnPostgres(t *testing.T) {
	ctx := context.Background()
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})

	var osHits atomic.Int64
	osSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		osHits.Add(1)
		http.Error(w, "no index", http.StatusInternalServerError)
	}))
	defer osSrv.Close()
	osClient := opensearch.New(opensearch.Config{Endpoint: osSrv.URL, Username: "u", Password: "p"}, nil)
	if osClient == nil {
		t.Fatal("opensearch client must be enabled for this test")
	}

	svc := artifacts.NewService(st, "http://localhost", osClient, nil)
	r := chi.NewRouter()
	artifacts.Mount(r, svc)

	label := uniqueSlug("accsearch")
	put := func(title, creator string) {
		if _, err := st.Put(ctx, pgstore.PutInput{
			ArtifactType: pgstore.TypeText, Title: title, ContentType: "text/plain",
			Content: []byte("x"), Creator: creator, Labels: []string{label},
			AllowedAccess: []string{"*"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	put("memo from jenna", "jenna@example.com")
	put("memo from bob", "bob@example.com")

	get := func(q string) artifacts.ListResponse {
		t.Helper()
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, withAuth(httptest.NewRequest(http.MethodGet, "/api/artifacts/search?q="+url.QueryEscape(q), nil), "alice@example.com"))
		if rr.Code != http.StatusOK {
			t.Fatalf("search %q: status %d, body %s", q, rr.Code, rr.Body.String())
		}
		var out artifacts.ListResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// Control: a plain free-text search does consult OpenSearch (and falls
	// back to Postgres on its error), returning both memo rows.
	if got := get("memo label:" + label); got.Total != 2 {
		t.Fatalf("control search: total=%d, want 2", got.Total)
	}
	if osHits.Load() == 0 {
		t.Fatal("control search must hit OpenSearch, otherwise this test proves nothing")
	}
	hitsAfterControl := osHits.Load()

	// The access token + free text: Postgres only, and only jenna's row.
	got := get("access:jenna@example.com memo label:" + label)
	if osHits.Load() != hitsAfterControl {
		t.Fatalf("access search hit OpenSearch %d more times; the filter would be silently dropped", osHits.Load()-hitsAfterControl)
	}
	if got.Total != 1 || len(got.Artifacts) != 1 || got.Artifacts[0].Creator != "jenna@example.com" {
		t.Fatalf("access search: total=%d rows=%+v, want only jenna's row", got.Total, got.Artifacts)
	}
}
