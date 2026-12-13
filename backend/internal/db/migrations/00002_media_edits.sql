-- +goose Up
-- 편집본은 새 media 행으로 저장하고, 어떤 원본에서 어떤 편집으로 만들었는지 남긴다.
-- 원본을 지우면 편집본은 남기고 연결만 끊는다.
ALTER TABLE media ADD COLUMN source_id TEXT REFERENCES media (id) ON DELETE SET NULL;
ALTER TABLE media ADD COLUMN edit_recipe TEXT; -- 편집 내용 JSON (imageedit.Recipe)

CREATE INDEX media_source_id ON media (source_id);

-- +goose Down
DROP INDEX media_source_id;
ALTER TABLE media DROP COLUMN edit_recipe;
ALTER TABLE media DROP COLUMN source_id;
