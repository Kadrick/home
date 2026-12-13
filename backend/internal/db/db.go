// Package db 는 SQLite 연결과 스키마 마이그레이션을 맡는다.
// 쿼리는 queries/*.sql 에 두고 sqlc 로 dbq 패키지를 생성한다 (go generate ./...).
package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // cgo 없이 동작하는 SQLite 드라이버
)

// 쿼리를 바꾼 뒤 sqlc(v1.31 이상)를 설치해 두고 go generate ./internal/db 로 dbq 를 다시 만든다.
// (sqlc 를 go run 으로 빌드하면 cgo 가 필요해서 Windows 에서는 설치본을 쓴다.)
//go:generate sqlc generate -f ../../sqlc.yaml

//go:embed migrations/*.sql
var migrations embed.FS

// Open 은 path 의 SQLite DB 를 열고 마이그레이션을 끝까지 적용한다.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	if err := Migrate(ctx, conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// Migrate 는 내장된 마이그레이션을 모두 적용한다.
func Migrate(ctx context.Context, conn *sql.DB) error {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	// 여러 작업이 동시에 마이그레이션을 추가하므로, 번호가 더 낮은 마이그레이션이 나중에
	// 머지돼도(이미 높은 번호가 적용된 DB) 빠진 것을 마저 적용한다.
	provider, err := goose.NewProvider(goose.DialectSQLite3, conn, sub, goose.WithAllowOutofOrder(true))
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
