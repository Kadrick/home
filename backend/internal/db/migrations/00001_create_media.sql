-- +goose Up
CREATE TABLE media (
    id         TEXT PRIMARY KEY,           -- UUIDv7 (시간순 정렬)
    name       TEXT NOT NULL,              -- 업로드한 원래 파일명
    mime_type  TEXT NOT NULL,
    type       TEXT NOT NULL CHECK (type IN ('video', 'image', 'audio', 'other')),
    size       INTEGER NOT NULL,           -- bytes
    sha256     TEXT NOT NULL,
    path       TEXT NOT NULL UNIQUE,       -- MEDIA_DIR 기준 상대 경로 ('/' 구분)
    created_at TEXT NOT NULL               -- RFC3339 (UTC)
);

CREATE INDEX media_type_id ON media (type, id);

-- +goose Down
DROP TABLE media;
