// Package autoadjusttool 은 내 편집을 배우는 보정 학습기(autoadjust.py)를 실행 파일에 담는다.
// home autoadjust install 이 서버 PC 에 풀어 놓고, 서버를 업데이트하면 시작할 때 새 내용으로 바꾼다.
package autoadjusttool

import (
	"embed"

	"github.com/Kadrick/home/backend/internal/toolfiles"
)

// Script 는 학습기 본체 파일 이름이다.
const Script = "autoadjust.py"

// files 는 풀어 놓을 파일들이다. 본체가 쓰는 파일을 먼저 바꾼다.
var files = []string{"requirements.txt", "color.py", "features.py", "model.py", Script}

//go:embed requirements.txt color.py features.py model.py autoadjust.py
var fsys embed.FS

// Write 는 dir 에 파일을 쓴다. 하나라도 바꿨으면 true 를 돌려준다.
func Write(dir string) (changed bool, err error) { return toolfiles.Write(fsys, files, dir) }
