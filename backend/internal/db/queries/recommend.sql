-- name: RandomMedia :one
SELECT * FROM media
WHERE type = sqlc.arg('kind')
  AND (sqlc.arg('any_mime') OR mime_type IN (sqlc.slice('mimes')))
  AND id NOT IN (sqlc.slice('exclude'))
ORDER BY RANDOM()
LIMIT 1;
