package artifacts

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCatalogShape(t *testing.T) {
	for _, tc := range []struct {
		name  string
		query string
		want  string
	}{
		{
			name: "filter names only",
			query: "order_by=views&total=skip&limit=800&offset=9&type=MARKDOWN" +
				"&access=access@example.test&creator=creator@example.test&owner=owner@example.test" +
				"&label=private-label&label=another-label&scope=private-scope&slug=private-slug" +
				"&via=private-credential&include_archived=true&private-key=private-value",
			want: `{"order_by":"views","total":"skip","filter_keys":["access","archived","creator","label","owner","scope","slug","type","via"],"limit":500,"has_offset":true,"latest_per_slug":false}`,
		},
		{
			name:  "invalid enum values fall back",
			query: "order_by=sort@example.test&total=total@example.test&limit=invalid&offset=-1",
			want:  `{"order_by":"created","total":"exact","filter_keys":[],"limit":50,"has_offset":false,"latest_per_slug":true}`,
		},
		{
			name:  "archived count",
			query: "archived=only&total=only&limit=1",
			want:  `{"order_by":"archived","total":"only","filter_keys":["archived"],"limit":1,"has_offset":false,"latest_per_slug":false}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/artifacts?"+tc.query, nil)
			in := parseList(r)
			in.LatestPerSlug = latestPerSlugFor(r, in)

			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{
				ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
					if len(groups) == 0 {
						return slog.Attr{}
					}
					return a
				},
			}))
			logger.Info("http", slog.GroupAttrs("catalog", catalogShape(in)...))
			if got, want := buf.String(), "{\"catalog\":"+tc.want+"}\n"; got != want {
				t.Errorf("catalog log = %s, want %s", got, want)
			}
		})
	}
}
