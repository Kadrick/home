-- name: RandomMedia :one
SELECT * FROM media
WHERE type = sqlc.arg('kind')
  AND id NOT IN (sqlc.slice('exclude'))
ORDER BY RANDOM()
LIMIT 1;
