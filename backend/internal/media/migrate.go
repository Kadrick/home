package media

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/Kadrick/home/backend/internal/storage"
)

// ErrLocalStore 는 저장소가 이미 이 PC 의 폴더(local)라서 옮길 것이 없을 때 돌려준다.
var ErrLocalStore = errors.New("STORAGE is local: nothing to move (set STORAGE=s3 or STORAGE=ftp first)")

// MigrateResult 는 MigrateLocal 의 결과다.
type MigrateResult struct {
	Copied  int // 원격 저장소로 올린 수
	Already int // 이미 원격 저장소에 있던 수
	Removed int // 올린 뒤(또는 이미 있어서) 이 PC 에서 지운 수 (deleteLocal 일 때)
	Missing int // 어디에도 파일이 없는 수
	Failed  int // 올리지 못한 수 (다시 실행하면 이어서 한다)
}

// MigrateLocal 은 저장소를 원격(S3·FTP)으로 바꾸기 전에 MEDIA_DIR 에 올린 원본을 원격 저장소로 올린다.
// 이미 같은 크기로 올라가 있는 것은 건너뛰므로 여러 번 실행해도 된다. deleteLocal 이면
// 원격에 같은 크기로 있는 것을 확인한 뒤에만 이 PC 의 파일을 지운다.
// progress 는 미디어마다 결과("copied", "already", "missing", "failed: ...")와 함께 불린다 (nil 가능).
func (s *Service) MigrateLocal(ctx context.Context, deleteLocal bool, progress func(m Media, result string)) (MigrateResult, error) {
	var res MigrateResult
	if s.legacy == nil {
		return res, ErrLocalStore
	}
	if progress == nil {
		progress = func(Media, string) {}
	}
	cursor := ""
	for {
		items, next, err := s.List(ctx, ListOptions{Limit: 200, Cursor: cursor})
		if err != nil {
			return res, err
		}
		for _, m := range items {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			result, hadLocal, err := s.migrateOne(ctx, m)
			switch {
			case err != nil:
				res.Failed++
				progress(m, "failed: "+err.Error())
				if errors.Is(err, storage.ErrUnavailable) {
					// 저장소에 닿지 않으면 나머지도 실패한다: 멈추고 알린다.
					return res, err
				}
				continue
			case result == "copied":
				res.Copied++
			case result == "already":
				res.Already++
			case result == "missing":
				res.Missing++
			}
			if deleteLocal && hadLocal && (result == "copied" || result == "already") {
				if derr := s.legacy.Delete(ctx, m.Path); derr != nil {
					progress(m, "uploaded, but could not delete the local file: "+derr.Error())
				} else {
					res.Removed++
				}
			}
			progress(m, result)
		}
		if next == "" {
			return res, nil
		}
		cursor = next
	}
}

// migrateOne 은 미디어 하나를 옮긴다. hadLocal 은 MEDIA_DIR 에 파일이 있었는지다.
func (s *Service) migrateOne(ctx context.Context, m Media) (result string, hadLocal bool, err error) {
	remoteSize, rerr := s.remoteSize(ctx, m)
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		return "", false, rerr
	}
	local, err := s.legacy.(storage.LocalPather).LocalPath(m.Path)
	if err != nil {
		return "", false, err
	}
	info, serr := os.Stat(local)
	if serr != nil {
		if rerr == nil {
			return "already", false, nil
		}
		return "missing", false, nil
	}
	if rerr == nil && remoteSize == info.Size() {
		return "already", true, nil
	}
	f, err := os.Open(local)
	if err != nil {
		return "", true, err
	}
	err = s.store.Put(ctx, m.Path, f, info.Size())
	f.Close()
	if err != nil {
		return "", true, err
	}
	got, err := s.remoteSize(ctx, m)
	if err != nil {
		return "", true, fmt.Errorf("check after upload: %w", err)
	}
	if got != info.Size() {
		return "", true, fmt.Errorf("size after upload is %d, want %d", got, info.Size())
	}
	return "copied", true, nil
}

func (s *Service) remoteSize(ctx context.Context, m Media) (int64, error) {
	obj, err := s.store.Open(ctx, m.Path)
	if err != nil {
		return 0, err
	}
	defer obj.Close()
	return obj.Size(), nil
}
