package artifacts

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestAppCornerFor(t *testing.T) {
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	slug := "my app"
	v := int32(3)
	row := sqlc.Artifact{ArtifactID: pgtype.UUID{Bytes: id, Valid: true}, NamedSlug: &slug, Version: &v, AllowedAccess: []string{"*"}}

	cases := []struct {
		name          string
		uuid, pinned  bool
		row           sqlc.Artifact
		exit, version string
	}{
		{"slug latest", false, false, row, "/s/my%20app", "/?slug=my+app&order_by=version&order_dir=desc"},
		{"slug pinned", false, true, row, "/s/my%20app/3", "/?slug=my+app&order_by=version&order_dir=desc"},
		{"uuid", true, false, row, "/a/" + id.String(), "/?slug=my+app&order_by=version&order_dir=desc"},
		{"slugless", true, false, sqlc.Artifact{ArtifactID: pgtype.UUID{Bytes: id, Valid: true}, Version: &v}, "/a/" + id.String(), ""},
	}
	for _, tc := range cases {
		c := appCornerFor(tc.row, tc.uuid, tc.pinned)
		if c.ExitHref != tc.exit || c.AccessHref != tc.exit+"?access=1" || c.VersionsHref != tc.version {
			t.Errorf("%s: got exit=%q access=%q versions=%q", tc.name, c.ExitHref, c.AccessHref, c.VersionsHref)
		}
	}
}

func TestAccessDot(t *testing.T) {
	cases := []struct {
		in           []string
		dot, tooltip string
	}{
		{nil, "#f43f5e", "creator and admins only"},
		{[]string{"a@x.com", "*"}, "#34d399", "any authenticated user"},
		{[]string{"*@x.com", "*@y.com"}, "#fbbf24", "restricted to: x.com, y.com"},
		{[]string{"*@x.com", "b@y.com"}, "#f43f5e", "restricted to: *@x.com, b@y.com"},
	}
	for _, tc := range cases {
		if dot, tip := accessDot(tc.in); dot != tc.dot || tip != tc.tooltip {
			t.Errorf("accessDot(%v) = %q, %q", tc.in, dot, tip)
		}
	}
}

func TestInjectAppCorner(t *testing.T) {
	html := []byte(`<html><body><h1>app</h1></body></html>`)
	c := &appCorner{ExitHref: "/s/a", AccessHref: "/s/a?access=1", VersionsHref: "/?slug=a", Version: 2, Dot: "#34d399", Tooltip: "</script><b>"}
	out := string(injectAppCorner(html, "text/html; charset=utf-8", c))
	if !strings.Contains(out, `"exit":"/s/a"`) || !strings.Contains(out, `"version":2`) || !strings.Contains(out, "arti-corner-strip") {
		t.Fatalf("corner not injected: %s", out)
	}
	if strings.Contains(out, "</script><b>") {
		t.Fatal("config must be escaped inside the script tag")
	}
	if strings.Index(out, "__ARTI_CORNER__") > strings.Index(out, "</body>") {
		t.Fatal("corner must be injected before </body>")
	}
	if got := string(injectAppCorner(html, "text/html", nil)); got != string(html) {
		t.Fatalf("nil corner must be a no-op, got %q", got)
	}
	if got := string(injectAppCorner([]byte(`{}`), "application/json", c)); got != `{}` {
		t.Fatalf("non-html must be untouched, got %q", got)
	}
	if strings.Contains(appCornerJS, "innerHTML") {
		t.Fatal("corner builder must not use innerHTML")
	}
}
