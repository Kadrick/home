-- name: PublishMedia :exec
INSERT INTO public_media (media_id, published_at, width, height)
VALUES (?, ?, ?, ?)
ON CONFLICT (media_id) DO UPDATE SET width = excluded.width, height = excluded.height;

-- name: UnpublishMedia :exec
DELETE FROM public_media WHERE media_id = ?;

-- name: GetPublicMedia :one
SELECT * FROM public_media WHERE media_id = ?;

-- name: ListPublicMedia :many
SELECT * FROM public_media
WHERE CAST(sqlc.narg('cursor_published') AS TEXT) IS NULL
   OR published_at < sqlc.narg('cursor_published')
   OR (published_at = sqlc.narg('cursor_published') AND media_id < sqlc.narg('cursor_id'))
ORDER BY published_at DESC, media_id DESC
LIMIT sqlc.arg('limit');
