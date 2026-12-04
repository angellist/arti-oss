package artifacts

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/httperr"
	chimid "github.com/go-chi/chi/v5/middleware"
)

func TestArtifactStream(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		err  error
	}{
		{name: "empty"},
		{name: "success", body: "artifact"},
		{name: "read error", body: "partial", err: errors.New("upstream read failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			rec := httptest.NewRecorder()
			w := chimid.NewWrapResponseWriter(rec, 1)
			r := httptest.NewRequest(http.MethodGet, "/api/artifacts/00000000-0000-0000-0000-000000000000", nil)
			ctx, result := httperr.WithStreamError(r.Context())
			r = r.WithContext(ctx)
			reader := io.MultiReader(strings.NewReader(tc.body), streamErrorReader{tc.err})
			s := NewService(nil, "http://localhost", nil, nil)
			s.writeServedContent(w, r, reader, "text/plain", sqlc.Artifact{}, "", "", "", false)
			if !errors.Is(result.Err, tc.err) {
				t.Errorf("stream annotation = %v, want %v", result.Err, tc.err)
			}
			if rec.Header().Get("Content-Type") != "text/plain" {
				t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
			}
			if rec.Body.String() != tc.body {
				t.Errorf("body = %q, want %q", rec.Body.String(), tc.body)
			}
			if tc.err != nil && !strings.Contains(logs.String(), tc.err.Error()) {
				t.Errorf("stream failure not logged: %q", logs.String())
			}
			if tc.err == nil && logs.Len() != 0 {
				t.Errorf("successful stream logged error: %q", logs.String())
			}
		})
	}
}

type streamErrorReader struct{ err error }

func (r streamErrorReader) Read([]byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	return 0, io.EOF
}
