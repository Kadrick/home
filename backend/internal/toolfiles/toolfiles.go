// Package toolfiles 는 실행 파일에 담아 둔 Python 프로그램(자동 태깅, 자동 보정)을 폴더에 풀어 놓는다.
package toolfiles

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
)

// Write 는 fsys 의 names 를 dir 에 순서대로 쓴다. 내용이 같은 파일은 건드리지 않고, 하나라도 바꿨으면 true 를
// 돌려준다. 다른 파일을 불러 쓰는 본체를 마지막에 적으면, 중간에 끊겨도 본체만 새것인 상태가 되지 않는다.
func Write(fsys fs.FS, names []string, dir string) (changed bool, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	for _, name := range names {
		want, err := fs.ReadFile(fsys, name)
		if err != nil {
			return changed, err
		}
		path := filepath.Join(dir, name)
		if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
			continue
		}
		tmp := path + ".new"
		if err := os.WriteFile(tmp, want, 0o644); err != nil {
			return changed, err
		}
		if err := os.Rename(tmp, path); err != nil {
			os.Remove(tmp)
			return changed, err
		}
		changed = true
	}
	return changed, nil
}
