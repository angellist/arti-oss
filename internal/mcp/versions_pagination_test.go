//go:build integration

package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/mcp"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func TestVersionsToolPagination(t *testing.T) {
	ctx := context.Background()
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	h := mcp.NewServer(svc, nil).Handler()
	slug := uniqueSlug("mcp-versions")
	caller := "versions@example.com"
	for i := 0; i < 51; i++ {
		if _, err := st.Put(ctx, pgstore.PutInput{
			NamedSlug: &slug, ArtifactType: pgstore.TypeText, Title: "Version",
			ContentType: "text/plain", Content: []byte("content"), Creator: caller,
			AllowedAccess: []string{"*"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args   string
		length int
		first  int32
		next   int32
		err    bool
	}{
		{``, 50, 51, 2, false},
		{`,"limit":2`, 2, 51, 50, false},
		{`,"before_version":2`, 1, 1, 0, false},
		{`,"limit":2,"before_version":1`, 0, 0, 0, false},
		{`,"limit":500`, 51, 51, 0, false},
		{`,"limit":0`, 0, 0, 0, true},
		{`,"limit":501`, 0, 0, 0, true},
		{`,"before_version":"bad"`, 0, 0, 0, true},
	} {
		t.Run(tc.args, func(t *testing.T) {
			payload := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_artifact_versions","arguments":{"slug":%q%s}}}`, slug, tc.args)
			rec := rpcCall(t, h, caller, payload)
			var reply struct {
				Error  json.RawMessage `json:"error"`
				Result struct {
					IsError bool `json:"isError"`
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"result"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			failed := len(reply.Error) > 0 || reply.Result.IsError
			if failed != tc.err {
				t.Fatalf("error mismatch: %s", rec.Body.String())
			}
			if tc.err {
				return
			}
			if len(reply.Result.Content) != 1 {
				t.Fatalf("content: %s", rec.Body.String())
			}
			var page artifacts.VersionsResponse
			if err := json.Unmarshal([]byte(reply.Result.Content[0].Text), &page); err != nil {
				t.Fatal(err)
			}
			if len(page.Versions) != tc.length {
				t.Fatalf("length %d, want %d", len(page.Versions), tc.length)
			}
			if tc.length > 0 && *page.Versions[0].Version != tc.first {
				t.Fatalf("first: %+v", page.Versions[0])
			}
			if tc.next == 0 && page.NextBeforeVersion != nil || tc.next != 0 && (page.NextBeforeVersion == nil || *page.NextBeforeVersion != tc.next) {
				t.Fatalf("next cursor: %v, want %d", page.NextBeforeVersion, tc.next)
			}
		})
	}
}
