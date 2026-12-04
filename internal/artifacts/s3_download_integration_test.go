//go:build integration

package artifacts_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/artifacts"
	"github.com/angellist/arti-oss/internal/mcp"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

type downloadFixture struct {
	router  http.Handler
	store   *pgstore.Store
	objects *blob.S3
	owner   string

	mu       sync.Mutex
	requests []string
}

func newDownloadFixture(t testing.TB, delay time.Duration) *downloadFixture {
	t.Helper()
	endpoint := os.Getenv("ARTI_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("set ARTI_TEST_S3_ENDPOINT=localhost:9210 to test against Compose RustFS")
	}
	f := &downloadFixture{owner: unique("download") + "@example.com"}
	upstream := &url.URL{Scheme: "http", Host: endpoint}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, strings.TrimSpace(r.Method+" "+r.Header.Get("Range")))
		f.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(s3.Close)
	objects, err := blob.NewS3(blob.S3Config{
		Endpoint: strings.TrimPrefix(s3.URL, "http://"), AccessKey: "admin", SecretKey: "admin",
		Bucket: "arti-test", Region: "us-east-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.objects = objects
	f.store = pgstore.New(newPool(t), objects, pgstore.Config{})
	router := chi.NewRouter()
	artifacts.Mount(router, artifacts.NewService(f.store, "http://localhost", nil, nil))
	f.router = router
	return f
}

func (f *downloadFixture) takeRequests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	requests := f.requests
	f.requests = nil
	return requests
}

func (f *downloadFixture) put(t testing.TB, contentType string, body []byte) (path, key string) {
	t.Helper()
	row := f.putArtifact(t, pgstore.PutInput{
		ArtifactType: pgstore.TypeAttachment, Title: "Download fixture",
		ContentType: contentType, Content: body, Creator: f.owner,
	})
	return "/api/artifacts/" + pgstore.UUIDFromPG(row.ArtifactID).String(), *row.BlobRef
}

func (f *downloadFixture) putArtifact(t testing.TB, input pgstore.PutInput) sqlc.Artifact {
	t.Helper()
	row, err := f.store.Put(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if row.BlobRef == nil {
		t.Fatal("artifact has no blob")
	}
	id := pgstore.UUIDFromPG(row.ArtifactID)
	t.Cleanup(func() {
		if _, err := f.store.HardDeleteByID(context.Background(), id); err != nil {
			t.Error(err)
		}
		if err := f.objects.Delete(context.Background(), *row.BlobRef); err != nil {
			t.Error(err)
		}
	})
	return row
}

func TestS3ArtifactDownload(t *testing.T) {
	f := newDownloadFixture(t, 0)
	const contentType = "application/octet-stream"
	payload := []byte("0123456789")
	path, key := f.put(t, contentType, payload)
	mediaPath, _ := f.put(t, "video/mp4", payload)

	request := func(path, caller, byteRange string) *httptest.ResponseRecorder {
		req := authedRequest(t, http.MethodGet, path, nil, caller)
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		return rec
	}
	f.takeRequests()
	t.Run("full", func(t *testing.T) {
		res := request(path+"?download=1", f.owner, "")
		if res.Code != http.StatusOK || !bytes.Equal(res.Body.Bytes(), payload) ||
			res.Header().Get("Content-Type") != contentType || res.Header().Get("Content-Length") != "10" {
			t.Fatalf("download: %d %v %q", res.Code, res.Header(), res.Body.String())
		}
		if got := f.takeRequests(); !slices.Equal(got, []string{"GET"}) {
			t.Errorf("outbound S3 requests = %v (%d), want [GET] (1)", got, len(got))
		}
	})
	t.Run("denied", func(t *testing.T) {
		res := request(path, "unrelated@example.com", "")
		if got := f.takeRequests(); res.Code != http.StatusNotFound || len(got) != 0 {
			t.Errorf("denied: status %d, outbound S3 requests %v", res.Code, got)
		}
	})
	t.Run("blob metadata", func(t *testing.T) {
		reader, info, err := f.objects.Get(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		if info.Key != key || info.Size != int64(len(payload)) || info.ContentType != contentType ||
			info.SHA256 != fmt.Sprintf("%x", sha256.Sum256(payload)) || info.LastModified.IsZero() {
			t.Errorf("GET metadata = %+v", info)
		}
		f.takeRequests()
	})
	t.Run("media range", func(t *testing.T) {
		res := request(mediaPath, f.owner, "bytes=2-5")
		if res.Code != http.StatusPartialContent || res.Body.String() != "2345" ||
			res.Header().Get("Content-Range") != "bytes 2-5/10" || res.Header().Get("Accept-Ranges") != "bytes" {
			t.Errorf("range: %d %v %q", res.Code, res.Header(), res.Body.String())
		}
		if got := f.takeRequests(); !slices.Equal(got, []string{"HEAD", "GET bytes=2-"}) {
			t.Errorf("outbound S3 requests = %v, want [HEAD GET bytes=2-]", got)
		}
	})
	t.Run("missing blob", func(t *testing.T) {
		if err := f.objects.Delete(t.Context(), key); err != nil {
			t.Fatal(err)
		}
		f.takeRequests()
		res := request(path, f.owner, "")
		if res.Code != http.StatusInternalServerError ||
			res.Body.String() != "{\"detail\":\"blob: not found\",\"code\":\"internal\"}\n" ||
			res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("ETag") != "" {
			t.Errorf("missing blob: %d %v %q", res.Code, res.Header(), res.Body.String())
		}
	})
}

func TestS3PackageFileRead(t *testing.T) {
	f := newDownloadFixture(t, 0)
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	entry, err := zw.Create("entry.txt")
	if err != nil {
		t.Fatal(err)
	}
	const payload = "one package entry"
	if _, err := io.WriteString(entry, payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	slug := uniqueSlug("package-file")
	row := f.putArtifact(t, pgstore.PutInput{
		ArtifactType: pgstore.TypePackage, Title: "Package fixture", NamedSlug: &slug,
		ContentType: "application/zip", Content: archive.Bytes(), Creator: f.owner, AllowedAccess: []string{f.owner},
	})
	handler := mcp.NewServer(artifacts.NewService(f.store, "http://localhost", nil, nil), nil).Handler()
	f.takeRequests()
	for _, tc := range []struct {
		name, arguments, caller string
		allowed                 bool
	}{
		{"id", fmt.Sprintf(`"ident":%q`, pgstore.UUIDFromPG(row.ArtifactID).String()), f.owner, true},
		{"latest by slug", fmt.Sprintf(`"ident":%q`, slug), f.owner, true},
		{"pinned by slug", fmt.Sprintf(`"ident":%q,"version":1`, slug), f.owner, true},
		{"denied", fmt.Sprintf(`"ident":%q`, slug), "unrelated@example.com", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_package_file","arguments":{%s,"path":"entry.txt"}}}`, tc.arguments)
			req := authedRequest(t, http.MethodPost, "/mcp", strings.NewReader(body), tc.caller)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			var reply struct {
				Result struct {
					Content []struct{ Text string }
				}
				Error *struct{ Message string }
			}
			if err := json.Unmarshal(res.Body.Bytes(), &reply); err != nil || res.Code != http.StatusOK {
				t.Fatalf("MCP response: %d %s (decode error: %v)", res.Code, res.Body, err)
			}
			got := f.takeRequests()
			if tc.allowed {
				if reply.Error != nil || len(reply.Result.Content) != 1 || reply.Result.Content[0].Text != payload {
					t.Errorf("read_package_file response = %s", res.Body)
				}
				if !slices.Equal(got, []string{"GET"}) {
					t.Errorf("outbound S3 requests = %v (%d), want [GET] (1)", got, len(got))
				}
			} else if reply.Error == nil || reply.Error.Message != pgstore.ErrNotFound.Error() || len(got) != 0 {
				t.Errorf("denied: response %s, outbound S3 requests %v", res.Body, got)
			}
		})
	}
}

func BenchmarkS3ArtifactDownload(b *testing.B) {
	for _, tc := range []struct {
		name, contentType, byteRange string
		status                       int
		size                         int64
	}{
		{"full", "application/octet-stream", "", http.StatusOK, 4 << 20},
		{"media-range", "video/mp4", "bytes=2097152-2162687", http.StatusPartialContent, 64 << 10},
	} {
		b.Run(tc.name, func(b *testing.B) {
			f := newDownloadFixture(b, 25*time.Millisecond)
			path, _ := f.put(b, tc.contentType, bytes.Repeat([]byte{0xa5}, 4<<20))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				f.router.ServeHTTP(w, withAuth(r, f.owner))
			}))
			b.Cleanup(server.Close)
			client := server.Client()
			download := func() time.Duration {
				req, err := http.NewRequestWithContext(b.Context(), http.MethodGet, server.URL+path, nil)
				if err != nil {
					b.Fatal(err)
				}
				if tc.byteRange != "" {
					req.Header.Set("Range", tc.byteRange)
				}
				start := time.Now()
				res, err := client.Do(req)
				if err != nil {
					b.Fatal(err)
				}
				defer res.Body.Close()
				var first [1]byte
				if _, err := io.ReadFull(res.Body, first[:]); err != nil {
					b.Fatal(err)
				}
				ttfb := time.Since(start)
				n, err := io.Copy(io.Discard, res.Body)
				if err != nil || n+1 != tc.size || res.StatusCode != tc.status {
					b.Fatalf("download: status %d, bytes %d, error %v", res.StatusCode, n+1, err)
				}
				f.takeRequests()
				return ttfb
			}
			download() // Warm the HTTP connections before taking measurements.
			b.SetBytes(tc.size)
			var samples []time.Duration
			for b.Loop() {
				samples = append(samples, download())
			}
			slices.Sort(samples)
			for _, pct := range []int{50, 95} {
				d := samples[(len(samples)*pct+99)/100-1]
				b.ReportMetric(float64(d)/float64(time.Millisecond), fmt.Sprintf("p%d-ms/first-byte", pct))
			}
		})
	}
}
