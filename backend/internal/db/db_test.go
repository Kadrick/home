package db

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

// 사진 메타데이터 컬럼(00003)이 생기기 전 DB 를 올려도 기존 행이 살아 있고 정렬 기준이 채워져야 한다.
func TestUpgradeFromInitialSchema(t *testing.T) {
	ctx := context.Background()
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	sub, _ := fs.Sub(migrations, "migrations")
	p, err := goose.NewProvider(goose.DialectSQLite3, conn, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 1); err != nil {
		t.Fatal(err)
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO media (id, name, mime_type, type, size, sha256, path, created_at)
		VALUES ('a', 'a.jpg', 'image/jpeg', 'image', 1, 'x', 'originals/a.jpg', '2026-12-01T03:04:05.123456Z')`)
	if err != nil {
		t.Fatal(err)
	}

	if err := Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	var sortAt string
	var version int
	if err := conn.QueryRowContext(ctx, `SELECT sort_at, meta_version FROM media WHERE id = 'a'`).Scan(&sortAt, &version); err != nil {
		t.Fatal(err)
	}
	if sortAt != "2026-12-01T03:04:05.000" || version != 0 {
		t.Errorf("sort_at = %q, meta_version = %d", sortAt, version)
	}

	// 되돌리기도 된다.
	if _, err := p.DownTo(ctx, 1); err != nil {
		t.Fatalf("down: %v", err)
	}
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM media`).Scan(&n); err != nil || n != 1 {
		t.Errorf("rows after down = %d, %v", n, err)
	}
}
