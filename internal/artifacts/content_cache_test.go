package artifacts

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/store/pgstore"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestImmutableContentCacheValidators(t *testing.T) {
	row := sqlc.Artifact{ArtifactID: pgtype.UUID{Valid: true}, ArtifactType: pgstore.TypeText, ContentType: "text/plain"}
	etag := `"00000000-0000-0000-0000-000000000000"`
	for _, tc := range []struct {
		name, validator string
		want304         bool
	}{
		{"absent", "", false},
		{"match", etag, true},
		{"different", `"different"`, false},
		{"weak", "W/" + etag, true},
		{"list", `"different", W/` + etag, true},
		{"wildcard", "*", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("If-None-Match", tc.validator)
			w := httptest.NewRecorder()
			got304 := immutableContentCache(w, r, row, strings.NewReader(""))
			if got304 != tc.want304 {
				t.Fatalf("not modified = %v, want %v", got304, tc.want304)
			}
			if w.Header().Get("ETag") != etag || w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
				t.Fatalf("cache headers = %v", w.Header())
			}
			if tc.want304 && (w.Code != http.StatusNotModified || w.Body.Len() != 0) {
				t.Fatalf("status = %d, body = %q", w.Code, w.Body.String())
			}
		})
	}
}

func TestImmutableContentCacheSkipsTransformedContent(t *testing.T) {
	for _, row := range []sqlc.Artifact{
		{ArtifactType: pgstore.TypeText, ContentType: "text/html; charset=utf-8"},
		{ArtifactType: pgstore.TypeAttachment, ContentType: "text/html"},
		{ArtifactType: pgstore.TypeApp, ContentType: "application/zip"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("If-None-Match", "*")
		w := httptest.NewRecorder()
		if notModified := immutableContentCache(w, r, row, strings.NewReader("body")); notModified {
			t.Fatal("transformed content returned not modified")
		}
		if w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "" {
			t.Fatalf("transformed content has cache headers: %v", w.Header())
		}
	}
}

func TestImmutableContentCachePreservesMediaRanges(t *testing.T) {
	row := sqlc.Artifact{ArtifactID: pgtype.UUID{Valid: true}, ArtifactType: pgstore.TypeAttachment, ContentType: "video/mp4"}
	etag := `"00000000-0000-0000-0000-000000000000"`
	for _, tc := range []struct {
		name, byteRange, ifRange, ifMatch, ifNoneMatch string
		status                                         int
		body                                           string
	}{
		{name: "range", byteRange: "bytes=0-1", status: 206, body: "01"},
		{name: "if-range-match", byteRange: "bytes=0-1", ifRange: etag, status: 206, body: "01"},
		{name: "if-range-mismatch", byteRange: "bytes=0-1", ifRange: `"old"`, status: 200, body: "0123456789"},
		{name: "not-modified", byteRange: "bytes=0-1", ifNoneMatch: etag, status: 304},
		{name: "invalid-range", byteRange: "bytes=20-30", status: 416},
		{name: "precondition-failed", ifMatch: `"old"`, ifNoneMatch: etag, status: 412},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Range", tc.byteRange)
			r.Header.Set("If-Range", tc.ifRange)
			r.Header.Set("If-Match", tc.ifMatch)
			r.Header.Set("If-None-Match", tc.ifNoneMatch)
			w := httptest.NewRecorder()
			w.Header().Set("Content-Disposition", `attachment; filename="clip.mp4"`)
			body := strings.NewReader("0123456789")
			cached := &contentCacheWriter{ResponseWriter: w}
			notModified := immutableContentCache(cached, r, row, body)
			if !notModified {
				s := NewService(nil, "http://localhost", nil, nil)
				s.writeServedContent(cached, r, body, row.ContentType, row, "", "", "", false)
			}
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.status < 400 && w.Body.String() != tc.body {
				t.Errorf("body = %q, want %q", w.Body.String(), tc.body)
			}
			if tc.status >= 400 && (w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "no-store") {
				t.Errorf("error response has cache headers: %v", w.Header())
			}
			if tc.status < 400 && w.Header().Get("Content-Disposition") != `attachment; filename="clip.mp4"` {
				t.Errorf("Content-Disposition changed: %v", w.Header())
			}
		})
	}
}
