//go:build integration

package mcp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/mcp"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
	"github.com/angellist/arti-oss/internal/writeorigin"
)

// rpcCallWithOrigin is rpcCall plus the declaration header, mounted through
// the same middleware cmd/arti-server wraps /mcp in.
func rpcCallWithOrigin(t *testing.T, h http.Handler, caller, header, payload string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(payload))
	req = req.WithContext(auth.WithIdentity(req.Context(), caller))
	if header != "" {
		req.Header.Set(writeorigin.Header, header)
	}
	rr := httptest.NewRecorder()
	writeorigin.Middleware(h).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	return rr
}

// addViaMCP calls add_artifact and returns the artifact the tool replied with.
func addViaMCP(t *testing.T, h http.Handler, header string, args map[string]any) artifacts.ArtifactInfo {
	t.Helper()
	raw, _ := json.Marshal(args)
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "add_artifact", "arguments": json.RawMessage(raw)},
	})
	rr := rpcCallWithOrigin(t, h, "fleet@example.com", header, string(payload))

	var resp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v (%s)", err, rr.Body.String())
	}
	if resp.Error != nil {
		t.Fatalf("tool error: %s", resp.Error.Message)
	}
	if len(resp.Result.Content) == 0 {
		t.Fatalf("empty tool reply: %s", rr.Body.String())
	}
	var info artifacts.ArtifactInfo
	if err := json.Unmarshal([]byte(resp.Result.Content[0].Text), &info); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}
	return info
}

func mcpHandler(t *testing.T) http.Handler {
	t.Helper()
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	return mcp.NewServer(artifacts.NewService(st, "http://localhost", nil, nil), nil).Handler()
}

// MCP is one POST, so the header covers it with no per-tool plumbing.
func TestMCPWriteInheritsTheHeaderDeclaration(t *testing.T) {
	h := mcpHandler(t)
	slug := uniqueSlug("mcp-origin")
	got := addViaMCP(t, h, "harness=sandbox, agent=coder, session=s-mcp, turn=2", map[string]any{
		"named_slug": slug, "title": "From MCP", "content_type": "text/markdown", "content": "x",
	})
	if got.WriteOrigin == nil {
		t.Fatal("write_origin is nil")
	}
	if got.WriteOrigin.Session != "s-mcp" || got.WriteOrigin.Turn != "2" {
		t.Fatalf("write_origin = %+v", got.WriteOrigin)
	}
}

// An MCP client that cannot set transport headers must still be able to
// declare, so the tool takes write_origin in-band — and a numeric turn,
// which is how any harness that counts turns will send it.
func TestMCPWriteOriginArgument(t *testing.T) {
	h := mcpHandler(t)
	slug := uniqueSlug("mcp-origin-arg")
	got := addViaMCP(t, h, "", map[string]any{
		"named_slug": slug, "title": "Declared in-band", "content_type": "text/markdown", "content": "x",
		"write_origin": map[string]any{
			"harness": "claude-code", "session": "s-inband", "turn": 11, "workflow": "nightly",
		},
	})
	if got.WriteOrigin == nil {
		t.Fatal("write_origin is nil")
	}
	if got.WriteOrigin.Harness != "claude-code" || got.WriteOrigin.Session != "s-inband" {
		t.Fatalf("write_origin = %+v", got.WriteOrigin)
	}
	if got.WriteOrigin.Turn != "11" {
		t.Errorf("turn = %q, want \"11\" from the JSON number", got.WriteOrigin.Turn)
	}
	if !got.WriteOrigin.Truncated {
		t.Fatal("unknown key not marked truncated")
	}
}

func TestMCPHeaderWinsAndBodyFillsGaps(t *testing.T) {
	h := mcpHandler(t)
	got := addViaMCP(t, h, "harness=sandbox, env=prod, session=header, turn=1", map[string]any{
		"named_slug": uniqueSlug("mcp-precedence"), "title": "Precedence", "content_type": "text/plain", "content": "x",
		"write_origin": map[string]any{"session": "body", "turn": 9, "run": "weekly", "url": "https://untrusted.example.com"},
	})
	if got.WriteOrigin == nil || got.WriteOrigin.Session != "header" || got.WriteOrigin.Turn != "1" || got.WriteOrigin.Run != "weekly" || got.WriteOrigin.Env != "prod" || !got.WriteOrigin.Truncated {
		t.Fatalf("%+v", got.WriteOrigin)
	}
}

func TestMCPSearchOriginTokens(t *testing.T) {
	h := mcpHandler(t)
	session := uniqueSlug("search-session")
	wanted := addViaMCP(t, h, "harness=sandbox, session="+session, map[string]any{
		"named_slug": uniqueSlug("search-match"), "title": "Origin search", "content_type": "text/plain", "content": "x",
	})
	addViaMCP(t, h, "harness=sandbox, session="+uniqueSlug("other-session"), map[string]any{
		"named_slug": uniqueSlug("search-other"), "title": "Origin search", "content_type": "text/plain", "content": "x",
	})
	for _, q := range []string{"session:" + session, "session:" + session + " Origin", "session:" + session + "-missing"} {
		res := callToolResult(t, h, "fleet@example.com", "search_artifacts", map[string]any{"q": q})
		var got artifacts.ListResponse
		if err := json.Unmarshal([]byte(firstText(t, res)), &got); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(q, "-missing") {
			if len(got.Artifacts) != 0 {
				t.Fatalf("unexpected matches: %+v", got)
			}
		} else if len(got.Artifacts) != 1 || got.Artifacts[0].ArtifactID != wanted.ArtifactID {
			t.Fatalf("query %q: %+v", q, got)
		}
	}
}
