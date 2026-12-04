package artifacts

import (
	"log/slog"

	"github.com/angellist/arti-oss/internal/paging"
	"github.com/angellist/arti-oss/internal/store/pgstore"
)

func catalogShape(in pgstore.ListInput) []slog.Attr {
	orderBy := in.OrderBy
	if !pgstore.IsSortKey(orderBy) {
		orderBy = "created"
		if in.OnlyArchived {
			orderBy = "archived"
		}
	}
	total := "exact"
	switch {
	case in.CountOnly:
		total = "only"
	case in.SkipTotal:
		total = "skip"
	}

	keys := []string{}
	for _, filter := range []struct {
		key    string
		active bool
	}{
		{"access", in.Access != nil},
		{"archived", in.IncludeArchived || in.OnlyArchived},
		{"creator", in.Creator != nil},
		{"label", len(in.Labels) > 0},
		{"owner", in.Owner != nil},
		{"scope", in.Scope != nil},
		{"slug", in.Slug != nil},
		{"type", in.ArtifactType != nil || in.ContentType != nil},
		{"via", in.WrittenVia != nil},
	} {
		if filter.active {
			keys = append(keys, filter.key)
		}
	}
	return []slog.Attr{
		slog.String("order_by", orderBy),
		slog.String("total", total),
		slog.Any("filter_keys", keys),
		slog.Int("limit", int(paging.ClampLimit(in.Limit))),
		slog.Bool("has_offset", in.Offset > 0),
		slog.Bool("latest_per_slug", in.LatestPerSlug),
	}
}
