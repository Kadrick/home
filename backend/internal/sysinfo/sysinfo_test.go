package sysinfo

import (
	"path/filepath"
	"testing"
)

func TestDiskOf(t *testing.T) {
	dir := t.TempDir()
	d, err := DiskOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d.Total == 0 || d.Free > d.Total {
		t.Errorf("disk = %+v", d)
	}
	// 아직 안 만든 폴더는 윗폴더의 디스크로 답한다.
	sub, err := DiskOf(filepath.Join(dir, "not", "yet"))
	if err != nil {
		t.Fatal(err)
	}
	if sub.Volume != d.Volume || sub.Total != d.Total {
		t.Errorf("sub = %+v, want same disk as %+v", sub, d)
	}
}
