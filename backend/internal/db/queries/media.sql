-- name: CreateMedia :exec
INSERT INTO media (id, name, mime_type, type, size, sha256, path, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMedia :one
SELECT * FROM media WHERE id = ?;

-- name: ListMedia :many
SELECT * FROM media
WHERE (type = sqlc.narg('type') OR sqlc.narg('type') IS NULL)
  AND (id < sqlc.narg('cursor') OR sqlc.narg('cursor') IS NULL)
ORDER BY id DESC
LIMIT sqlc.arg('limit');

-- name: DeleteMedia :execrows
DELETE FROM media WHERE id = ?;

-- name: SetMediaSource :exec
UPDATE media SET source_id = ?, edit_recipe = ? WHERE id = ?;
