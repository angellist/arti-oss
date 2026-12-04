package artifacts

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type aggregatesResult struct {
	out AggregatesResponse
	err error
}

type aggregatesWaitingContext struct {
	context.Context
	waiting chan<- struct{}
}

func (c aggregatesWaitingContext) Done() <-chan struct{} {
	c.waiting <- struct{}{}
	return c.Context.Done()
}

func awaitAggregate[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case out := <-ch:
		return out
	case <-time.After(2 * time.Second):
		t.Fatal("aggregate operation did not complete")
		var zero T
		return zero
	}
}

func TestAggregatesCache_ConcurrentColdLoads(t *testing.T) {
	loadErr := errors.New("query failed")
	for _, tc := range []struct {
		name string
		out  AggregatesResponse
		err  error
	}{
		{name: "success", out: labelsResp("shared")},
		{name: "empty"},
		{name: "error", err: loadErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &aggregatesCache{ttl: time.Hour, entries: map[string]*aggregatesEntry{}}
			const requests = 20
			var calls atomic.Int32
			started, release := make(chan struct{}), make(chan struct{})
			start := sync.OnceFunc(func() { close(started) })
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			load := func(context.Context) (AggregatesResponse, error) {
				calls.Add(1)
				start()
				<-release
				return tc.out, tc.err
			}
			results := make(chan aggregatesResult, requests)
			request := func(ctx context.Context) {
				out, err := c.get(ctx, "reader@example.com", load)
				results <- aggregatesResult{out, err}
			}
			go request(context.Background())
			awaitAggregate(t, started)
			waiting := make(chan struct{}, requests-1)
			for range requests - 1 {
				go request(aggregatesWaitingContext{Context: context.Background(), waiting: waiting})
			}
			for range requests - 1 {
				awaitAggregate(t, waiting)
			}
			unblock()
			for range requests {
				got := awaitAggregate(t, results)
				if got.err != tc.err || !reflect.DeepEqual(got.out, tc.out) {
					t.Fatalf("shared result = %+v, %v; want %+v, %v", got.out, got.err, tc.out, tc.err)
				}
			}
			if n := calls.Load(); n != 1 {
				t.Fatalf("cold load calls = %d, want 1", n)
			}
			if len(c.loading) != 0 {
				t.Fatal("finished load is still in flight")
			}
			if tc.err != nil && len(c.entries) != 0 {
				t.Fatal("shared error was cached")
			}
			got, err := c.get(context.Background(), "reader@example.com", func(context.Context) (AggregatesResponse, error) {
				calls.Add(1)
				return labelsResp("retry"), nil
			})
			want, wantCalls := tc.out, int32(1)
			if tc.err != nil {
				want, wantCalls = labelsResp("retry"), 2
			}
			if err != nil || !reflect.DeepEqual(got, want) || calls.Load() != wantCalls {
				t.Fatalf("next request = %+v, %v, calls = %d", got, err, calls.Load())
			}
		})
	}
}

func TestAggregatesCache_CanceledWaiterDoesNotCancelLoad(t *testing.T) {
	c := &aggregatesCache{ttl: time.Hour, entries: map[string]*aggregatesEntry{}}
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	loaded := make(chan aggregatesResult, 1)
	load := func(context.Context) (AggregatesResponse, error) {
		close(started)
		<-release
		return labelsResp("loaded"), nil
	}
	go func() {
		out, err := c.get(context.Background(), "reader@example.com", load)
		loaded <- aggregatesResult{out, err}
	}()
	awaitAggregate(t, started)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	waiting := make(chan struct{}, 1)
	waiter := make(chan error, 1)
	go func() {
		_, err := c.get(aggregatesWaitingContext{Context: ctx, waiting: waiting}, "reader@example.com", load)
		waiter <- err
	}()
	awaitAggregate(t, waiting)
	cancel()
	if err := awaitAggregate(t, waiter); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled waiter = %v", err)
	}
	unblock()
	got := awaitAggregate(t, loaded)
	if got.err != nil || got.out.Labels[0].Label != "loaded" {
		t.Fatalf("shared load = %+v, %v", got.out, got.err)
	}
}

func TestAggregatesCache_WarmPopulatesWithoutBlocking(t *testing.T) {
	c := &aggregatesCache{ttl: time.Hour, entries: map[string]*aggregatesEntry{}}
	started, returned, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var calls atomic.Int32
	go func() {
		c.warm(context.Background(), "", func(ctx context.Context) (AggregatesResponse, error) {
			calls.Add(1)
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > aggregatesRefreshTimeout {
				t.Error("warm load has no bounded deadline")
			}
			close(started)
			<-release
			return labelsResp("warmed"), nil
		})
		close(returned)
	}()
	awaitAggregate(t, returned)
	awaitAggregate(t, started)
	unblock()
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		_, warm := c.entries[""]
		c.mu.Unlock()
		if warm {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("warm load did not populate cache")
		}
		time.Sleep(5 * time.Millisecond)
	}
	got, err := c.get(context.Background(), "", func(context.Context) (AggregatesResponse, error) {
		calls.Add(1)
		return labelsResp("unexpected"), nil
	})
	if err != nil || got.Labels[0].Label != "warmed" || calls.Load() != 1 {
		t.Fatalf("warmed request = %+v, %v, calls = %d", got, err, calls.Load())
	}
}

func TestAggregatesCache_CanceledLeaderDoesNotCancelSharedLoad(t *testing.T) {
	c := &aggregatesCache{ttl: time.Hour, entries: map[string]*aggregatesEntry{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var calls atomic.Int32
	load := func(ctx context.Context) (AggregatesResponse, error) {
		calls.Add(1)
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > aggregatesRefreshTimeout {
			t.Error("shared load has no bounded deadline")
		}
		close(started)
		select {
		case <-release:
			return labelsResp("shared"), nil
		case <-ctx.Done():
			return AggregatesResponse{}, ctx.Err()
		}
	}
	leader := make(chan aggregatesResult, 1)
	go func() {
		out, err := c.get(ctx, "reader@example.com", load)
		leader <- aggregatesResult{out, err}
	}()
	awaitAggregate(t, started)
	waiting := make(chan struct{}, 1)
	waiter := make(chan aggregatesResult, 1)
	go func() {
		out, err := c.get(aggregatesWaitingContext{Context: context.Background(), waiting: waiting}, "reader@example.com", load)
		waiter <- aggregatesResult{out, err}
	}()
	awaitAggregate(t, waiting)
	cancel()
	if got := awaitAggregate(t, leader); !errors.Is(got.err, context.Canceled) {
		t.Fatalf("disconnected leader = %+v, %v", got.out, got.err)
	}
	unblock()
	if got := awaitAggregate(t, waiter); got.err != nil || !reflect.DeepEqual(got.out, labelsResp("shared")) {
		t.Fatalf("connected waiter = %+v, %v", got.out, got.err)
	}
	got, err := c.get(context.Background(), "reader@example.com", func(context.Context) (AggregatesResponse, error) {
		calls.Add(1)
		return labelsResp("unexpected"), nil
	})
	if err != nil || !reflect.DeepEqual(got, labelsResp("shared")) || calls.Load() != 1 {
		t.Fatalf("cached shared result = %+v, %v, calls = %d", got, err, calls.Load())
	}
}

func TestAggregatesCache_FailedWarmDoesNotCache(t *testing.T) {
	c := &aggregatesCache{ttl: time.Hour, entries: map[string]*aggregatesEntry{}}
	started := make(chan struct{})
	c.warm(context.Background(), "", func(context.Context) (AggregatesResponse, error) {
		close(started)
		return AggregatesResponse{}, errors.New("warm query failed")
	})
	awaitAggregate(t, started)
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		pending := len(c.loading) > 0
		cached := len(c.entries) > 0
		c.mu.Unlock()
		if !pending {
			if cached {
				t.Fatal("failed warm was cached")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("failed warm did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	got, err := c.get(context.Background(), "", func(context.Context) (AggregatesResponse, error) {
		return labelsResp("retry"), nil
	})
	if err != nil || got.Labels[0].Label != "retry" {
		t.Fatalf("request after failed warm = %+v, %v", got, err)
	}
}

func TestAggregatesCache_PanickingLoadReleasesWaitersAndRetries(t *testing.T) {
	c := &aggregatesCache{ttl: time.Hour, entries: map[string]*aggregatesEntry{}}
	const requests = 10
	started, release := make(chan struct{}), make(chan struct{})
	start := sync.OnceFunc(func() { close(started) })
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var calls atomic.Int32
	load := func(context.Context) (AggregatesResponse, error) {
		calls.Add(1)
		start()
		<-release
		panic("query panic")
	}
	results := make(chan aggregatesResult, requests)
	request := func(ctx context.Context) {
		out, err := c.get(ctx, "reader@example.com", load)
		results <- aggregatesResult{out, err}
	}
	go request(context.Background())
	awaitAggregate(t, started)
	waiting := make(chan struct{}, requests-1)
	for range requests - 1 {
		go request(aggregatesWaitingContext{Context: context.Background(), waiting: waiting})
	}
	for range requests - 1 {
		awaitAggregate(t, waiting)
	}
	unblock()
	var sharedErr error
	for range requests {
		got := awaitAggregate(t, results)
		if got.err == nil || !strings.Contains(got.err.Error(), "query panic") || !reflect.DeepEqual(got.out, AggregatesResponse{}) {
			t.Fatalf("panic result = %+v, %v", got.out, got.err)
		}
		if sharedErr != nil && got.err != sharedErr {
			t.Fatal("panic error was not shared")
		}
		sharedErr = got.err
	}
	if calls.Load() != 1 || len(c.loading) != 0 || len(c.entries) != 0 {
		t.Fatalf("panic state: calls = %d, loading = %d, entries = %d", calls.Load(), len(c.loading), len(c.entries))
	}
	got, err := c.get(context.Background(), "reader@example.com", func(context.Context) (AggregatesResponse, error) {
		calls.Add(1)
		return labelsResp("retry"), nil
	})
	if err != nil || !reflect.DeepEqual(got, labelsResp("retry")) || calls.Load() != 2 {
		t.Fatalf("retry after panic = %+v, %v, calls = %d", got, err, calls.Load())
	}
}
