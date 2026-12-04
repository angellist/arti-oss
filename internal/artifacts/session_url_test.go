package artifacts

import (
	"encoding/json"
	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/writeorigin"
	"strings"
	"testing"
)

func TestOriginSessionURL(t *testing.T) {
	templates := map[string]string{
		"sandbox":      "https://sessions.example.com/{session}",
		"sandbox/prod": "https://sessions.example.com/prod/{session}",
		"invalid":      "javascript:{session}",
		"missing":      "https://sessions.example.com/",
	}
	for _, tc := range []struct {
		name   string
		origin *writeorigin.Origin
		want   string
	}{
		{"empty", nil, ""},
		{"no session", &writeorigin.Origin{Harness: "sandbox"}, ""},
		{"no match", &writeorigin.Origin{Harness: "other", Session: "s"}, ""},
		{"fallback", &writeorigin.Origin{Harness: "sandbox", Env: "dev", Session: "a/b ?#"}, "https://sessions.example.com/a%2Fb%20%3F%23"},
		{"environment", &writeorigin.Origin{Harness: "sandbox", Env: "prod", Session: "s"}, "https://sessions.example.com/prod/s"},
		{"invalid scheme", &writeorigin.Origin{Harness: "invalid", Session: "s"}, ""},
		{"missing placeholder", &writeorigin.Origin{Harness: "missing", Session: "s"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := originSessionURL(tc.origin, templates); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
	if got := originSessionURL(&writeorigin.Origin{Harness: "sandbox", Session: "s"}, nil); got != "" {
		t.Fatal(got)
	}
}

func TestArtifactInfoSessionURL(t *testing.T) {
	raw := json.RawMessage(`{"harness":"sandbox","session":"a/b","url":"https://untrusted.example.com"}`)
	info := ToInfo(sqlc.Artifact{WriteOrigin: raw}, "http://localhost", map[string]string{"sandbox": "https://sessions.example.com/{session}"})
	if info.SessionURL != "https://sessions.example.com/a%2Fb" || info.WriteOrigin == nil || !info.WriteOrigin.Truncated {
		t.Fatalf("%+v", info)
	}
	b, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "untrusted") {
		t.Fatalf("stored caller URL: %s", b)
	}
}
