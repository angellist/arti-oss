//go:build integration

package artifacts_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

type packageFileBlob struct {
	blob.Store
	gets int
}

func (b *packageFileBlob) Get(ctx context.Context, key string) (io.ReadCloser, blob.ObjectInfo, error) {
	b.gets++
	return b.Store.Get(ctx, key)
}

func TestPackageFileHTTP(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"index.html", "guide.html", "docs/index.html", "hello world.txt"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "hello"); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	b := &packageFileBlob{Store: blob.NewInMemory()}
	st := pgstore.New(newPool(t), b, pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	info, err := svc.Create(context.Background(), artifacts.CreateRequest{
		ArtifactType: pgstore.TypePackage, Title: "package files", ContentType: "application/zip",
		ContentBase64: base64.StdEncoding.EncodeToString(buf.Bytes()),
	}, "owner@example.com")
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	artifacts.Mount(r, svc)
	for _, tc := range []struct {
		path         string
		status, gets int
	}{
		{"arti-app.json", 404, 0},
		{"index.html", 200, 1},
		{"guide", 200, 1},
		{"docs/", 200, 1},
		{"hello%20world.txt", 200, 1},
	} {
		t.Run(tc.path, func(t *testing.T) {
			b.gets = 0
			w := httptest.NewRecorder()
			r.ServeHTTP(w, authedRequest(t, http.MethodGet, "/api/artifacts/"+info.ArtifactID+"/files/"+tc.path, nil, "owner@example.com"))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if b.gets != tc.gets {
				t.Errorf("blob fetches = %d, want %d", b.gets, tc.gets)
			}
		})
	}
}
