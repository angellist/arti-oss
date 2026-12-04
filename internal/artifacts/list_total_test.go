//go:build integration

package artifacts_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func TestListTotalModes(t *testing.T) {
	ctx := context.Background()
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	r := chi.NewRouter()
	artifacts.Mount(r, svc)

	label := uniqueSlug("total-mode")
	for _, title := range []string{"a", "b", "c"} {
		if _, err := st.Put(ctx, pgstore.PutInput{
			ArtifactType: pgstore.TypeText, Title: title, ContentType: "text/plain",
			Content: []byte(title), Creator: "alice@example.com", Labels: []string{label},
		}); err != nil {
			t.Fatal(err)
		}
	}

	get := func(path string) (artifacts.ListResponse, map[string]any) {
		t.Helper()
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, withAuth(httptest.NewRequest(http.MethodGet, path, nil), "alice@example.com"))
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: status %d, body %s", path, rr.Code, rr.Body.String())
		}
		var out artifacts.ListResponse
		var raw map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &raw)
		return out, raw
	}

	for _, base := range []string{"/api/artifacts?label=" + label, "/api/artifacts/search?q=label:" + label} {
		got, raw := get(base + "&limit=2")
		if got.Total != 3 || len(got.Artifacts) != 2 {
			t.Errorf("%s default: total=%d rows=%d", base, got.Total, len(got.Artifacts))
		}
		if _, ok := raw["has_more"]; ok {
			t.Errorf("%s default: has_more present without total=skip", base)
		}

		got, _ = get(base + "&limit=2&total=skip")
		if got.Total != -1 || len(got.Artifacts) != 2 || !got.HasMore {
			t.Errorf("%s skip, page 1: total=%d rows=%d has_more=%v", base, got.Total, len(got.Artifacts), got.HasMore)
		}
		got, _ = get(base + "&limit=2&offset=2&total=skip")
		if len(got.Artifacts) != 1 || got.HasMore {
			t.Errorf("%s skip, last page: rows=%d has_more=%v", base, len(got.Artifacts), got.HasMore)
		}
		got, _ = get(base + "&limit=3&total=skip")
		if len(got.Artifacts) != 3 || got.HasMore {
			t.Errorf("%s skip, exact fit: rows=%d has_more=%v", base, len(got.Artifacts), got.HasMore)
		}

		got, _ = get(base + "&limit=2&total=only")
		if got.Total != 3 || len(got.Artifacts) != 0 {
			t.Errorf("%s only: total=%d rows=%d", base, got.Total, len(got.Artifacts))
		}
	}
}
