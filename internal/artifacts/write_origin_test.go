//go:build integration

package artifacts_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
	"github.com/angellist/arti-oss/internal/writeorigin"
)

// agentCred stands in for the shared credential an agent fleet writes with —
// the exact case write_origin exists for. `creator` and `written_via` are
// identical across every session it runs; only the declaration distinguishes
// them.
var agentCred = auth.Credential{
	Kind: auth.CredKindAPIKey, ID: "0f0f0f00-0000-4000-8000-00000000000f",
	Label: "sandbox-fleet", Source: auth.CredSourceBearer,
}

// originRouter mounts the declaration middleware in front of the artifact
// routes, the same way cmd/arti-server does, so these tests exercise the
// header path end to end rather than injecting into the context.
func originRouter(t *testing.T) *chi.Mux {
	t.Helper()
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	r := chi.NewRouter()
	r.Use(writeorigin.Middleware)
	artifacts.Mount(r, artifacts.NewService(st, "http://localhost", nil, nil))
	return r
}

func postJSON(t *testing.T, r *chi.Mux, path string, body any, header string) artifacts.ArtifactInfo {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := withCred(httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)), "fleet@example.com", agentCred)
	if header != "" {
		req.Header.Set(writeorigin.Header, header)
	}
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK && rr.Code != http.StatusCreated {
		t.Fatalf("POST %s: status %d, body %s", path, rr.Code, rr.Body.String())
	}
	var out artifacts.ArtifactInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func listInfos(t *testing.T, r *chi.Mux, query string) []artifacts.ArtifactInfo {
	t.Helper()
	req := withCred(httptest.NewRequest(http.MethodGet, query, nil), "fleet@example.com", agentCred)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, body %s", query, rr.Code, rr.Body.String())
	}
	var page artifacts.ListResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return page.Artifacts
}

// The whole point: one credential, one creator, many runs. The document has
// to say which run wrote it.
func TestCreateRecordsTheDeclaredOrigin(t *testing.T) {
	r := originRouter(t)
	slug := uniqueSlug("origin-create")
	session := uniqueSlug("s")

	got := postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Written by a run", ContentType: "text/markdown", Content: "body",
	}, "harness=sandbox, agent=coder, session="+session+", turn=7, trigger=slack")

	if got.WriteOrigin == nil {
		t.Fatal("write_origin is nil; the declaration was dropped")
	}
	if got.WriteOrigin.Harness != "sandbox" || got.WriteOrigin.Agent != "coder" ||
		got.WriteOrigin.Session != session || got.WriteOrigin.Turn != "7" || got.WriteOrigin.Trigger != "slack" {
		t.Fatalf("write_origin = %+v", got.WriteOrigin)
	}
	// Declared provenance must not disturb the two facts the server derives
	// itself — that separation is what keeps it safe to accept unverified.
	if got.Creator != "fleet@example.com" {
		t.Errorf("creator = %q", got.Creator)
	}
	if got.WrittenVia == nil || *got.WrittenVia != agentCred.Ref() {
		t.Errorf("written_via = %v, want %q", got.WrittenVia, agentCred.Ref())
	}
}

// A browser upload declares nothing, and must stay indistinguishable from a
// row written before the column existed: both are "unknown", not "a person".
func TestUndeclaredWriteStoresNoOrigin(t *testing.T) {
	r := originRouter(t)
	slug := uniqueSlug("origin-absent")
	got := postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "No declaration", ContentType: "text/markdown", Content: "body",
	}, "")
	if got.WriteOrigin != nil {
		t.Fatalf("write_origin = %+v, want nil", got.WriteOrigin)
	}
}

// Header keys win; body fields fill gaps.
func TestHeaderWinsPerKey(t *testing.T) {
	r := originRouter(t)
	slug := uniqueSlug("origin-merge")
	got := postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Merged", ContentType: "text/markdown", Content: "body",
		WriteOrigin: &writeorigin.Origin{Turn: "9", Run: "backfill"},
	}, "harness=sandbox, session=s-merge, turn=1")

	if got.WriteOrigin == nil {
		t.Fatal("write_origin is nil")
	}
	if got.WriteOrigin.Turn != "1" {
		t.Errorf("turn = %q, want the header's 1", got.WriteOrigin.Turn)
	}
	if got.WriteOrigin.Session != "s-merge" || got.WriteOrigin.Harness != "sandbox" {
		t.Errorf("write_origin = %+v, want the header's session and harness kept", got.WriteOrigin)
	}
	if got.WriteOrigin.Run != "backfill" {
		t.Errorf("run = %q, want the body's", got.WriteOrigin.Run)
	}
}

// Provenance is per VERSION. v2 says which run appended it — not which run
// created v1 — or the trail points at the wrong session.
func TestAppendStampsTheAppendingRun(t *testing.T) {
	r := originRouter(t)
	slug := uniqueSlug("origin-append")
	v1 := postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Seeded", ContentType: "text/markdown", Content: "v1",
	}, "harness=sandbox, session=s-first")

	v2 := postJSON(t, r, "/api/artifacts/by-slug/"+slug+"/append",
		artifacts.AppendRequest{Content: "v2"}, "harness=sandbox, session=s-second, turn=4")

	if v1.WriteOrigin == nil || v2.WriteOrigin == nil {
		t.Fatalf("origins v1=%+v v2=%+v", v1.WriteOrigin, v2.WriteOrigin)
	}
	if v1.WriteOrigin.Session != "s-first" {
		t.Errorf("v1 session = %q", v1.WriteOrigin.Session)
	}
	if v2.WriteOrigin.Session != "s-second" || v2.WriteOrigin.Turn != "4" {
		t.Errorf("v2 origin = %+v, want the appending run", v2.WriteOrigin)
	}
}

// "Show me everything that run wrote" — the question this mechanism exists to
// answer, and the reason session gets an index and a filter.
func TestListFiltersBySession(t *testing.T) {
	r := originRouter(t)
	session := uniqueSlug("s-filter")
	mine := uniqueSlug("origin-mine")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &mine, Title: "Mine", ContentType: "text/markdown", Content: "x",
	}, "harness=sandbox, agent=coder, session="+session)
	other := uniqueSlug("origin-other")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &other, Title: "Other", ContentType: "text/markdown", Content: "x",
	}, "harness=sandbox, agent=coder, session="+uniqueSlug("s-other"))
	undeclared := uniqueSlug("origin-none")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &undeclared, Title: "None", ContentType: "text/markdown", Content: "x",
	}, "")

	got := listInfos(t, r, "/api/artifacts?session="+session)
	if len(got) != 1 {
		t.Fatalf("got %d rows, want only the one that session wrote", len(got))
	}
	if got[0].NamedSlug == nil || *got[0].NamedSlug != mine {
		t.Errorf("got %v, want %q", got[0].NamedSlug, mine)
	}
}

func TestSessionFilterKeepsVersionsAppendedOver(t *testing.T) {
	r := originRouter(t)
	first, second := uniqueSlug("s-first"), uniqueSlug("s-second")
	slug := uniqueSlug("origin-shared")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Shared log", ContentType: "text/markdown", Content: "v1",
	}, "harness=sandbox, session="+first)
	postJSON(t, r, "/api/artifacts/by-slug/"+slug+"/append",
		artifacts.AppendRequest{Content: "v2"}, "harness=sandbox, session="+second)

	for _, path := range []string{
		"/api/artifacts?session=" + first,
		"/api/artifacts/search?q=" + url.QueryEscape("session:"+first),
	} {
		got := listInfos(t, r, path)
		if len(got) != 1 || got[0].Version == nil || *got[0].Version != 1 {
			t.Errorf("%s: got %d rows %+v, want v1 written by the first session", path, len(got), got)
		}
	}
}

func TestVersionHistoryCarriesEachVersionsOrigin(t *testing.T) {
	r := originRouter(t)
	slug := uniqueSlug("origin-history")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "History", ContentType: "text/markdown", Content: "v1",
	}, "harness=sandbox, session=s-one")
	postJSON(t, r, "/api/artifacts/by-slug/"+slug+"/append",
		artifacts.AppendRequest{Content: "v2"}, "harness=sandbox, session=s-two")

	req := withCred(httptest.NewRequest(http.MethodGet, "/api/artifacts/by-slug/"+slug+"/versions?limit=10", nil), "fleet@example.com", agentCred)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	var page artifacts.VersionsResponse
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &page) != nil {
		t.Fatalf("status %d, body %s", rr.Code, rr.Body.String())
	}
	got := map[int32]string{}
	for _, v := range page.Versions {
		if v.Version != nil && v.WriteOrigin != nil {
			got[*v.Version] = v.WriteOrigin.Session
		}
	}
	if got[1] != "s-one" || got[2] != "s-two" {
		t.Fatalf("sessions by version = %v, want 1:s-one 2:s-two", got)
	}
}

// The scalar filters are glob-aware, and the origin filters have to behave
// the same way or `harness=claude-*` silently returns nothing.
func TestListFiltersByHarnessGlob(t *testing.T) {
	r := originRouter(t)
	tag := uniqueSlug("h")
	slug := uniqueSlug("origin-glob")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Glob", ContentType: "text/markdown", Content: "x",
	}, "harness="+tag+"-code, session="+uniqueSlug("s"))

	got := listInfos(t, r, "/api/artifacts?harness="+url.QueryEscape(tag+"-*"))
	if len(got) != 1 {
		t.Fatalf("got %d rows, want the one matching the glob", len(got))
	}
}

// `session:` in the search box is how a person actually walks back from a
// wrong document to the rest of that run's output.
func TestSearchTokenFiltersBySession(t *testing.T) {
	r := originRouter(t)
	session := uniqueSlug("s-search")
	marker := uniqueSlug("needle")
	slug := uniqueSlug("origin-search")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Hit " + marker, ContentType: "text/markdown", Content: "x",
	}, "harness=sandbox, session="+session)
	other := uniqueSlug("origin-search-other")
	postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &other, Title: "Miss " + marker, ContentType: "text/markdown", Content: "x",
	}, "harness=sandbox, session="+uniqueSlug("s"))

	got := listInfos(t, r, "/api/artifacts/search?q="+url.QueryEscape("session:"+session+" "+marker))
	if len(got) != 1 {
		t.Fatalf("got %d rows, want only the searched session's", len(got))
	}
	if got[0].NamedSlug == nil || *got[0].NamedSlug != slug {
		t.Errorf("got %v, want %q", got[0].NamedSlug, slug)
	}
}

// A declaration is never worth failing a write over. An oversized, junk-laden
// header must cost the caller some provenance detail and nothing else.
func TestHostileDeclarationDoesNotFailTheWrite(t *testing.T) {
	r := originRouter(t)
	slug := uniqueSlug("origin-hostile")
	huge := strings.Repeat("z", writeorigin.MaxValueLen*2)
	var extras []string
	for i := range 30 {
		extras = append(extras, string(rune('a'+i))+"_k=v")
	}
	header := "harness=sandbox, session=" + huge + ", " + strings.Join(extras, ", ")

	got := postJSON(t, r, "/api/artifacts", artifacts.CreateRequest{
		NamedSlug: &slug, Title: "Survives", ContentType: "text/markdown", Content: "body",
	}, header)

	if got.WriteOrigin == nil {
		t.Fatal("write_origin is nil; a trimmed declaration should still store what survived")
	}
	if len(got.WriteOrigin.Session) > writeorigin.MaxValueLen {
		t.Errorf("session kept %d bytes, want clipping at %d", len(got.WriteOrigin.Session), writeorigin.MaxValueLen)
	}

	if !got.WriteOrigin.Truncated {
		t.Error("truncated not set; a reader cannot tell the record is partial")
	}
}
