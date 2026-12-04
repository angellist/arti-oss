package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/angellist/arti-oss/gen/sqlc"
	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/credusage"
)

type shutdownUsageStore struct {
	mu            sync.Mutex
	started       chan struct{}
	release       chan struct{}
	once          sync.Once
	closed        bool
	afterClose    int
	reads, writes int64
}

func (s *shutdownUsageStore) UpsertCredentialUsage(ctx context.Context, arg sqlc.UpsertCredentialUsageParams) error {
	s.once.Do(func() { close(s.started); <-s.release })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		s.afterClose++
		return errors.New("closed pool")
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	s.reads += arg.Reads
	s.writes += arg.Writes
	return nil
}

func (*shutdownUsageStore) ClaimCredentialAlert(context.Context, sqlc.ClaimCredentialAlertParams) (pgtype.Timestamptz, error) {
	return pgtype.Timestamptz{}, nil
}

func (*shutdownUsageStore) DeleteCredentialUsageBefore(context.Context, pgtype.Date) (int64, error) {
	return 0, nil
}

func TestRecorderShutdownDrainsHandlersAndFlushesBeforePoolClose(t *testing.T) {
	s := &shutdownUsageStore{started: make(chan struct{}), release: make(chan struct{})}
	rec := credusage.New(s, nil, nil).WithFlushInterval(10 * time.Millisecond)
	handlerStarted := make(chan struct{})
	releaseHandler := make(chan struct{})
	handlerDone := make(chan struct{})
	h := rec.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			close(handlerStarted)
			<-releaseHandler
		}
	}))
	request := func(method string) {
		r := httptest.NewRequest(method, "/", nil)
		ctx := auth.WithIdentity(r.Context(), "owner@example.com")
		ctx = auth.WithTestCredential(ctx, auth.Credential{Kind: auth.CredKindAPIKey, ID: "test"})
		h.ServeHTTP(httptest.NewRecorder(), r.WithContext(ctx))
	}
	request(http.MethodGet)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { rec.Run(ctx); close(done) }()
	go func() { request(http.MethodPost); close(handlerDone) }()
	<-handlerStarted
	select {
	case <-s.started:
	case <-time.After(time.Second):
		t.Fatal("periodic flush did not start")
	}
	shutdownDone := make(chan struct{})
	stopped := make(chan struct{})
	stoppedBeforeDrain := false
	go func() {
		drainAndStopRecorder(func() {
			close(releaseHandler)
			<-handlerDone
		}, func() {
			select {
			case <-handlerDone:
			default:
				stoppedBeforeDrain = true
			}
			stop()
			close(stopped)
		}, done)
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(shutdownDone)
	}()
	<-handlerDone
	<-stopped
	close(s.release)
	<-shutdownDone
	if stoppedBeforeDrain {
		t.Error("recorder stopped before handler drain completed")
	}
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("recorder did not stop")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reads != 1 || s.writes != 1 || s.afterClose != 0 {
		t.Fatalf("persisted reads=%d writes=%d upserts after pool close=%d; want 1, 1, 0", s.reads, s.writes, s.afterClose)
	}
}
