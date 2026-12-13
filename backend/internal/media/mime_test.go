package media

import "testing"

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		head string
		mime string
		kind string
	}{
		{"a.mkv", "\x1aE\xdf\xa3", "video/x-matroska", KindVideo},
		{"a.MP4", "", "video/mp4", KindVideo},
		{"a.m4a", "", "audio/mp4", KindAudio},
		{"noext", "\x89PNG\r\n\x1a\n", "image/png", KindImage},
		{"notes.txt", "hello", "text/plain; charset=utf-8", KindOther},
		{"blob", "\x00\x01\x02", "application/octet-stream", KindOther},
		{"DSC00001.ARW", "II*\x00", "image/x-sony-arw", KindImage},
		{"IMG_0001.HEIC", "", "image/heic", KindImage},
		{"a.dng", "", "image/x-adobe-dng", KindImage},
	}
	for _, c := range cases {
		got := detectMIME(safeExt(c.name), []byte(c.head))
		if got != c.mime || kindOf(got) != c.kind {
			t.Errorf("%s: got %q (%s), want %q (%s)", c.name, got, kindOf(got), c.mime, c.kind)
		}
	}
}

func TestCleanNameAndExt(t *testing.T) {
	if got := cleanName(`C:\a\b\영상.mp4`); got != "영상.mp4" {
		t.Errorf("cleanName = %q", got)
	}
	if got := cleanName("../../etc/passwd"); got != "passwd" {
		t.Errorf("cleanName = %q", got)
	}
	if got := cleanName("  \x00 "); got != "untitled" {
		t.Errorf("cleanName = %q", got)
	}
	for in, want := range map[string]string{"a.MP4": ".mp4", "a": "", "a.tar.gz": ".gz", "a.m p4": "", "a.한글": ""} {
		if got := safeExt(in); got != want {
			t.Errorf("safeExt(%q) = %q, want %q", in, got, want)
		}
	}
}
