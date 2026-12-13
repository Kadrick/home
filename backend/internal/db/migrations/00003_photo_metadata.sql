-- 사진 정리용 메타데이터. 사진(EXIF)에서 읽은 값이고, 없으면 NULL 이다.
-- 00002 는 사진 편집 작업이 쓴다.

-- +goose Up
ALTER TABLE media ADD COLUMN taken_at      TEXT;     -- 촬영 시각(카메라 현지 시각) 'YYYY-MM-DDTHH:MM:SS'
ALTER TABLE media ADD COLUMN taken_offset  TEXT;     -- UTC 와의 차이 '+09:00' (카메라가 기록한 경우만)
ALTER TABLE media ADD COLUMN camera_make   TEXT;     -- EXIF 원문 (예: 'SONY', 'Apple')
ALTER TABLE media ADD COLUMN camera_model  TEXT;     -- EXIF 원문 (예: 'ILCE-7M4', 'iPhone 15 Pro')
ALTER TABLE media ADD COLUMN device_key    TEXT;     -- 기기 묶음 키 (예: 'sony-ilce-7m4'), 모르면 NULL
ALTER TABLE media ADD COLUMN lens_model    TEXT;
ALTER TABLE media ADD COLUMN width         INTEGER;
ALTER TABLE media ADD COLUMN height        INTEGER;
ALTER TABLE media ADD COLUMN orientation   INTEGER;  -- EXIF Orientation 1~8
ALTER TABLE media ADD COLUMN iso           INTEGER;
ALTER TABLE media ADD COLUMN exposure_time TEXT;     -- '1/250'
ALTER TABLE media ADD COLUMN f_number      REAL;
ALTER TABLE media ADD COLUMN focal_length  REAL;     -- mm
ALTER TABLE media ADD COLUMN gps_lat       REAL;
ALTER TABLE media ADD COLUMN gps_lon       REAL;
-- 정렬·날짜 묶음 기준 시각 (서버 현지 시각 'YYYY-MM-DDTHH:MM:SS.sss').
-- 촬영 시각이 있으면 촬영 시각, 없으면 업로드 시각. 문자열 순서가 곧 시간 순서다.
ALTER TABLE media ADD COLUMN sort_at       TEXT NOT NULL DEFAULT '';
-- 메타데이터를 어느 버전의 추출기로 읽었는지. 0 이면 아직 안 읽음 (서버 시작 시 채운다).
ALTER TABLE media ADD COLUMN meta_version  INTEGER NOT NULL DEFAULT 0;

-- 서버가 처음 시작해 메타데이터를 채우기 전까지 쓸 임시 값 (업로드 시각, UTC).
UPDATE media SET sort_at = substr(created_at, 1, 19) || '.000';

CREATE INDEX media_sort ON media (sort_at, id);
CREATE INDEX media_type_sort ON media (type, sort_at, id);
CREATE INDEX media_device_sort ON media (device_key, sort_at, id);
CREATE INDEX media_meta_version ON media (meta_version);

-- +goose Down
DROP INDEX media_meta_version;
DROP INDEX media_device_sort;
DROP INDEX media_type_sort;
DROP INDEX media_sort;
ALTER TABLE media DROP COLUMN meta_version;
ALTER TABLE media DROP COLUMN sort_at;
ALTER TABLE media DROP COLUMN gps_lon;
ALTER TABLE media DROP COLUMN gps_lat;
ALTER TABLE media DROP COLUMN focal_length;
ALTER TABLE media DROP COLUMN f_number;
ALTER TABLE media DROP COLUMN exposure_time;
ALTER TABLE media DROP COLUMN iso;
ALTER TABLE media DROP COLUMN orientation;
ALTER TABLE media DROP COLUMN height;
ALTER TABLE media DROP COLUMN width;
ALTER TABLE media DROP COLUMN lens_model;
ALTER TABLE media DROP COLUMN device_key;
ALTER TABLE media DROP COLUMN camera_model;
ALTER TABLE media DROP COLUMN camera_make;
ALTER TABLE media DROP COLUMN taken_offset;
ALTER TABLE media DROP COLUMN taken_at;
