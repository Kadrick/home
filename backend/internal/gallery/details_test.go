package gallery

import "testing"

func TestPhotoTitle(t *testing.T) {
	for name, want := range map[string]string{
		"DSC01234.JPG":        "DSC01234",
		"제주_협재해변.jpg":         "제주 협재해변",
		"코믹월드  2일차__v1.2.png": "코믹월드 2일차 v1.2",
		"확장자없음":               "확장자없음",
		"___.jpg":             "___.jpg",
		".jpg":                ".jpg",
	} {
		if got := photoTitle(name); got != want {
			t.Errorf("photoTitle(%q) = %q, want %q", name, got, want)
		}
	}
}
