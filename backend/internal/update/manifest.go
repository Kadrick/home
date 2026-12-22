// Package update 는 main 브랜치의 새 빌드를 확인하고, 실행 파일을 바꿔 서버를 업데이트한다.
//
// 빌드는 .github/workflows/release.yml 이 main 에 머지될 때마다 GitHub Release(build-N)로 올린다.
// 릴리스마다 있는 update.json(Manifest)에 버전, 바뀐 내용, OS 별 파일의 SHA-256 이 들어 있다.
//
// 업데이트 순서: 내려받기 → 크기·SHA-256 확인 → 새 파일을 한 번 실행해 버전 확인 → DB 사본 →
// 실행 파일 바꿔치기 → 다시 시작. 새 버전이 제대로 뜨지 않으면 이전 실행 파일로 되돌린다(install.go).
package update

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ManifestName 은 릴리스에 함께 올리는 버전 정보 파일 이름이다.
const ManifestName = "update.json"

// Manifest 는 릴리스 하나의 정보다. backend/tools/release 가 만든다.
type Manifest struct {
	Version string           `json:"version"` // 릴리스 태그와 같다 (build-12)
	Commit  string           `json:"commit"`
	Time    time.Time        `json:"time"` // 커밋 시각
	Changes []Change         `json:"changes"`
	Assets  map[string]Asset `json:"assets"` // "windows/amd64" → 파일
}

// Change 는 main 의 커밋 하나다 (최신 순).
type Change struct {
	Commit string    `json:"commit"`
	Title  string    `json:"title"`
	Time   time.Time `json:"time"`
}

// Asset 은 내려받을 실행 파일 하나다.
type Asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

var (
	versionRe = regexp.MustCompile(`^build-[1-9][0-9]{0,8}$`)
	commitRe  = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	assetRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// maxAssetBytes 는 받을 파일 크기의 상한이다. 잘못된 정보로 디스크를 채우지 않게 한다.
const maxAssetBytes = 500 << 20

// Validate 는 값이 주소·파일 이름으로 써도 안전한 모양인지 본다.
func (m Manifest) Validate() error {
	if !versionRe.MatchString(m.Version) {
		return fmt.Errorf("manifest: bad version %q", m.Version)
	}
	if !commitRe.MatchString(m.Commit) {
		return fmt.Errorf("manifest: bad commit %q", m.Commit)
	}
	if len(m.Assets) == 0 {
		return errors.New("manifest: no assets")
	}
	for platform, a := range m.Assets {
		sum, err := hex.DecodeString(a.SHA256)
		if !assetRe.MatchString(a.Name) || a.Size <= 0 || a.Size > maxAssetBytes || err != nil || len(sum) != 32 {
			return fmt.Errorf("manifest: bad asset for %s", platform)
		}
	}
	return nil
}

// Build 는 지금 실행 중인 빌드의 정보다.
type Build struct {
	Version string    `json:"version"` // 릴리스 빌드는 build-N, 직접 빌드하면 dev
	Commit  string    `json:"commit,omitempty"`
	Time    time.Time `json:"time,omitzero"`
}

func buildNumber(version string) int {
	if !versionRe.MatchString(version) {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(version, "build-"))
	return n
}

// newer 는 m 이 cur 보다 새 버전인지 알려 준다. 둘 다 릴리스 빌드면 빌드 번호로,
// 직접 빌드한 실행 파일이면 커밋과 커밋 시각으로 비교한다. 비교할 정보가 없으면 새 버전으로 본다.
func newer(cur Build, m Manifest) bool {
	if n := buildNumber(cur.Version); n > 0 {
		return buildNumber(m.Version) > n
	}
	if cur.Commit == m.Commit {
		return false
	}
	return cur.Time.IsZero() || m.Time.After(cur.Time)
}

// changesSince 는 cur 다음에 들어온 변경만 고른다. cur 의 커밋이 목록에 없으면 커밋 시각으로 고른다.
func changesSince(cur Build, all []Change) []Change {
	out := []Change{}
	for _, c := range all {
		if c.Commit == cur.Commit || (!cur.Time.IsZero() && !c.Time.After(cur.Time)) {
			break
		}
		out = append(out, c)
	}
	return out
}
