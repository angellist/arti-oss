package pgstore

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	sqlc "github.com/angellist/arti-oss/gen/sqlc"
)

// VersionsPage returns at most limit+1 accessible, live metadata rows.
// An empty caller means the service has resolved MANAGE_ARTIFACTS.
func (s *Store) VersionsPage(ctx context.Context, slug, caller string, groups []string, limit int, before *int32) ([]sqlc.Artifact, error) {
	blocked, err := s.BlockedSlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if blocked {
		return []sqlc.Artifact{}, nil
	}
	where := []string{"named_slug = $1", "deleted_at IS NULL"}
	args := []any{slug}
	if before != nil {
		args = append(args, *before)
		where = append(where, fmt.Sprintf("version < $%d", len(args)))
	}
	where, args = appendReadACL(where, args, caller, groups)
	args = append(args, limit+1)
	query := `SELECT artifact_id, artifact_type, named_slug, version, title,
		description, content_type, size_bytes, sha256, creator, written_via,
		written_via_name, asserted_by, scopes, labels, allowed_access, allowed_write,
		comments_enabled, metadata, created_at, modified_at, deleted_at, write_origin
		FROM artifacts WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(" ORDER BY version DESC LIMIT $%d", len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByNameLax[sqlc.Artifact])
}
