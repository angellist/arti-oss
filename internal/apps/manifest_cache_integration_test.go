//go:build integration

package apps_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/angellist/arti-oss/internal/apps"
	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

type manifestCountingBlob struct {
	blob.Store
	reads atomic.Int32
	fault atomic.Int32
}

func (b *manifestCountingBlob) Get(ctx context.Context, key string) (io.ReadCloser, blob.ObjectInfo, error) {
	b.reads.Add(1)
	switch b.fault.Load() {
	case 1:
		return nil, blob.ObjectInfo{}, errors.New("read unavailable")
	case 2:
		return io.NopCloser(manifestFailingReader{}), blob.ObjectInfo{}, nil
	default:
		return b.Store.Get(ctx, key)
	}
}

type manifestFailingReader struct{}

func (manifestFailingReader) Read([]byte) (int, error) {
	return 0, errors.New("stream unavailable")
}

type manifestTestTools struct{}

func (manifestTestTools) CallToolInProcess(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"content":[{"type":"text","text":"ok"}]}`), nil
}

type manifestCacheRig struct {
	st            *pgstore.Store
	svc           *apps.Service
	blobs         *manifestCountingBlob
	router        http.Handler
	owner, viewer string
	slug          string
}

func newManifestCacheRig(t *testing.T) manifestCacheRig {
	t.Helper()
	b := &manifestCountingBlob{Store: blob.NewInMemory()}
	st := pgstore.New(newPool(t), b, pgstore.Config{})
	signer := auth.NewJWTSigner([]byte("test-signing-key-at-least-32-bytes!"))
	svc := apps.New(st, signer, nil, nil, nil, nil)
	svc.SetArtiTools(manifestTestTools{})
	router := chi.NewRouter()
	svc.MountProxy(router)
	return manifestCacheRig{
		st: st, svc: svc, blobs: b, router: router,
		owner: uniqueSlug("cache-owner") + "@example.com", viewer: uniqueSlug("cache-viewer") + "@example.com",
		slug: uniqueSlug("cached-app"),
	}
}

func (rg manifestCacheRig) put(t *testing.T, content []byte) string {
	t.Helper()
	row, err := rg.st.Put(context.Background(), pgstore.PutInput{
		ArtifactType: pgstore.TypeApp, NamedSlug: &rg.slug, Title: "Cached app",
		ContentType: "application/zip", Content: content, Creator: rg.owner,
		AllowedAccess: []string{rg.owner, rg.viewer},
	})
	if err != nil {
		t.Fatal(err)
	}
	return pgstore.UUIDFromPG(row.ArtifactID).String()
}

const cachedGetManifest = `{"tools":[{"server":"arti","tool":"get_artifact"}]}`

func TestManifestCacheRepeatAndAccessRevocation(t *testing.T) {
	rg := newManifestCacheRig(t)
	id := rg.put(t, buildAppZip(t, cachedGetManifest))
	token := mustToken(t, rg.svc, rg.viewer, id)
	for range 2 {
		res := proxyPost(t, rg.router, token, id, "arti", "get_artifact", nil)
		if res.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
		}
	}
	if got := rg.blobs.reads.Load(); got != 1 {
		t.Fatalf("ZIP reads = %d, want 1", got)
	}
	if _, err := rg.st.UpdateAccess(context.Background(), uuid.MustParse(id), []string{rg.owner}, nil); err != nil {
		t.Fatal(err)
	}
	res := proxyPost(t, rg.router, token, id, "arti", "get_artifact", nil)
	if res.Code != http.StatusNotFound {
		t.Fatalf("revoked access status = %d, body = %s", res.Code, res.Body.String())
	}
	if got := rg.blobs.reads.Load(); got != 1 {
		t.Fatalf("denied call read the ZIP: %d reads", got)
	}
}

func TestManifestCacheLatestSlugResolvesVersionID(t *testing.T) {
	rg := newManifestCacheRig(t)
	first := rg.put(t, buildAppZip(t, cachedGetManifest))
	resolve := func(want string) string {
		t.Helper()
		_, _, id, isApp, err := rg.svc.EmbedViewerArtifact(context.Background(), rg.slug, nil, rg.viewer)
		if err != nil || !isApp || id != want {
			t.Fatalf("resolved ID = %q, app = %v, error = %v; want %q", id, isApp, err, want)
		}
		return id
	}
	firstToken := mustToken(t, rg.svc, rg.viewer, resolve(first))
	if res := proxyPost(t, rg.router, firstToken, first, "arti", "get_artifact", nil); res.Code != http.StatusOK {
		t.Fatalf("first version: %d %s", res.Code, res.Body.String())
	}
	second := rg.put(t, buildAppZip(t, `{"tools":[{"server":"arti","tool":"read_artifact"}]}`))
	secondToken := mustToken(t, rg.svc, rg.viewer, resolve(second))
	if res := proxyPost(t, rg.router, secondToken, second, "arti", "get_artifact", nil); res.Code != http.StatusForbidden {
		t.Fatalf("new version used old manifest: %d %s", res.Code, res.Body.String())
	}
	if res := proxyPost(t, rg.router, secondToken, second, "arti", "read_artifact", nil); res.Code != http.StatusOK {
		t.Fatalf("new manifest tool: %d %s", res.Code, res.Body.String())
	}
	if res := proxyPost(t, rg.router, firstToken, first, "arti", "get_artifact", nil); res.Code != http.StatusOK {
		t.Fatalf("pinned old manifest: %d %s", res.Code, res.Body.String())
	}
	if got := rg.blobs.reads.Load(); got != 2 {
		t.Fatalf("ZIP reads = %d, want 2 for two versions", got)
	}
}

func TestManifestCacheErrorsAreNotCached(t *testing.T) {
	for _, mode := range []string{"open", "stream", "invalid-zip", "invalid-json"} {
		t.Run(mode, func(t *testing.T) {
			rg := newManifestCacheRig(t)
			content := buildAppZip(t, cachedGetManifest)
			switch mode {
			case "open":
				rg.blobs.fault.Store(1)
			case "stream":
				rg.blobs.fault.Store(2)
			case "invalid-zip":
				content = []byte("not a ZIP")
			case "invalid-json":
				content = buildAppZip(t, "{")
			}
			id := rg.put(t, content)
			token := mustToken(t, rg.svc, rg.viewer, id)
			for range 2 {
				res := proxyPost(t, rg.router, token, id, "arti", "get_artifact", nil)
				if res.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
				}
			}
			if got := rg.blobs.reads.Load(); got != 2 {
				t.Fatalf("failed ZIP reads = %d, want 2", got)
			}
			if mode == "open" || mode == "stream" {
				rg.blobs.fault.Store(0)
				for range 2 {
					res := proxyPost(t, rg.router, token, id, "arti", "get_artifact", nil)
					if res.Code != http.StatusOK {
						t.Fatalf("recovered status = %d, body = %s", res.Code, res.Body.String())
					}
				}
				if got := rg.blobs.reads.Load(); got != 3 {
					t.Fatalf("recovered ZIP reads = %d, want 3", got)
				}
			}
		})
	}
}

func TestManifestCacheEmptyAllowlist(t *testing.T) {
	rg := newManifestCacheRig(t)
	id := rg.put(t, buildAppZip(t, "{}"))
	token := mustToken(t, rg.svc, rg.viewer, id)
	for range 2 {
		res := proxyPost(t, rg.router, token, id, "arti", "get_artifact", nil)
		if res.Code != http.StatusForbidden {
			t.Fatalf("empty allowlist status = %d, body = %s", res.Code, res.Body.String())
		}
	}
	if got := rg.blobs.reads.Load(); got != 1 {
		t.Fatalf("valid empty manifest ZIP reads = %d, want 1", got)
	}
}
