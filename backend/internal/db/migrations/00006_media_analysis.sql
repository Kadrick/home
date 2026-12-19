-- 사진 자동 분석(자동 태깅) 상태. 업로드하면 pending 으로 들어가고, 백그라운드 작업이 하나씩 처리한다.
-- 큐가 DB 에 있으므로 서버를 껐다 켜도 남은 사진을 이어서 분석한다.
-- labels 는 분석기가 돌려준 원래 결과(JSON 배열)이고, 실제 태그 연결은 media_tags(00005)에 source='auto' 로 들어간다.
-- 00005(사람·캡션·태그)는 다른 작업이 쓴다.

-- +goose Up
CREATE TABLE media_analysis (
    media_id   TEXT PRIMARY KEY REFERENCES media (id) ON DELETE CASCADE,
    status     TEXT NOT NULL CHECK (status IN ('pending', 'done', 'failed', 'skipped')),
    analyzer   TEXT NOT NULL DEFAULT '', -- 분석에 쓴 분석기 (예: builtin+claude)
    labels     TEXT NOT NULL DEFAULT '[]',
    error      TEXT NOT NULL DEFAULT '',
    attempts   INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL -- RFC3339 (UTC)
);

CREATE INDEX media_analysis_status ON media_analysis (status, updated_at);

-- +goose Down
DROP TABLE media_analysis;
