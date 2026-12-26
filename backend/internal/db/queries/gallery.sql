-- name: PublishMedia :exec
INSERT INTO public_media (media_id, published_at, width, height)
VALUES (?, ?, ?, ?)
ON CONFLICT (media_id) DO UPDATE SET width = excluded.width, height = excluded.height;

-- name: UnpublishMedia :exec
DELETE FROM public_media WHERE media_id = ?;

-- name: GetPublicMedia :one
SELECT * FROM public_media WHERE media_id = ?;

-- name: ListPublicMedia :many
-- Newest capture first (sort_at falls back to upload time).
SELECT sqlc.embed(p) FROM public_media p
JOIN media m ON m.id = p.media_id
WHERE CAST(sqlc.narg('cursor_sort') AS TEXT) IS NULL
   OR m.sort_at < sqlc.narg('cursor_sort')
   OR (m.sort_at = sqlc.narg('cursor_sort') AND m.id < sqlc.narg('cursor_id'))
ORDER BY m.sort_at DESC, m.id DESC
LIMIT sqlc.arg('limit');
