// Package exifmeta 는 사진 파일에서 촬영 기기, 촬영 시각, 촬영 설정, 위치 같은 메타데이터를 읽는다.
//
// 지원 형식:
//   - JPEG (APP1 Exif), PNG (eXIf 청크)
//   - TIFF 기반 RAW: Sony ARW, Adobe DNG, Nikon NEF, Pentax PEF, Olympus ORF 등
//   - HEIF/HEIC/AVIF (iPhone 기본 형식): meta 박스의 Exif 항목
//
// 외부 라이브러리 없이 필요한 태그만 읽는다. 파일을 처음부터 끝까지 읽지 않고
// io.ReaderAt 으로 필요한 위치만 읽으므로 수십 MB 짜리 RAW 도 가볍다.
package exifmeta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"
)

// ErrNoMetadata 는 형식을 알 수 없거나 EXIF 가 없을 때 돌려준다.
var ErrNoMetadata = errors.New("exifmeta: no metadata")

// Meta 는 사진 한 장의 메타데이터다. 없는 값은 0 또는 빈 문자열이다.
type Meta struct {
	Make  string // 제조사 (EXIF 원문, 예: "SONY", "Apple")
	Model string // 모델 (EXIF 원문, 예: "ILCE-7M4", "iPhone 15 Pro")

	// TakenAt 은 촬영 시각(카메라에 설정된 현지 시각), "2006-01-02T15:04:05" 모양.
	// TakenOffset 은 UTC 와의 차이("+09:00"). 카메라가 기록하지 않았으면 빈 문자열이다.
	TakenAt     string
	TakenOffset string

	Width, Height int
	Orientation   int // EXIF Orientation 1~8

	LensModel    string
	ISO          int
	ExposureTime string  // "1/250", "2" (초)
	FNumber      float64 // 2.8
	FocalLength  float64 // mm

	GPS *GPS
}

// GPS 는 촬영 위치(십진 도)다.
type GPS struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// Empty 는 쓸 만한 정보가 하나도 없는지 알려준다.
func (m Meta) Empty() bool {
	return m.Make == "" && m.Model == "" && m.TakenAt == "" && m.Width == 0 && m.GPS == nil
}

// Extract 는 r(크기 size)의 사진 메타데이터를 읽는다.
func Extract(r io.ReaderAt, size int64) (Meta, error) {
	var head [16]byte
	n, _ := r.ReadAt(head[:], 0)
	h := head[:n]
	var m Meta
	var err error
	switch {
	case len(h) >= 3 && h[0] == 0xFF && h[1] == 0xD8 && h[2] == 0xFF:
		err = parseJPEG(r, size, &m)
	case len(h) >= 4 && (bytes.Equal(h[:4], []byte("II*\x00")) || bytes.Equal(h[:4], []byte("MM\x00*"))):
		err = parseTIFF(r, 0, &m)
	case len(h) >= 12 && string(h[4:8]) == "ftyp":
		err = parseISOBMFF(r, size, &m)
	case len(h) >= 8 && bytes.Equal(h[:8], []byte("\x89PNG\r\n\x1a\n")):
		err = parsePNG(r, size, &m)
	default:
		return Meta{}, ErrNoMetadata
	}
	if err != nil {
		if m.Empty() {
			return Meta{}, err
		}
		return m, nil // 일부라도 읽었으면 쓴다
	}
	if m.Empty() {
		return Meta{}, ErrNoMetadata
	}
	return m, nil
}

// parseJPEG 는 JPEG 마커를 따라가며 APP1 Exif 와 SOF(이미지 크기)를 찾는다.
func parseJPEG(r io.ReaderAt, size int64, m *Meta) error {
	pos := int64(2)
	foundExif := false
	var sofW, sofH int
	for pos+4 <= size {
		var hdr [4]byte
		if _, err := r.ReadAt(hdr[:], pos); err != nil {
			break
		}
		if hdr[0] != 0xFF {
			break
		}
		marker := hdr[1]
		if marker == 0xFF { // 채움 바이트
			pos++
			continue
		}
		if marker == 0xD9 || marker == 0xDA { // EOI, SOS: 그 뒤는 이미지 데이터
			break
		}
		if marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 {
			pos += 2
			continue
		}
		segLen := int64(binary.BigEndian.Uint16(hdr[2:]))
		if segLen < 2 {
			break
		}
		data := pos + 4
		switch {
		case marker == 0xE1 && !foundExif && segLen >= 8:
			var id [6]byte
			if _, err := r.ReadAt(id[:], data); err == nil && string(id[:]) == "Exif\x00\x00" {
				seg := io.NewSectionReader(r, data+6, segLen-8)
				if err := parseTIFF(seg, 0, m); err == nil {
					foundExif = true
				}
			}
		case isSOF(marker) && segLen >= 7:
			var sof [5]byte
			if _, err := r.ReadAt(sof[:], data); err == nil {
				sofH = int(binary.BigEndian.Uint16(sof[1:]))
				sofW = int(binary.BigEndian.Uint16(sof[3:]))
			}
		}
		pos += 2 + segLen
	}
	// 실제 디코딩되는 크기는 SOF 가 정확하다 (EXIF 값은 편집 프로그램이 안 고쳐 두기도 함).
	if sofW > 0 && sofH > 0 {
		m.Width, m.Height = sofW, sofH
	}
	if !foundExif && m.Width == 0 {
		return ErrNoMetadata
	}
	return nil
}

func isSOF(marker byte) bool {
	return marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC
}

// parsePNG 는 eXIf 청크(EXIF)와 IHDR(크기)을 읽는다.
func parsePNG(r io.ReaderAt, size int64, m *Meta) error {
	pos := int64(8)
	found := false
	for pos+8 <= size {
		var hdr [8]byte
		if _, err := r.ReadAt(hdr[:], pos); err != nil {
			break
		}
		n := int64(binary.BigEndian.Uint32(hdr[:4]))
		typ := string(hdr[4:8])
		data := pos + 8
		switch typ {
		case "IHDR":
			var wh [8]byte
			if _, err := r.ReadAt(wh[:], data); err == nil {
				m.Width = int(binary.BigEndian.Uint32(wh[:4]))
				m.Height = int(binary.BigEndian.Uint32(wh[4:]))
			}
		case "eXIf":
			if err := parseTIFF(io.NewSectionReader(r, data, n), 0, m); err == nil {
				found = true
			}
		case "IDAT", "IEND":
			// EXIF 는 보통 IDAT 앞에 있다. 뒤에 붙는 경우는 드물어 여기서 멈춘다.
			if typ == "IEND" || found {
				pos = size
				continue
			}
		}
		pos = data + n + 4 // CRC
	}
	if !found && m.Width == 0 {
		return ErrNoMetadata
	}
	return nil
}

var exifTimeRe = regexp.MustCompile(`^(\d{4})[:\-](\d{2})[:\-](\d{2})[ T](\d{2}):(\d{2}):(\d{2})`)
var offsetRe = regexp.MustCompile(`^[+\-]\d{2}:\d{2}$`)

// parseExifTime 은 "2024:05:01 13:45:10" 을 "2024-05-01T13:45:10" 으로 바꾼다.
// 빈 값이나 "0000:00:00 00:00:00" 같은 잘못된 값이면 빈 문자열이다.
func parseExifTime(s, offset string) (string, string) {
	mm := exifTimeRe.FindStringSubmatch(strings.TrimSpace(s))
	if mm == nil || mm[1] == "0000" || mm[2] == "00" || mm[3] == "00" {
		return "", ""
	}
	if mm[2] > "12" || mm[3] > "31" || mm[4] > "23" || mm[5] > "59" || mm[6] > "60" {
		return "", ""
	}
	t := mm[1] + "-" + mm[2] + "-" + mm[3] + "T" + mm[4] + ":" + mm[5] + ":" + mm[6]
	offset = strings.TrimSpace(offset)
	if !offsetRe.MatchString(offset) {
		offset = ""
	}
	return t, offset
}

// 제조사 이름을 보기 좋게 맞춘다. EXIF 에는 "NIKON CORPORATION", "SONY" 같은 원문이 들어 있다.
var makeAliases = []struct{ prefix, name string }{
	{"apple", "Apple"},
	{"sony", "Sony"},
	{"canon", "Canon"},
	{"nikon", "Nikon"},
	{"fujifilm", "Fujifilm"},
	{"olympus", "Olympus"},
	{"om digital", "OM System"},
	{"panasonic", "Panasonic"},
	{"samsung", "Samsung"},
	{"google", "Google"},
	{"leica", "Leica"},
	{"ricoh", "Ricoh"},
	{"pentax", "Pentax"},
	{"dji", "DJI"},
	{"gopro", "GoPro"},
	{"xiaomi", "Xiaomi"},
	{"huawei", "Huawei"},
	{"lg", "LG"},
	{"hasselblad", "Hasselblad"},
	{"sigma", "Sigma"},
}

// BrandName 은 EXIF 제조사 원문을 보기 좋은 이름으로 바꾼다 ("NIKON CORPORATION" → "Nikon").
func BrandName(mk string) string {
	mk = collapseSpaces(mk)
	low := strings.ToLower(mk)
	for _, a := range makeAliases {
		if strings.HasPrefix(low, a.prefix) {
			return a.name
		}
	}
	return mk
}

// DeviceLabel 은 화면에 보여 줄 기기 이름이다 ("Sony ILCE-7M4", "Apple iPhone 15 Pro").
// 모델 이름에 제조사가 이미 들어 있으면("Canon EOS R5") 두 번 쓰지 않는다.
func DeviceLabel(mk, model string) string {
	brand := BrandName(mk)
	model = collapseSpaces(model)
	switch {
	case brand == "":
		return model
	case model == "":
		return brand
	case strings.HasPrefix(strings.ToLower(model), strings.ToLower(brand)):
		return model
	}
	return brand + " " + model
}

// DeviceKey 는 기기를 묶는 키이자 API 의 device 값이다 ("sony-ilce-7m4", "apple-iphone-15-pro").
// 제조사와 모델이 모두 없으면 빈 문자열이다.
func DeviceKey(mk, model string) string {
	label := DeviceLabel(mk, model)
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(label) {
		if r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if b.Len() > 0 && !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
