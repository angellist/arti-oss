// Package cataloglog collects diagnostics for the catalog access log.
package cataloglog

import (
	"context"
	"log/slog"
	"time"
)

type entryKey struct{}

type Entry struct {
	shape  []slog.Attr
	phases []slog.Attr
}

func WithEntry(ctx context.Context) (context.Context, *Entry) {
	e := &Entry{}
	return context.WithValue(ctx, entryKey{}, e), e
}

func FromContext(ctx context.Context) *Entry {
	e, _ := ctx.Value(entryKey{}).(*Entry)
	return e
}

func (e *Entry) SetShape(shape []slog.Attr) {
	e.shape = shape
}

// Phase returns a function that records the elapsed time when called.
func (e *Entry) Phase(name string) func() {
	if e == nil {
		return func() {}
	}
	start := time.Now()
	return func() {
		ms := float64(time.Since(start).Microseconds()) / 1000
		e.phases = append(e.phases, slog.Float64(name, ms))
	}
}

func (e *Entry) Attr() slog.Attr {
	if e == nil || len(e.shape) == 0 {
		return slog.Attr{}
	}
	return slog.GroupAttrs("catalog", append(e.shape, e.phases...)...)
}
