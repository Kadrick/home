// Package autotagtool 은 자동 태깅 Python 분석기(clip_tagger.py)를 실행 파일에 담는다.
// home autotag install 이 서버 PC 에 풀어 놓고, 서버를 업데이트하면 시작할 때 새 내용으로 바꾼다.
package autotagtool

import (
	"bytes"
	"embed"
	"os"
	"path/filepath"
)

// Script 는 분석기 본체 파일 이름이다.
const Script = "clip_tagger.py"

// files 는 풀어 놓을 파일들이다. 본체가 쓰는 파일을 먼저 바꾼다.
var files = []string{"requirements.txt", "learn.py", Script}

//go:embed requirements.txt learn.py clip_tagger.py
var fsys embed.FS

// Write 는 dir 에 파일을 쓴다. 내용이 같은 파일은 건드리지 않고, 하나라도 바꿨으면 true 를 돌려준다.
func Write(dir string) (changed bool, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	for _, name := range files {
		want, err := fsys.ReadFile(name)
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
