package update

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// snapshotDB 는 실행 중인 DB 의 온전한 사본을 만든다. 예전 사본은 새 사본이 다 만들어진 뒤에 바꾼다.
func snapshotDB(ctx context.Context, conn *sql.DB, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return err
	}
	return rename(tmp, dst)
}

// schemaChanged 는 두 DB 에 적용된 마이그레이션 수가 다른지 본다.
func schemaChanged(a, b string) (bool, error) {
	count := func(path string) (n int, err error) {
		if _, err := os.Stat(path); err != nil {
			return 0, err
		}
		conn, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
		if err != nil {
			return 0, err
		}
		defer conn.Close()
		err = conn.QueryRow("SELECT COUNT(*) FROM goose_db_version").Scan(&n)
		return n, err
	}
	na, err := count(a)
	if err != nil {
		return false, err
	}
	nb, err := count(b)
	return na != nb, err
}

func restoreDB(db, snapshot string) error {
	if db == "" || snapshot == "" {
		return nil
	}
	changed, err := schemaChanged(db, snapshot)
	if err != nil || !changed {
		return err
	}
	// 사본을 먼저 같은 폴더에 온전히 복사해 두고 이름만 바꾼다.
	tmp := db + ".restore"
	if err := copyFile(snapshot, tmp); err != nil {
		return err
	}
	kept := db + ".failed-update"
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(kept + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := rename(db+suffix, kept+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return rename(tmp, db)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}
