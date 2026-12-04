package artifacts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/angellist/arti-oss/internal/auth"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

// ScopeTypeCount mirrors pgstore.ScopeTypeCount on the wire.
type ScopeTypeCount struct {
	Type  string `json:"type"`
	Count int64  `json:"count"`
}

// ScopeCount mirrors pgstore.ScopeCount on the wire.
type ScopeCount struct {
	Scope string `json:"scope"`
	Count int64  `json:"count"`
}

// LabelCount mirrors pgstore.LabelCount on the wire.
type LabelCount struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// ContentTypeCount mirrors pgstore.ContentTypeCount on the wire.
type ContentTypeCount struct {
	ContentType string `json:"content_type"`
	Count       int64  `json:"count"`
}

// AggregatesResponse is the body of GET /api/artifacts/aggregates.
type AggregatesResponse struct {
	ScopeTypes   []ScopeTypeCount   `json:"scope_types"`
	Scopes       []ScopeCount       `json:"scopes"`
	Labels       []LabelCount       `json:"labels"`
	ContentTypes []ContentTypeCount `json:"content_types"`
	MyLabels     []LabelCount       `json:"my_labels"`
}

// aggregatesCacheTTL is how old an entry may get before a request kicks off
// a background refresh. Expired entries are still served while it runs.
const aggregatesCacheTTL = 60 * time.Second

// aggregatesRefreshTimeout bounds a background refresh, which has no request
// deadline of its own.
const aggregatesRefreshTimeout = 30 * time.Second

type aggregatesEntry struct {
	at         time.Time
	cached     AggregatesResponse
	refreshing bool
}

type aggregatesLoad struct {
	done chan struct{}
	out  AggregatesResponse
	err  error
}

// aggregatesCache is keyed per caller because aggregates depend on what the
// caller can read; a single shared slot would leak labels across users.
// Process-local, so each pod keeps its own copy.
type aggregatesCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	entries map[string]*aggregatesEntry
	loading map[string]*aggregatesLoad
}

var aggCache = &aggregatesCache{ttl: aggregatesCacheTTL, entries: map[string]*aggregatesEntry{}}

// myLabelsCache holds only MyLabels, keyed by signed-in email, so the
// histograms above stay shared across admins.
var myLabelsCache = &aggregatesCache{ttl: aggregatesCacheTTL, entries: map[string]*aggregatesEntry{}}

// get returns the cached value for caller whenever one exists, however old.
// A stale entry triggers one background reload; only a caller with no entry
// at all waits on load.
func (c *aggregatesCache) get(ctx context.Context, caller string, load func(context.Context) (AggregatesResponse, error)) (AggregatesResponse, error) {
	c.mu.Lock()
	if e, ok := c.entries[caller]; ok {
		if !e.refreshing && time.Since(e.at) >= c.ttl {
			e.refreshing = true
			go c.refresh(context.WithoutCancel(ctx), caller, load)
		}
		out := e.cached
		c.mu.Unlock()
		return out, nil
	}
	pending := c.loading[caller]
	if pending == nil {
		if c.loading == nil {
			c.loading = make(map[string]*aggregatesLoad)
		}
		pending = &aggregatesLoad{done: make(chan struct{})}
		c.loading[caller] = pending
		go c.loadCold(context.WithoutCancel(ctx), caller, load, pending)
	}
	c.mu.Unlock()
	select {
	case <-pending.done:
		return pending.out, pending.err
	case <-ctx.Done():
		return AggregatesResponse{}, ctx.Err()
	}
}

func (c *aggregatesCache) loadCold(ctx context.Context, caller string, load func(context.Context) (AggregatesResponse, error), pending *aggregatesLoad) {
	ctx, cancel := context.WithTimeout(ctx, aggregatesRefreshTimeout)
	defer cancel()
	var out AggregatesResponse
	var err error
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("aggregates load panicked: %v", p)
			slog.Error("aggregates cold load panicked", "err", err, "stack", string(debug.Stack()))
		}
		if err != nil {
			out = AggregatesResponse{}
		}
		c.mu.Lock()
		if err == nil {
			if c.entries == nil {
				c.entries = make(map[string]*aggregatesEntry)
			}
			c.entries[caller] = &aggregatesEntry{at: time.Now(), cached: out}
		}
		pending.out, pending.err = out, err
		delete(c.loading, caller)
		close(pending.done)
		c.mu.Unlock()
	}()
	out, err = load(ctx)
}

func (c *aggregatesCache) warm(ctx context.Context, caller string, load func(context.Context) (AggregatesResponse, error)) {
	go func() {
		ctx, cancel := context.WithTimeout(ctx, aggregatesRefreshTimeout)
		defer cancel()
		if _, err := c.get(ctx, caller, load); err != nil {
			slog.Warn("aggregates cache warm-up failed", "err", err)
		}
	}()
}

func (c *aggregatesCache) refresh(ctx context.Context, caller string, load func(context.Context) (AggregatesResponse, error)) {
	ctx, cancel := context.WithTimeout(ctx, aggregatesRefreshTimeout)
	defer cancel()
	out, err := load(ctx)
	if err != nil {
		slog.Warn("aggregates background refresh failed", "err", err)
		c.mu.Lock()
		if e, ok := c.entries[caller]; ok {
			e.refreshing = false
		}
		c.mu.Unlock()
		return
	}
	c.store(caller, out)
}

func (c *aggregatesCache) store(caller string, out AggregatesResponse) {
	c.mu.Lock()
	c.entries[caller] = &aggregatesEntry{at: time.Now(), cached: out}
	c.mu.Unlock()
}

// myLabelsLimit is how many of the caller's own labels the sidebar shows.
const myLabelsLimit = 20

// WarmAggregates loads the shared admin histograms without blocking startup.
// Caller-specific histograms and labels are populated on demand.
func (s *Service) WarmAggregates(ctx context.Context) {
	aggCache.warm(ctx, "", func(ctx context.Context) (AggregatesResponse, error) {
		return s.loadAggregates(ctx, "")
	})
}

// Aggregates returns label/scope histograms restricted to artifacts
// `caller` can read. Admins should pass "" so the filter is bypassed
// and the global histogram is returned. `me` is the signed-in email and
// fills MyLabels.
func (s *Service) Aggregates(ctx context.Context, caller, me string) (AggregatesResponse, error) {
	out, err := aggCache.get(ctx, caller, func(ctx context.Context) (AggregatesResponse, error) {
		return s.loadAggregates(ctx, caller)
	})
	if err != nil {
		return AggregatesResponse{}, err
	}
	out.MyLabels = []LabelCount{}
	if me == "" {
		return out, nil
	}
	mine, err := myLabelsCache.get(ctx, me, func(ctx context.Context) (AggregatesResponse, error) {
		return s.loadMyLabels(ctx, me)
	})
	if err != nil {
		return AggregatesResponse{}, err
	}
	out.MyLabels = mine.MyLabels
	return out, nil
}

func (s *Service) loadMyLabels(ctx context.Context, me string) (AggregatesResponse, error) {
	rows, err := s.store.CreatorLabels(ctx, me, myLabelsLimit)
	if err != nil {
		return AggregatesResponse{}, err
	}
	out := AggregatesResponse{MyLabels: make([]LabelCount, 0, len(rows))}
	for _, r := range rows {
		out.MyLabels = append(out.MyLabels, LabelCount{Label: r.Label, Count: r.Count})
	}
	return out, nil
}

func (s *Service) loadAggregates(ctx context.Context, caller string) (AggregatesResponse, error) {
	res, err := s.store.Aggregates(ctx, pgstore.AggregatesInput{
		// 30 to feed the sidebar's top-30 labels list; scopes are sliced
		// to a handful in the UI, so the extra rows are harmless.
		Limit:       30,
		CallerEmail: caller,
	})
	if err != nil {
		return AggregatesResponse{}, err
	}
	out := AggregatesResponse{
		ScopeTypes:   make([]ScopeTypeCount, 0, len(res.ScopeTypes)),
		Scopes:       make([]ScopeCount, 0, len(res.Scopes)),
		Labels:       make([]LabelCount, 0, len(res.Labels)),
		ContentTypes: make([]ContentTypeCount, 0, len(res.ContentTypes)),
	}
	for _, r := range res.ScopeTypes {
		out.ScopeTypes = append(out.ScopeTypes, ScopeTypeCount{Type: r.Type, Count: r.Count})
	}
	for _, r := range res.Scopes {
		out.Scopes = append(out.Scopes, ScopeCount{Scope: r.Scope, Count: r.Count})
	}
	for _, r := range res.Labels {
		out.Labels = append(out.Labels, LabelCount{Label: r.Label, Count: r.Count})
	}
	for _, r := range res.ContentTypes {
		out.ContentTypes = append(out.ContentTypes, ContentTypeCount{ContentType: r.ContentType, Count: r.Count})
	}

	return out, nil
}

func (s *Service) httpAggregates(w http.ResponseWriter, r *http.Request) {
	caller, err := s.callerForList(r.Context())
	if err != nil {
		writeAggregatesError(w, r, err)
		return
	}
	res, err := s.Aggregates(r.Context(), caller, auth.EmailFromContext(r.Context()))
	if err != nil {
		writeAggregatesError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeAggregatesError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.DeadlineExceeded) {
		logRequestFailure(r, slog.LevelWarn, err)
		writeError(w, http.StatusServiceUnavailable, "timeout", "aggregates request timed out")
		return
	}
	writeInternal(w, r, err)
}

// browseFacets are the facet keys the Browse page may request — validated
// here before ever reaching pgstore.BrowseAggregates.
var browseFacets = map[string]bool{
	"type": true, "label": true, "scope": true, "content_type": true,
	// "owner" is special: counts are unfiltered (all artifacts by that email)
	// so visitors can see who creates what in aggregate, but the click-through
	// to the catalog naturally applies access filtering — only artifacts the
	// viewer can read are returned there.
	"owner": true, "creator": true,
}

// BrowseValueCount mirrors pgstore.BrowseValueCount on the wire.
type BrowseValueCount struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// BrowseAggregatesResponse is the body of GET /api/artifacts/aggregates/browse.
type BrowseAggregatesResponse struct {
	Values []BrowseValueCount `json:"values"`
	Total  int64              `json:"total"`
}

// clampBrowsePageSize caps page_size at pgstore.BrowseAggregates' own no-op
// threshold (a Limit >500 there silently resets to 50, same pattern as
// List). Clamping here — before Offset is computed from pageSize — keeps
// the two in agreement; otherwise a page_size >500 makes Offset assume a
// far larger window than the Limit that actually reaches Postgres, and most
// rows in between are never returned on any page.
func clampBrowsePageSize(n int32) int32 {
	if n > 500 {
		return 500
	}
	return n
}

// httpBrowseAggregates serves the Browse page: every distinct value for one
// facet, paged and sorted. Unlike httpAggregates (fixed top-N, 60s-cached
// for the sidebar's frequent polling), this is uncached — the Browse page is
// visited far less often and its result varies by facet/sort/page, which
// would make a correct cache key as large as the query itself.
func (s *Service) httpBrowseAggregates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	facet := q.Get("facet")
	if !browseFacets[facet] {
		writeError(w, http.StatusBadRequest, "bad_request",
			"facet must be one of: type, label, scope, content_type, owner, creator")
		return
	}
	pageSize := int32(50)
	if v := q.Get("page_size"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			pageSize = int32(n)
		}
	}
	pageSize = clampBrowsePageSize(pageSize)
	page := 1
	if v := q.Get("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			page = n
		}
	}

	caller, err := s.callerForList(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// The "owner" facet shows counts across ALL artifacts regardless of who
	// the viewer is: the intent is "how many artifacts does this person own in
	// total". The click-through to the catalog filters by access normally, so
	// a viewer only sees the subset they can actually read. Every other facet
	// still respects the per-caller access filter.
	browseCallerEmail := caller
	if facet == "owner" || facet == "creator" {
		browseCallerEmail = ""
	}
	res, err := s.store.BrowseAggregates(r.Context(), pgstore.BrowseAggregatesInput{
		Facet:       facet,
		Sort:        q.Get("sort"),
		Dir:         q.Get("dir"),
		Limit:       pageSize,
		Offset:      int32(page-1) * pageSize,
		CallerEmail: browseCallerEmail,
		AllVersions: q.Get("versions") == "all",
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := BrowseAggregatesResponse{Values: make([]BrowseValueCount, 0, len(res.Values)), Total: res.Total}
	for _, v := range res.Values {
		out.Values = append(out.Values, BrowseValueCount{Value: v.Value, Count: v.Count})
	}
	writeJSON(w, http.StatusOK, out)
}
