package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestVersionsCmdPagination(t *testing.T) {
	limit, zero := 2, 0
	before := int32(7)
	for _, tc := range []struct {
		name   string
		limit  *int
		before *int32
		query  string
		status int
	}{
		{"full list", nil, nil, "", http.StatusOK},
		{"page", &limit, &before, "before_version=7&limit=2", http.StatusOK},
		{"before only", nil, &before, "before_version=7", http.StatusOK},
		{"invalid limit sent", &zero, nil, "limit=0", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ARTI_TOKEN", "test-token")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/artifacts/by-slug/my-doc/versions" || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s", r.Method, r.URL.String())
				}
				w.WriteHeader(tc.status)
				if tc.limit != nil && *tc.limit > 0 {
					_, _ = io.WriteString(w, `{"versions":[],"next_before_version":5}`)
				} else {
					_, _ = io.WriteString(w, `{"versions":[]}`)
				}
			}))
			defer srv.Close()
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			previous := os.Stderr
			os.Stderr = writer
			defer func() { os.Stderr = previous }()
			err = (&VersionsCmd{Slug: "my-doc", Limit: tc.limit, Before: tc.before}).Run(&CLI{BaseURL: srv.URL})
			_ = writer.Close()
			output, _ := io.ReadAll(reader)
			if (err != nil) != (tc.status != http.StatusOK) {
				t.Fatalf("Run error = %v", err)
			}
			if tc.limit == &limit && !strings.Contains(string(output), "Next page: --before 5") {
				t.Fatalf("cursor not printed: %q", output)
			}
		})
	}
}
