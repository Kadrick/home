package media

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"
)

// 자주 쓰는 미디어 확장자. OS 의 MIME 테이블은 Windows/Linux 마다 달라서
// 같은 파일이 OS 에 따라 다르게 분류되지 않도록 여기 먼저 둔다.
var extTypes = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".mkv":  "video/x-matroska",
	".webm": "video/webm",
	".mov":  "video/quicktime",
	".avi":  "video/x-msvideo",
	".wmv":  "video/x-ms-wmv",
	".mpg":  "video/mpeg",
	".mpeg": "video/mpeg",
	".m2ts": "video/mp2t",
	".3gp":  "video/3gpp",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".flac": "audio/flac",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/opus",
	".wma":  "audio/x-ms-wma",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".avif": "image/avif",
	".heic": "image/heic",
	".heif": "image/heif",
	".bmp":  "image/bmp",
	".svg":  "image/svg+xml",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	// 카메라 RAW. 브라우저가 바로 보여 주지는 못하지만 사진이므로 image 로 분류한다.
	".arw": "image/x-sony-arw",
	".srf": "image/x-sony-srf",
	".sr2": "image/x-sony-sr2",
	".dng": "image/x-adobe-dng",
	".cr2": "image/x-canon-cr2",
	".cr3": "image/x-canon-cr3",
	".nef": "image/x-nikon-nef",
	".nrw": "image/x-nikon-nrw",
	".raf": "image/x-fuji-raf",
	".orf": "image/x-olympus-orf",
	".rw2": "image/x-panasonic-rw2",
	".pef": "image/x-pentax-pef",
}

// detectMIME 은 확장자와 파일 앞부분(head)으로 MIME 타입을 정한다.
// 클라이언트가 보낸 Content-Type 은 믿지 않는다.
func detectMIME(ext string, head []byte) string {
	if t, ok := extTypes[ext]; ok {
		return t
	}
	sniffed := http.DetectContentType(head)
	if !isGeneric(sniffed) {
		return sniffed
	}
	if ext != "" {
		if t := mime.TypeByExtension(ext); t != "" {
			return t
		}
	}
	return sniffed
}

func isGeneric(t string) bool {
	return t == "application/octet-stream" || strings.HasPrefix(t, "text/plain")
}

// kindOf 는 MIME 타입을 video / image / audio / other 로 나눈다.
func kindOf(mimeType string) string {
	mt, _, err := mime.ParseMediaType(mimeType)
	if err != nil {
		return KindOther
	}
	switch {
	case strings.HasPrefix(mt, "video/"):
		return KindVideo
	case strings.HasPrefix(mt, "image/"):
		return KindImage
	case strings.HasPrefix(mt, "audio/"):
		return KindAudio
	}
	return KindOther
}

// safeExt 는 저장 파일명에 붙일 확장자를 고른다. 영문 소문자와 숫자만 허용한다.
func safeExt(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if len(ext) < 2 || len(ext) > 10 {
		return ""
	}
	for _, c := range ext[1:] {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return ""
		}
	}
	return ext
}

// cleanName 은 업로드된 파일명에서 경로 부분을 떼고 길이를 제한한다.
// 원래 이름은 DB 에만 저장하고 디스크 파일명에는 쓰지 않는다.
func cleanName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 255 {
		name = string(r[:255])
	}
	if name == "" {
		name = "untitled"
	}
	return name
}
