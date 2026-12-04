-- name: CreateThread :one
INSERT INTO comment_threads (thread_id, artifact_id, anchor, created_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetThread :one
SELECT * FROM comment_threads WHERE thread_id = $1;

-- name: ListThreadsByArtifact :many
SELECT * FROM comment_threads
WHERE artifact_id = $1
AND (sqlc.arg(include_resolved)::boolean OR status <> 'resolved')
ORDER BY created_at;

-- name: ListCommentsByThreads :many
SELECT c.* FROM comments c
WHERE c.thread_id = ANY(sqlc.arg(thread_ids)::uuid[]) AND c.deleted_at IS NULL
ORDER BY c.created_at;

-- name: ListCommentsByThread :many
SELECT * FROM comments
WHERE thread_id = $1 AND deleted_at IS NULL
ORDER BY created_at;

-- name: AddComment :one
INSERT INTO comments (comment_id, thread_id, author, body, author_name, author_picture, source)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: SetThreadStatus :execrows
UPDATE comment_threads
SET status = $2, resolved_by = $3, resolved_at = $4
WHERE thread_id = $1;

-- name: GetComment :one
SELECT * FROM comments WHERE comment_id = $1;

-- name: DeleteComment :execrows
UPDATE comments SET deleted_at = now()
WHERE comment_id = $1 AND deleted_at IS NULL;

-- name: CountLiveComments :one
SELECT COUNT(*) FROM comments WHERE thread_id = $1 AND deleted_at IS NULL;

-- name: UpdateComment :one
UPDATE comments SET body = $2, edited_at = now()
WHERE comment_id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: DeleteThread :execrows
DELETE FROM comment_threads WHERE thread_id = $1;
