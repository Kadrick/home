-- name: ListPhotoDetails :many
-- Name and capture time of published photos, for the info page of the gallery.
SELECT m.id, m.name, m.taken_at FROM media m
JOIN public_media p ON p.media_id = m.id
WHERE m.id IN (sqlc.slice('ids'));
