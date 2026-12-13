-- 외부에 공개한 사진 목록. 여기 있는 사진만 공개 서버(PUBLIC_PORT)에서 보인다.
-- 원본이 아니라 위치 정보를 지운 파생본만 나가므로, 크기도 파생본(크게 보기용) 기준이다.
-- 00002(사진 편집), 00003(사진 정리)은 다른 작업이 쓴다.

-- +goose Up
CREATE TABLE public_media (
    media_id     TEXT PRIMARY KEY REFERENCES media (id) ON DELETE CASCADE,
    published_at TEXT NOT NULL,    -- RFC3339 (UTC)
    width        INTEGER NOT NULL, -- 크게 보기용 파생본 크기 (방향 적용 후)
    height       INTEGER NOT NULL
);

CREATE INDEX public_media_published ON public_media (published_at, media_id);

-- +goose Down
DROP TABLE public_media;
