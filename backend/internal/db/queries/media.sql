-- name: CreateMedia :exec
INSERT INTO media (id, name, mime_type, type, size, sha256, path, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMedia :one
SELECT * FROM media WHERE id = ?;

-- name: ListMedia :many
-- Newest upload first.
SELECT * FROM media
WHERE (type = sqlc.narg('type') OR sqlc.narg('type') IS NULL)
  AND (sqlc.narg('device') IS NULL OR device_key = sqlc.narg('device') OR (sqlc.narg('device') = '' AND device_key IS NULL))
  AND (sort_at >= sqlc.narg('range_from') OR sqlc.narg('range_from') IS NULL)
  AND (sort_at < sqlc.narg('range_until') OR sqlc.narg('range_until') IS NULL)
  AND (sqlc.narg('person') IS NULL OR media.id IN (SELECT media_id FROM media_people WHERE person_id = sqlc.narg('person')))
  AND (sqlc.narg('tag') IS NULL OR media.id IN (
        SELECT mt.media_id FROM media_tags mt JOIN tags t ON t.id = mt.tag_id
        WHERE mt.source != 'rejected' AND (t.id = sqlc.narg('tag') OR t.parent_id = sqlc.narg('tag'))))
  AND (media.id < sqlc.narg('cursor') OR sqlc.narg('cursor') IS NULL)
ORDER BY id DESC
LIMIT sqlc.arg('limit');

-- name: ListMediaByTaken :many
-- Newest capture first (sort_at falls back to upload time).
SELECT * FROM media
WHERE (type = sqlc.narg('type') OR sqlc.narg('type') IS NULL)
  AND (sqlc.narg('device') IS NULL OR device_key = sqlc.narg('device') OR (sqlc.narg('device') = '' AND device_key IS NULL))
  AND (sort_at >= sqlc.narg('range_from') OR sqlc.narg('range_from') IS NULL)
  AND (sort_at < sqlc.narg('range_until') OR sqlc.narg('range_until') IS NULL)
  AND (sqlc.narg('person') IS NULL OR media.id IN (SELECT media_id FROM media_people WHERE person_id = sqlc.narg('person')))
  AND (sqlc.narg('tag') IS NULL OR media.id IN (
        SELECT mt.media_id FROM media_tags mt JOIN tags t ON t.id = mt.tag_id
        WHERE mt.source != 'rejected' AND (t.id = sqlc.narg('tag') OR t.parent_id = sqlc.narg('tag'))))
  AND (sqlc.narg('cursor_sort') IS NULL
       OR sort_at < sqlc.narg('cursor_sort')
       OR (sort_at = sqlc.narg('cursor_sort') AND media.id < sqlc.narg('cursor_id')))
ORDER BY sort_at DESC, id DESC
LIMIT sqlc.arg('limit');

-- name: DeleteMedia :execrows
DELETE FROM media WHERE id = ?;

-- name: SetMediaSource :exec
UPDATE media SET source_id = ?, edit_recipe = ? WHERE id = ?;

-- name: UpdateMediaMetadata :exec
UPDATE media
SET taken_at = ?, taken_offset = ?, camera_make = ?, camera_model = ?, device_key = ?,
    lens_model = ?, width = ?, height = ?, orientation = ?, iso = ?, exposure_time = ?,
    f_number = ?, focal_length = ?, gps_lat = ?, gps_lon = ?, sort_at = ?, meta_version = ?
WHERE id = ?;

-- name: ListMediaNeedingMetadata :many
SELECT * FROM media
WHERE meta_version < sqlc.arg('version') AND id > sqlc.arg('after')
ORDER BY id
LIMIT sqlc.arg('limit');

-- name: ListDevices :many
-- One row per device; device_key NULL = unknown device.
SELECT device_key,
       MAX(camera_make)  AS camera_make,
       MAX(camera_model) AS camera_model,
       COUNT(*)          AS count,
       CAST(MIN(sort_at) AS TEXT) AS first_at,
       CAST(MAX(sort_at) AS TEXT) AS last_at
FROM media
WHERE (type = sqlc.narg('type') OR sqlc.narg('type') IS NULL)
GROUP BY device_key
ORDER BY last_at DESC;

-- name: ListPeriods :many
-- prefix_len 4 = year, 7 = month, 10 = day.
SELECT CAST(substr(sort_at, 1, sqlc.arg('prefix_len')) AS TEXT) AS period,
       COUNT(*)     AS count,
       CAST(MAX(sort_at) AS TEXT) AS last_at
FROM media
WHERE (type = sqlc.narg('type') OR sqlc.narg('type') IS NULL)
  AND (sqlc.narg('device') IS NULL OR device_key = sqlc.narg('device') OR (sqlc.narg('device') = '' AND device_key IS NULL))
  AND (substr(sort_at, 1, sqlc.arg('prefix_len')) < sqlc.narg('cursor') OR sqlc.narg('cursor') IS NULL)
GROUP BY period
ORDER BY period DESC
LIMIT sqlc.arg('limit');

-- name: CoverMedia :one
-- Latest image in range, else latest media.
SELECT id FROM media
WHERE (type = sqlc.narg('type') OR sqlc.narg('type') IS NULL)
  AND (sqlc.narg('device') IS NULL OR device_key = sqlc.narg('device') OR (sqlc.narg('device') = '' AND device_key IS NULL))
  AND (sort_at >= sqlc.narg('range_from') OR sqlc.narg('range_from') IS NULL)
  AND (sort_at < sqlc.narg('range_until') OR sqlc.narg('range_until') IS NULL)
ORDER BY (type = 'image') DESC, sort_at DESC, id DESC
LIMIT 1;

-- name: ListOnThisDay :many
-- Same month-day ('MM-DD') in earlier years.
SELECT * FROM media
WHERE substr(sort_at, 6, 5) = sqlc.arg('month_day')
  AND sort_at < sqlc.arg('before')
  AND (type = sqlc.narg('type') OR sqlc.narg('type') IS NULL)
ORDER BY sort_at DESC, id DESC
LIMIT sqlc.arg('limit');

-- name: ListEditPairs :many
-- Edits with their sources (training data for auto adjust), oldest edit first.
SELECT e.id AS edit_id, e.edit_recipe,
       s.id AS source_id, s.name AS source_name, s.mime_type AS source_mime_type,
       s.type AS source_type, s.path AS source_path
FROM media e
JOIN media s ON s.id = e.source_id
WHERE e.edit_recipe IS NOT NULL
ORDER BY e.id;

-- name: MediaTotals :many
-- Count and bytes per type, for the server status page.
SELECT type, COUNT(*) AS count, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes
FROM media
GROUP BY type
ORDER BY type;

-- name: ListMediaByNames :many
-- Newest first.
SELECT * FROM media
WHERE name IN (sqlc.slice('names'))
ORDER BY id DESC;

-- name: MoveMediaCaption :exec
UPDATE media
SET caption = (SELECT old.caption FROM media old WHERE old.id = sqlc.arg('old_id'))
WHERE media.id = sqlc.arg('new_id');

-- name: MoveMediaPeople :exec
UPDATE media_people SET media_id = sqlc.arg('new_id') WHERE media_id = sqlc.arg('old_id');

-- name: MoveMediaTags :exec
-- Rejected tags move too, so they do not come back after the new file is analyzed.
UPDATE media_tags SET media_id = sqlc.arg('new_id') WHERE media_id = sqlc.arg('old_id');

-- name: MoveMediaSource :exec
-- When the replaced file was itself an edited copy.
UPDATE media
SET source_id = (SELECT old.source_id FROM media old WHERE old.id = sqlc.arg('old_id')),
    edit_recipe = (SELECT old.edit_recipe FROM media old WHERE old.id = sqlc.arg('old_id'))
WHERE media.id = sqlc.arg('new_id');

-- name: ForgetEditRecipes :exec
-- Edits stay, but auto adjust stops learning from them.
UPDATE media SET edit_recipe = NULL WHERE source_id = ?;

-- name: TwinMedia :one
-- Another original with exactly the same bytes (uploaded twice), oldest first.
SELECT t.id FROM media m
JOIN media t ON t.sha256 = m.sha256 AND t.id != m.id AND t.source_id IS NULL
WHERE m.id = ?
ORDER BY t.id
LIMIT 1;

-- name: MoveEdits :exec
UPDATE media SET source_id = sqlc.arg('to_id') WHERE source_id = sqlc.arg('from_id');

-- name: InheritTakenAt :execrows
-- Edits saved without EXIF (PNG, WebP) take the capture time of their source. id NULL = all edits.
UPDATE media
SET taken_at     = (SELECT s.taken_at FROM media s WHERE s.id = media.source_id),
    taken_offset = (SELECT s.taken_offset FROM media s WHERE s.id = media.source_id),
    sort_at      = (SELECT s.sort_at FROM media s WHERE s.id = media.source_id)
WHERE taken_at IS NULL
  AND source_id IN (SELECT o.id FROM media o WHERE o.taken_at IS NOT NULL)
  AND (media.id = sqlc.narg('id') OR sqlc.narg('id') IS NULL);
