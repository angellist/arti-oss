//go:build integration

package pgstore_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/store/blob"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

type appendBarrierBlob struct {
	blob.Store
	arrived chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (b *appendBarrierBlob) Put(ctx context.Context, key string, data []byte, opts blob.PutOpts) (blob.PutResult, error) {
	if b.calls.Add(1) <= 2 {
		b.arrived <- struct{}{}
		select {
		case <-b.release:
		case <-ctx.Done():
			return blob.PutResult{}, ctx.Err()
		}
	}
	return b.Store.Put(ctx, key, data, opts)
}

func TestAppend_ConcurrentPreservesBothContents(t *testing.T) {
	for _, tc := range []struct {
		name  string
		seed  string
		fresh bool
	}{
		{name: "inline", seed: "seed"},
		{name: "empty"},
		{name: "blob", seed: strings.Repeat("s", 65*1024)},
		{name: "auto-create", fresh: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			pool := newPool(t)
			objects := blob.NewInMemory()
			st := pgstore.New(pool, objects, pgstore.Config{})
			slug := unique("append-concurrent")
			title := "Concurrent append"
			if !tc.fresh {
				if _, err := st.Put(ctx, pgstore.PutInput{
					ArtifactType: pgstore.TypeText, NamedSlug: &slug, Title: title,
					ContentType: "text/plain", Content: []byte(tc.seed), Creator: "alice@example.com",
				}); err != nil {
					t.Fatal(err)
				}
			}
			arrived := make(chan struct{}, 2)
			release := make(chan struct{})
			if tc.fresh {
				st = pgstore.New(pool, &appendBarrierBlob{Store: objects, arrived: arrived, release: release}, pgstore.Config{})
			}
			results := make(chan error, 2)
			parts := []string{"append-A", "append-B"}
			if tc.fresh {
				parts = []string{strings.Repeat("A", 65*1024), strings.Repeat("B", 65*1024)}
			}
			for _, part := range parts {
				go func() {
					first := true
					_, err := st.Append(ctx, pgstore.AppendInput{
						NamedSlug: slug, Content: []byte(part), Creator: "alice@example.com",
						Title: &title, ContentType: "text/plain",
						CheckAccess: func(ctx context.Context, _ sqlc.Artifact) error {
							if first && !tc.fresh {
								first = false
								arrived <- struct{}{}
								select {
								case <-release:
								case <-ctx.Done():
									return ctx.Err()
								}
							}
							return nil
						},
					})
					results <- err
				}()
			}
			for range 2 {
				select {
				case <-arrived:
				case <-ctx.Done():
					t.Fatal("appenders did not reach the same base before timeout")
				}
			}
			close(release)
			for range 2 {
				if err := <-results; err != nil {
					t.Fatal(err)
				}
			}
			latest, err := st.GetBySlug(ctx, slug, nil)
			if err != nil {
				t.Fatal(err)
			}
			rc, err := st.Content(ctx, latest)
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			body, err := io.ReadAll(rc)
			if err != nil {
				t.Fatal(err)
			}
			prefix := tc.seed
			if prefix != "" {
				prefix += "\n\n"
			}
			ab := prefix + parts[0] + "\n\n" + parts[1]
			ba := prefix + parts[1] + "\n\n" + parts[0]
			if string(body) != ab && string(body) != ba {
				t.Fatalf("latest body did not preserve both appends exactly once (length %d)", len(body))
			}
			wantVersion := int32(3)
			if tc.fresh {
				wantVersion = 2
			}
			if latest.Version == nil || *latest.Version != wantVersion {
				t.Fatalf("latest version = %v, want %d", latest.Version, wantVersion)
			}
		})
	}
}

func TestAppend_StaleBaseRetryLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	st := pgstore.New(newPool(t), blob.NewInMemory(), pgstore.Config{})
	slug := unique("append-retry-limit")
	put := func() error {
		_, err := st.Put(ctx, pgstore.PutInput{
			ArtifactType: pgstore.TypeText, NamedSlug: &slug, Title: "Retry limit",
			ContentType: "text/plain", Content: []byte("competing write"), Creator: "alice@example.com",
		})
		return err
	}
	if err := put(); err != nil {
		t.Fatal(err)
	}
	calls := 0
	_, err := st.Append(ctx, pgstore.AppendInput{
		NamedSlug: slug, Content: []byte("append"), Creator: "alice@example.com",
		CheckAccess: func(context.Context, sqlc.Artifact) error {
			calls++
			return put()
		},
	})
	if !errors.Is(err, pgstore.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
	// Each attempt runs both Append's check and Put's pre-check.
	if calls != 16 {
		t.Fatalf("access checks = %d, want 16 for 8 attempts", calls)
	}
	latest, err := st.GetBySlug(ctx, slug, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(latest.InlineContent) != "competing write" {
		t.Fatal("failed append changed the latest content")
	}
}

func TestPut_StaleBaseDeletesUploadedBlob(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	objects := blob.NewInMemory()
	st := pgstore.New(pool, objects, pgstore.Config{})
	slug := unique("put-stale-blob")
	body := []byte(strings.Repeat("x", 65*1024))
	if _, err := st.Put(ctx, pgstore.PutInput{
		ArtifactType: pgstore.TypeText, NamedSlug: &slug, Title: "Stale base",
		ContentType: "text/plain", Content: body, Creator: "alice@example.com",
	}); err != nil {
		t.Fatal(err)
	}
	before, err := objects.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	stale := int32(0)
	_, err = st.Put(ctx, pgstore.PutInput{
		ArtifactType: pgstore.TypeText, NamedSlug: &slug, Title: "Stale base",
		ContentType: "text/plain", Content: body, Creator: "alice@example.com",
		ExpectedLatestVersion: &stale,
	})
	if !errors.Is(err, pgstore.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
	after, err := objects.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("blob objects = %d after a rejected put, want %d", len(after), len(before))
	}
}
