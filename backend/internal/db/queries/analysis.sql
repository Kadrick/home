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
