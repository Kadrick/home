-- 사진 정리: 모델(촬영한 인물)과 SNS, 사진별 캡션, 종류가 있는 태그.
-- 자동 태깅(분석기)도 같은 tags / media_tags 를 쓴다. 분석 작업 상태는 그쪽 마이그레이션이 따로 둔다.

-- +goose Up
-- 사진마다 붙이는 자유 글 (예: '○○ 행사 2일차, 야외 촬영'). 없으면 ''.
ALTER TABLE media ADD COLUMN caption TEXT NOT NULL DEFAULT '';

-- 모델(촬영한 인물). SNS 는 '@' 없는 아이디만 저장한다.
CREATE TABLE people (
    id         TEXT PRIMARY KEY,                -- UUIDv7
    name       TEXT NOT NULL,                   -- 활동명
    instagram  TEXT NOT NULL DEFAULT '',        -- 인스타그램 아이디
    x          TEXT NOT NULL DEFAULT '',        -- X(트위터) 아이디
    note       TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,                   -- RFC3339 (UTC)
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX people_name ON people (name COLLATE NOCASE);

-- 사진에 나온 모델 (합사면 여러 명). position 은 표시 순서.
CREATE TABLE media_people (
    media_id  TEXT NOT NULL REFERENCES media (id) ON DELETE CASCADE,
    person_id TEXT NOT NULL REFERENCES people (id) ON DELETE CASCADE,
    position  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (media_id, person_id)
);

CREATE INDEX media_people_person ON media_people (person_id, media_id);

-- 태그. kind 로 묶음을 나눈다.
--   event     : 행사 (예: 코믹월드 2026 여름)
--   work      : 작품 (게임, 애니 등)
--   character : 캐릭터. parent_id 로 작품(work)을 가리킬 수 있다
--   general   : 그 밖의 자유 태그
--   category  : 자동 분류용 고정 영어 slug (landscape, portrait, cosplay ...). 화면 이름은 웹 번역으로
CREATE TABLE tags (
    id         TEXT PRIMARY KEY,                -- UUIDv7
    kind       TEXT NOT NULL CHECK (kind IN ('event', 'work', 'character', 'general', 'category')),
    name       TEXT NOT NULL,
    parent_id  TEXT REFERENCES tags (id) ON DELETE SET NULL,
    created_at TEXT NOT NULL
);

-- 같은 종류·같은 부모 안에서 이름은 하나 (대소문자 무시).
CREATE UNIQUE INDEX tags_identity ON tags (kind, COALESCE(parent_id, ''), name COLLATE NOCASE);
CREATE INDEX tags_parent ON tags (parent_id);

-- 사진에 붙은 태그.
--   source manual   : 직접 단 태그 (자동 태그를 확정하면 manual 로 바뀐다)
--   source auto     : 분석기가 단 태그. confidence(0~1), analyzer(어댑터 이름)를 함께 둔다
--   source rejected : 사용자가 지운 자동 태그. 화면에 안 보이고, 분석기를 다시 돌려도 되살아나지 않는다
CREATE TABLE media_tags (
    media_id   TEXT NOT NULL REFERENCES media (id) ON DELETE CASCADE,
    tag_id     TEXT NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    source     TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'auto', 'rejected')),
    confidence REAL,
    analyzer   TEXT,
    created_at TEXT NOT NULL,
    PRIMARY KEY (media_id, tag_id)
);

CREATE INDEX media_tags_tag ON media_tags (tag_id, media_id);

-- +goose Down
DROP INDEX media_tags_tag;
DROP TABLE media_tags;
DROP INDEX tags_parent;
DROP INDEX tags_identity;
DROP TABLE tags;
DROP INDEX media_people_person;
DROP TABLE media_people;
DROP INDEX people_name;
DROP TABLE people;
ALTER TABLE media DROP COLUMN caption;
