// Package cutouttool 은 인물 분리 Python 프로그램(cutout.py)을 실행 파일에 담는다.
// home cutout install 이 서버 PC 에 풀어 놓고, 서버를 업데이트하면 시작할 때 새 내용으로 바꾼다.
package cutouttool

import (
	"embed"

	"github.com/Kadrick/home/backend/internal/toolfiles"
)

// Script 는 프로그램 파일 이름이다.
const Script = "cutout.py"

//go:embed requirements.txt cutout.py
var fsys embed.FS

// Write 는 dir 에 파일을 쓴다. 하나라도 바꿨으면 true 를 돌려준다.
func Write(dir string) (changed bool, err error) {
	return toolfiles.Write(fsys, []string{"requirements.txt", Script}, dir)
}
