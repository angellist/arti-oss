package pgstore

import (
	"context"
	"strings"
	"sync"
)

type metadataAuthorityKey struct{}

type metadataAuthority struct {
	store       *Store
	caller      string
	slug        string
	owner       func() (string, error)
	groups      func() ([]string, error)
	permissions func() (map[string]struct{}, error)
}

// WithMetadataAuthority reuses authority lookups across the read gate and
// capability flags of one artifact metadata read. Keep the returned context
// local to that read; mutations must resolve authority afresh.
func (s *Store) WithMetadataAuthority(ctx context.Context, caller, slug string) context.Context {
	caller = strings.ToLower(strings.TrimSpace(caller))
	a := &metadataAuthority{store: s, caller: caller, slug: slug}
	a.owner = sync.OnceValues(func() (string, error) {
		return slugOwner(ctx, s.pool, slug)
	})
	a.groups = sync.OnceValues(func() ([]string, error) {
		return s.callerGroups(ctx, caller)
	})
	scoped := context.WithValue(ctx, metadataAuthorityKey{}, a)
	a.permissions = sync.OnceValues(func() (map[string]struct{}, error) {
		return s.EffectivePermissions(scoped, caller)
	})
	return scoped
}

func (s *Store) metadataAuthority(ctx context.Context) *metadataAuthority {
	a, _ := ctx.Value(metadataAuthorityKey{}).(*metadataAuthority)
	if a == nil || a.store != s {
		return nil
	}
	return a
}
