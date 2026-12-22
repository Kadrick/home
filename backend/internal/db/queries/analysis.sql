-- name: QueueAnalysis :exec
INSERT INTO media_analysis (media_id, status, updated_at)
VALUES (?, 'pending', ?)
ON CONFLICT (media_id) DO UPDATE SET status = 'pending', error = '', updated_at = excluded.updated_at;

-- name: QueueMissingAnalysis :execrows
INSERT INTO media_analysis (media_id, status, updated_at)
SELECT m.id, 'pending', ? FROM media m
WHERE m.type = 'image'
  AND NOT EXISTS (SELECT 1 FROM media_analysis a WHERE a.media_id = m.id);

-- name: NextPendingAnalysis :one
SELECT media_id FROM media_analysis
WHERE status = 'pending'
ORDER BY updated_at, media_id
LIMIT 1;

-- name: FinishAnalysis :exec
UPDATE media_analysis
SET status = ?, analyzer = ?, labels = ?, error = ?, attempts = attempts + 1, updated_at = ?
WHERE media_id = ?;

-- name: GetAnalysis :one
SELECT * FROM media_analysis WHERE media_id = ?;

-- name: CountAnalysisByStatus :many
SELECT status, COUNT(*) AS n FROM media_analysis GROUP BY status;

-- name: RequeueFailedAnalysis :exec
UPDATE media_analysis SET status = 'pending', updated_at = ?
WHERE status = 'failed' AND attempts < ?;

-- name: ClearAutoTags :exec
DELETE FROM media_tags WHERE media_id = ? AND source = 'auto';

-- name: QueueAllAnalysis :execrows
-- Every photo again, already analyzed ones included.
INSERT INTO media_analysis (media_id, status, updated_at)
SELECT m.id, 'pending', ? FROM media m
WHERE m.type = 'image'
ON CONFLICT (media_id) DO UPDATE SET status = 'pending', error = '', attempts = 0, updated_at = excluded.updated_at;

-- name: LastAnalysisError :one
SELECT error FROM media_analysis
WHERE status = 'failed'
ORDER BY updated_at DESC
LIMIT 1;

-- name: ListTagFeedback :many
-- What the user said about category tags: manual = correct, rejected = wrong.
-- An edited copy shares the group of its original.
SELECT mt.media_id, t.name AS tag, mt.source,
       CAST(COALESCE(m.source_id, m.id) AS TEXT) AS group_id
FROM media_tags mt
JOIN tags t ON t.id = mt.tag_id
JOIN media m ON m.id = mt.media_id
WHERE t.kind = 'category' AND mt.source IN ('manual', 'rejected') AND m.type = 'image'
ORDER BY mt.media_id, t.name;

-- name: ListAnalyzedSample :many
-- A stable pseudo-random pick of analyzed photos (the tail of a UUIDv7 is random).
SELECT a.media_id, CAST(COALESCE(m.source_id, m.id) AS TEXT) AS group_id
FROM media_analysis a
JOIN media m ON m.id = a.media_id
WHERE a.status = 'done'
ORDER BY substr(a.media_id, -12), a.media_id
LIMIT ?;
