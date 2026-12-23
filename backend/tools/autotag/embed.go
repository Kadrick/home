// Package autotagtool 은 자동 태깅 Python 분석기(clip_tagger.py)를 실행 파일에 담는다.
// home autotag install 이 서버 PC 에 풀어 놓고, 서버를 업데이트하면 시작할 때 새 내용으로 바꾼다.
package autotagtool

import (
	"embed"

	"github.com/Kadrick/home/backend/internal/toolfiles"
)

// Script 는 분석기 본체 파일 이름이다.
const Script = "clip_tagger.py"

// files 는 풀어 놓을 파일들이다. 본체가 쓰는 파일을 먼저 바꾼다.
var files = []string{"requirements.txt", "learn.py", Script}

//go:embed requirements.txt learn.py clip_tagger.py
var fsys embed.FS

// Write 는 dir 에 파일을 쓴다. 하나라도 바꿨으면 true 를 돌려준다.
func Write(dir string) (changed bool, err error) { return toolfiles.Write(fsys, files, dir) }
