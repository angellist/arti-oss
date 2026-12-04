package artifacts

import (
	"io"
	"net/http"
	"strings"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

// immutableContentCache is used only after access and content-open checks pass.
// HTML is transformed per request; APP serving can carry caller-specific state.
func immutableContentCache(w http.ResponseWriter, r *http.Request, row sqlc.Artifact, body io.Reader) bool {
	if row.ArtifactType == pgstore.TypeApp || strings.HasPrefix(strings.ToLower(row.ContentType), "text/html") {
		return false
	}
	etag := `"` + pgstore.UUIDFromPG(row.ArtifactID).String() + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Add("Vary", "Authorization, Cookie")
	// ServeContent owns precondition precedence and If-Range for seekable media.
	if _, ok := body.(io.ReadSeeker); ok && isMediaContentType(row.ContentType) {
		return false
	}
	for _, value := range r.Header.Values("If-None-Match") {
		for _, candidate := range strings.Split(value, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || strings.TrimPrefix(candidate, "W/") == etag {
				w.WriteHeader(http.StatusNotModified)
				return true
			}
		}
	}
	return false
}

type contentCacheWriter struct {
	http.ResponseWriter
}

func (w *contentCacheWriter) WriteHeader(status int) {
	if status >= http.StatusBadRequest {
		w.Header().Del("ETag")
		w.Header().Set("Cache-Control", "no-store")
	}
	w.ResponseWriter.WriteHeader(status)
}
