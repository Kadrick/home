-- name: RandomMedia :one
-- Named params must come before the slices: sqlc numbers them (?N) and slices expand in place.
SELECT * FROM media
WHERE type = sqlc.arg('kind')
  AND (sqlc.narg('person') IS NULL OR media.id IN (SELECT media_id FROM media_people WHERE person_id = sqlc.narg('person')))
  AND (sqlc.narg('tag') IS NULL OR media.id IN (
        SELECT mt.media_id FROM media_tags mt JOIN tags t ON t.id = mt.tag_id
        WHERE mt.source != 'rejected' AND (t.id = sqlc.narg('tag') OR t.parent_id = sqlc.narg('tag'))))
  AND (sqlc.arg('any_mime') OR mime_type IN (sqlc.slice('mimes')))
  AND media.id NOT IN (sqlc.slice('exclude'))
ORDER BY RANDOM()
LIMIT 1;
