//go:build integration

package artifacts_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

// minimalPNG is a 1×1 pixel PNG — real magic bytes, no base64 encoding.
var minimalPNG = func() []byte {
	const enc = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwADhQGAWjR9awAAAABJRU5ErkJggg=="
	b, _ := base64.StdEncoding.DecodeString(enc)
	return b
}()

// buildMultipartBody creates a multipart/form-data body. When includeFile is
// false the `file` part is omitted to exercise the missing-part error path.
func buildMultipartBody(t *testing.T, includeFile bool) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	if includeFile {
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", `form-data; name="file"; filename="pixel.png"`)
		h.Set("Content-Type", "image/png")
		fw, err := mw.CreatePart(h)
		if err != nil {
			t.Fatalf("create file part: %v", err)
		}
		if _, err := fw.Write(minimalPNG); err != nil {
			t.Fatalf("write file bytes: %v", err)
		}
	}

	_ = mw.WriteField("title", "Multipart PNG Test")
	_ = mw.WriteField("content_type", "image/png")
	_ = mw.WriteField("artifact_type", "ATTACHMENT")
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func authedRequest(t testing.TB, method, target string, body io.Reader, email string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	return req.WithContext(auth.WithIdentity(req.Context(), email))
}

// BenchmarkCreateMultipartLarge uses the local Compose Postgres and RustFS.
func BenchmarkCreateMultipartLarge(b *testing.B) {
	objects, err := blob.NewS3(blob.S3Config{
		Endpoint: "localhost:9210", AccessKey: "admin", SecretKey: "admin",
		Bucket: "arti-test", Region: "us-east-1",
	})
	if err != nil {
		b.Fatal(err)
	}
	st := pgstore.New(newPool(b), objects, pgstore.Config{})
	r := chi.NewRouter()
	artifacts.Mount(r, artifacts.NewService(st, "http://localhost", nil, nil))

	fixture, err := os.CreateTemp(b.TempDir(), "upload-")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = fixture.Close() })
	form := multipart.NewWriter(fixture)
	if err := form.WriteField("title", "Large upload benchmark"); err != nil {
		b.Fatal(err)
	}
	if err := form.WriteField("artifact_type", "ATTACHMENT"); err != nil {
		b.Fatal(err)
	}
	part, err := form.CreateFormFile("file", "payload.bin")
	if err != nil {
		b.Fatal(err)
	}
	const sizeMiB = 199 // Leave room for multipart headers under the 200 MiB request cap.
	block := bytes.Repeat([]byte{0xa5}, 1<<20)
	hash := sha256.New()
	dst := io.MultiWriter(part, hash)
	for range sizeMiB {
		if _, err := dst.Write(block); err != nil {
			b.Fatal(err)
		}
	}
	wantSHA := hex.EncodeToString(hash.Sum(nil))
	if err := form.Close(); err != nil {
		b.Fatal(err)
	}
	fixtureInfo, err := fixture.Stat()
	if err != nil {
		b.Fatal(err)
	}

	b.SetBytes(sizeMiB << 20)
	b.ReportAllocs()
	for b.Loop() {
		req := authedRequest(b, http.MethodPost, "/api/artifacts", io.NewSectionReader(fixture, 0, fixtureInfo.Size()), "bench@example.com")
		req.Header.Set("Content-Type", form.FormDataContentType())
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)
		b.StopTimer()
		if req.MultipartForm != nil {
			if err := req.MultipartForm.RemoveAll(); err != nil {
				b.Fatal(err)
			}
		}
		if rr.Code != http.StatusCreated {
			b.Fatalf("POST /api/artifacts: got %d: %s", rr.Code, rr.Body.String())
		}
		var info artifacts.ArtifactInfo
		if err := json.Unmarshal(rr.Body.Bytes(), &info); err != nil {
			b.Fatal(err)
		}
		id, err := uuid.Parse(info.ArtifactID)
		if err != nil {
			b.Fatal(err)
		}
		row, err := st.GetByID(b.Context(), id)
		if err != nil {
			b.Fatal(err)
		}
		if row.BlobRef == nil {
			b.Fatal("missing blob reference")
		}
		obj, statErr := objects.Stat(b.Context(), *row.BlobRef)
		if _, err := st.HardDeleteByID(b.Context(), id); err != nil {
			b.Error(err)
		}
		if err := objects.Delete(b.Context(), *row.BlobRef); err != nil {
			b.Error(err)
		}
		if statErr != nil {
			b.Fatal(statErr)
		}
		if row.SHA256 == nil || *row.SHA256 != wantSHA {
			b.Fatalf("Postgres SHA-256 does not match %s", wantSHA)
		}
		if obj.SHA256 != wantSHA {
			b.Fatalf("S3 SHA-256 = %s, want %s", obj.SHA256, wantSHA)
		}
		if row.SizeBytes == nil || *row.SizeBytes != sizeMiB<<20 || obj.Size != sizeMiB<<20 {
			b.Fatalf("Postgres and S3 must both store %d bytes; S3 stored %d", sizeMiB<<20, obj.Size)
		}
		b.StartTimer()
	}
}

// TestCreateMultipart_HappyPath posts a multipart/form-data body containing a
// raw PNG `file` part and asserts the artifact is stored with identical bytes
// (no base64 round-trip).
func TestCreateMultipart_HappyPath(t *testing.T) {
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	r := chi.NewRouter()
	artifacts.Mount(r, svc)

	body, ct := buildMultipartBody(t, true)
	req := authedRequest(t, http.MethodPost, "/api/artifacts", body, "tian@example.com")
	req.Header.Set("Content-Type", ct)

	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /api/artifacts: want 201, got %d: %s", rr.Code, rr.Body.String())
	}

	var info artifacts.ArtifactInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &info); err != nil {
		t.Fatalf("decode response JSON: %v", err)
	}
	if info.ArtifactID == "" {
		t.Fatal("response missing artifact_id")
	}

	// Fetch the raw content via GET /api/artifacts/{id} and compare bytes.
	getReq := authedRequest(t, http.MethodGet, "/api/artifacts/"+info.ArtifactID, nil, "tian@example.com")
	getRR := httptest.NewRecorder()
	r.ServeHTTP(getRR, getReq)

	if getRR.Code != http.StatusOK {
		t.Fatalf("GET /api/artifacts/%s: want 200, got %d: %s", info.ArtifactID, getRR.Code, getRR.Body.String())
	}
	stored := getRR.Body.Bytes()
	if !bytes.Equal(stored, minimalPNG) {
		t.Fatalf("stored bytes differ: got len=%d, want len=%d", len(stored), len(minimalPNG))
	}
}

// TestCreateMultipart_MissingFilePart posts a multipart body without a `file`
// part and expects a 400 Bad Request.
func TestCreateMultipart_MissingFilePart(t *testing.T) {
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	svc := artifacts.NewService(st, "http://localhost", nil, nil)
	r := chi.NewRouter()
	artifacts.Mount(r, svc)

	body, ct := buildMultipartBody(t, false)
	req := authedRequest(t, http.MethodPost, "/api/artifacts", body, "tian@example.com")
	req.Header.Set("Content-Type", ct)

	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d: %s", rr.Code, rr.Body.String())
	}
}
