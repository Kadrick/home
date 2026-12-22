// Package sysinfo 는 서버 상태 화면에 보여줄 이 PC 의 디스크 정보를 읽는다.
package sysinfo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Disk 는 폴더가 있는 디스크의 용량이다.
type Disk struct {
	Total uint64 // 전체 바이트
	Free  uint64 // 이 서버가 쓸 수 있는 남은 바이트
	// Volume 은 같은 디스크인지 비교할 때만 쓰는 값이다.
	Volume string
}

// DiskOf 는 path 가 있는 디스크의 용량을 읽는다. 폴더가 아직 없으면 가장 가까운 윗폴더를 본다.
func DiskOf(path string) (Disk, error) {
	for {
		_, err := os.Stat(path)
		if err == nil {
			return diskOf(path)
		}
		parent := filepath.Dir(path)
		if !errors.Is(err, fs.ErrNotExist) || parent == path {
			return Disk{}, err
		}
		path = parent
	}
}
