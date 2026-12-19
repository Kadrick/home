-- name: CreatePerson :exec
INSERT INTO people (id, name, instagram, x, note, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpdatePerson :execrows
UPDATE people SET name = ?, instagram = ?, x = ?, note = ?, updated_at = ? WHERE id = ?;

-- name: GetPerson :one
SELECT * FROM people WHERE id = ?;

-- name: DeletePerson :execrows
DELETE FROM people WHERE id = ?;

-- name: ListPeopleStats :many
-- Every person with photo count and latest capture time (empty when no photo).
SELECT p.id, p.name, p.instagram, p.x, p.note, p.created_at, p.updated_at,
       COUNT(m.id) AS media_count,
       CAST(COALESCE(MAX(m.sort_at), '') AS TEXT) AS last_at
FROM people p
LEFT JOIN media_people mp ON mp.person_id = p.id
LEFT JOIN media m ON m.id = mp.media_id
GROUP BY p.id
ORDER BY p.name COLLATE NOCASE, p.id;

-- name: ListPeopleForMedia :many
SELECT mp.media_id, p.id, p.name, p.instagram, p.x
FROM media_people mp
JOIN people p ON p.id = mp.person_id
WHERE mp.media_id IN (sqlc.slice('media_ids'))
ORDER BY mp.media_id, mp.position, p.name COLLATE NOCASE;

-- name: ClearMediaPeople :exec
DELETE FROM media_people WHERE media_id = ?;

-- name: AddMediaPerson :exec
INSERT INTO media_people (media_id, person_id, position) VALUES (?, ?, ?);

-- name: InsertTagIfMissing :exec
INSERT INTO tags (id, kind, name, parent_id, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: FindTag :one
SELECT * FROM tags
WHERE kind = sqlc.arg('kind')
  AND COALESCE(parent_id, '') = COALESCE(sqlc.narg('parent_id'), '')
  AND name = sqlc.arg('name') COLLATE NOCASE;

-- name: GetTag :one
SELECT * FROM tags WHERE id = ?;

-- name: UpdateTag :execrows
UPDATE tags SET name = ?, parent_id = ? WHERE id = ?;

-- name: DeleteTag :execrows
DELETE FROM tags WHERE id = ?;

-- name: ListTagsStats :many
-- Visible (not rejected) photo count per tag.
SELECT t.id, t.kind, t.name, t.parent_id, t.created_at,
       COUNT(mt.media_id) AS media_count
FROM tags t
LEFT JOIN media_tags mt ON mt.tag_id = t.id AND mt.source != 'rejected'
WHERE (sqlc.narg('kind') IS NULL OR t.kind = sqlc.narg('kind'))
GROUP BY t.id
ORDER BY t.kind, t.name COLLATE NOCASE, t.id;

-- name: ListTagsForMedia :many
SELECT mt.media_id, mt.source, mt.confidence, mt.analyzer,
       t.id, t.kind, t.name, t.parent_id,
       CAST(COALESCE(pt.name, '') AS TEXT) AS parent_name
FROM media_tags mt
JOIN tags t ON t.id = mt.tag_id
LEFT JOIN tags pt ON pt.id = t.parent_id
WHERE mt.media_id IN (sqlc.slice('media_ids')) AND mt.source != 'rejected'
ORDER BY mt.media_id, t.kind, t.name COLLATE NOCASE;

-- name: ListMediaTagRows :many
-- All rows for one media, rejected included.
SELECT * FROM media_tags WHERE media_id = ?;

-- name: SetMediaTagManual :exec
INSERT INTO media_tags (media_id, tag_id, source, created_at)
VALUES (?, ?, 'manual', ?)
ON CONFLICT (media_id, tag_id) DO UPDATE SET source = 'manual', confidence = NULL;

-- name: DeleteMediaTag :exec
DELETE FROM media_tags WHERE media_id = ? AND tag_id = ?;

-- name: RejectMediaTag :exec
UPDATE media_tags SET source = 'rejected' WHERE media_id = ? AND tag_id = ? AND source = 'auto';

-- name: AttachAutoTag :exec
INSERT INTO media_tags (media_id, tag_id, source, confidence, analyzer, created_at)
VALUES (?, ?, 'auto', ?, ?, ?)
ON CONFLICT (media_id, tag_id) DO UPDATE
SET confidence = excluded.confidence, analyzer = excluded.analyzer
WHERE media_tags.source = 'auto';

-- name: SetMediaCaption :execrows
UPDATE media SET caption = ? WHERE id = ?;

-- name: ListCaptions :many
SELECT id, caption FROM media WHERE id IN (sqlc.slice('media_ids'));
