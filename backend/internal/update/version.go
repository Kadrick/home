package update

import (
	"runtime/debug"
	"time"
)

// CurrentBuild 는 실행 중인 빌드의 정보다. version 은 릴리스 빌드에서 -ldflags 로 넣은 값이고,
// 커밋과 시각은 go build 가 git 저장소에서 자동으로 넣어 준다(dev.cmd build 로 직접 빌드해도 있다).
func CurrentBuild(version string) Build {
	b := Build{Version: version}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return b
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			b.Commit = s.Value
		case "vcs.time":
			if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
				b.Time = t
			}
		}
	}
	return b
}
