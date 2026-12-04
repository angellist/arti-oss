//go:build integration

package artifacts_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func TestImmutableContentCacheHTTP(t *testing.T) {
	ctx := context.Background()
	objects := blob.NewInMemory()
	st := pgstore.New(newPool(t), objects, pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	router := chi.NewRouter()
	artifacts.Mount(router, svc)
	slug := uniqueSlug("immutable-content")
	owner := uniqueSlug("owner") + "@example.com"
	put := func(body, artifactType, contentType string, namedSlug *string) (uuid.UUID, *string) {
		t.Helper()
		row, err := st.Put(ctx, pgstore.PutInput{
			ArtifactType: artifactType, NamedSlug: namedSlug, Title: "Cached content",
			ContentType: contentType, Content: []byte(body), Creator: owner,
			AllowedAccess: []string{owner},
		})
		if err != nil {
			t.Fatal(err)
		}
		return pgstore.UUIDFromPG(row.ArtifactID), row.BlobRef
	}
	first, _ := put("first", pgstore.TypeText, "text/plain", &slug)
	latest, _ := put("latest", pgstore.TypeText, "text/plain", &slug)
	attachment, blobRef := put(string(minimalPNG), pgstore.TypeAttachment, "image/png", nil)
	empty, _ := put("", pgstore.TypeText, "text/plain", nil)
	html, _ := put("<html><body>Hello</body></html>", pgstore.TypeText, "text/html", nil)
	request := func(path, caller, validator string) *httptest.ResponseRecorder {
		t.Helper()
		req := withAuth(httptest.NewRequest(http.MethodGet, path, nil), caller)
		req.Header.Set("If-None-Match", validator)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}
	for _, tc := range []struct {
		name, path, body string
		id               uuid.UUID
	}{
		{"by-id", "/api/artifacts/" + first.String(), "first", first},
		{"attachment", "/api/artifacts/" + attachment.String(), string(minimalPNG), attachment},
		{"download", "/api/artifacts/" + attachment.String() + "?download=1", string(minimalPNG), attachment},
		{"empty", "/api/artifacts/" + empty.String(), "", empty},
		{"pinned", "/api/artifacts/by-slug/" + slug + "/raw?version=1", "first", first},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := request(tc.path, owner, "")
			etag := `"` + tc.id.String() + `"`
			if res.Code != 200 || res.Body.String() != tc.body {
				t.Fatalf("status = %d, body length = %d", res.Code, res.Body.Len())
			}
			if res.Header().Get("ETag") != etag || res.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
				t.Fatalf("cache headers = %v", res.Header())
			}
			if !strings.Contains(res.Header().Get("Vary"), "Authorization") || !strings.Contains(res.Header().Get("Vary"), "Cookie") {
				t.Errorf("Vary = %q", res.Header().Get("Vary"))
			}
			if tc.name == "download" && !strings.HasPrefix(res.Header().Get("Content-Disposition"), "attachment;") {
				t.Errorf("download disposition = %q", res.Header().Get("Content-Disposition"))
			}
			res = request(tc.path, owner, etag)
			if res.Code != 304 || res.Body.Len() != 0 || res.Header().Get("ETag") != etag {
				t.Fatalf("conditional status = %d, body = %q, headers = %v", res.Code, res.Body.String(), res.Header())
			}
			res = request(tc.path, "no-access-"+owner, etag)
			if res.Code != 404 || res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("ETag") != "" {
				t.Fatalf("denied status = %d, headers = %v", res.Code, res.Header())
			}
		})
	}
	for _, path := range []string{
		"/api/artifacts/by-slug/" + slug + "/raw",
		"/api/artifacts/by-slug/" + slug + "/raw?version=invalid",
		"/api/artifacts/" + html.String(),
	} {
		res := request(path, owner, `"`+latest.String()+`"`)
		if res.Code != 200 || res.Header().Get("ETag") != "" || strings.Contains(res.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("uncached path %s: status = %d, headers = %v", path, res.Code, res.Header())
		}
	}
	if blobRef == nil {
		t.Fatal("attachment has no blob")
	}
	if err := objects.Delete(ctx, *blobRef); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/artifacts/invalid-id",
		"/api/artifacts/" + uuid.NewString(),
		"/api/artifacts/by-slug/" + slug + "/raw?version=9999",
		"/api/artifacts/" + attachment.String(),
	} {
		res := request(path, owner, "*")
		if res.Code < 400 || res.Header().Get("ETag") != "" || res.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("error path %s: status = %d, headers = %v", path, res.Code, res.Header())
		}
	}
}
