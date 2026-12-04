package artifacts

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/pkgzip"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func TestReadPackageFileMetadataFallback(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	s := NewService(pgstore.New(nil, blob.NewInMemory(), pgstore.Config{}), "http://localhost", nil, nil)
	for _, metadata := range []string{"", "{}", "null", "{", `{"package":null}`, `{"package":{"format":"unknown"}}`, `{"package":{"format":"zip","entries":[{"path":"a.txt"},{"path":"missing"}]}}`} {
		t.Run(metadata, func(t *testing.T) {
			row := sqlc.Artifact{ArtifactType: pgstore.TypePackage, InlineContent: buf.Bytes(), Metadata: []byte(metadata)}
			body, _, err := s.ReadPackageFile(context.Background(), row, "a.txt")
			if err != nil || string(body) != "hello" {
				t.Fatalf("body = %q, err = %v", body, err)
			}
			if _, _, err := s.ReadPackageFile(context.Background(), row, "missing"); !errors.Is(err, pgstore.ErrNotFound) {
				t.Fatalf("missing: %v", err)
			} else if !errors.Is(err, pkgzip.ErrEntryNotFound) || !strings.Contains(err.Error(), `"missing"`) {
				t.Fatalf("missing entry lost path or sentinel: %v", err)
			}
		})
	}
	for _, metadata := range []string{`{"package":{"format":"zip","entries":[]}}`, `{"package":{"format":"zip","entries":[{"path":"a.txt"}]}}`} {
		row := sqlc.Artifact{ArtifactType: pgstore.TypePackage, Metadata: []byte(metadata)}
		if _, _, err := s.ReadPackageFile(context.Background(), row, "missing"); !errors.Is(err, pgstore.ErrNotFound) {
			t.Fatalf("manifest miss: %v", err)
		} else if !errors.Is(err, pkgzip.ErrEntryNotFound) || !strings.Contains(err.Error(), `"missing"`) {
			t.Fatalf("manifest miss lost path or sentinel: %v", err)
		}
	}
	row := sqlc.Artifact{ArtifactType: pgstore.TypePackage, InlineContent: []byte("invalid zip")}
	if _, _, err := s.ReadPackageFile(context.Background(), row, "missing"); err == nil || errors.Is(err, pgstore.ErrNotFound) {
		t.Fatalf("corrupt ZIP: %v", err)
	}
}
