package writeorigin

import (
	"context"
	"net/http"
)

// Header is the request header carrying a declaration. One header, parsed
// once per request, covers every write surface mounted behind the middleware
// — REST, MCP (which is one POST /mcp), and the CLI, which is a REST client.
const Header = "X-Arti-Write-Origin"

type ctxKey struct{}

// WithOrigin returns ctx carrying o. Exported for the in-process call paths
// (the apps proxy, tests) that have no HTTP request to parse.
func WithOrigin(ctx context.Context, o Origin) context.Context {
	if o.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, o)
}

// FromContext returns the declaration the middleware parsed, or the zero
// Origin when the caller declared nothing. The zero value is the normal case
// — a person in a browser has no harness — so callers must treat it as
// "unknown", never as "a human did this".
func FromContext(ctx context.Context) Origin {
	o, _ := ctx.Value(ctxKey{}).(Origin)
	return o
}

// Middleware parses the declaration header into the request context.
//
// Reads are skipped: the header is only ever consumed by a write, and arti
// serves far more reads than anything else. Mount it once around the
// authenticated router group — provenance travels with the request, so every
// write route gets it without threading a parameter through each handler.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		h := r.Header.Get(Header)
		if h == "" {
			next.ServeHTTP(w, r)
			return
		}
		if o := ParseHeader(h); !o.IsZero() {
			r = r.WithContext(WithOrigin(r.Context(), o))
		}
		next.ServeHTTP(w, r)
	})
}

// Resolve merges the header declaration over the per-request body/tool declaration
// (if any) in ctx, and returns the storable JSON. The single entry
// point every write path calls, so the precedence rule lives in one place.
func Resolve(ctx context.Context, body *Origin) Origin {
	base := FromContext(ctx)
	if body == nil {
		return base.Normalize()
	}
	// `truncated` is the server's statement about its own storage. A caller
	// that could set it could hide the fact that its declaration was
	// clipped, so it is dropped here and re-derived by Normalize.
	declared := *body
	declared.Truncated = false
	return Merge(base, declared)
}
