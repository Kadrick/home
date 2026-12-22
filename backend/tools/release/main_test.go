package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseLog(t *testing.T) {
	got, err := parseLog("abc\t2026-12-20T10:00:00+09:00\t웹: a\tb / c (#28)\ndef\t2026-12-19T10:00:00Z\tsecond\n")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got[0].Commit != "abc" || got[0].Title != "웹: a\tb / c (#28)" || got[0].Time.UTC().Hour() != 1 {
		t.Errorf("first = %+v", got[0])
	}
	for _, bad := range []string{"", "abc\tnot-a-time\tx\n", "abc\n"} {
		if _, err := parseLog(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDescribe(t *testing.T) {
	p := filepath.Join(t.TempDir(), assetName("windows", "amd64"))
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := describe(p)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "home-windows-amd64.exe" || a.Size != 3 || a.SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("asset = %+v", a)
	}
}
