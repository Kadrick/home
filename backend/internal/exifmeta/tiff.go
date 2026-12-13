package exifmeta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
)

// TIFF 태그 번호 (EXIF 2.32 기준).
const (
	tagImageWidth        = 0x0100
	tagImageHeight       = 0x0101
	tagMake              = 0x010F
	tagModel             = 0x0110
	tagOrientation       = 0x0112
	tagDateTime          = 0x0132
	tagExifIFD           = 0x8769
	tagGPSIFD            = 0x8825
	tagExposureTime      = 0x829A
	tagFNumber           = 0x829D
	tagISO               = 0x8827
	tagDateTimeOriginal  = 0x9003
	tagDateTimeDigitized = 0x9004
	tagOffsetTime        = 0x9010
	tagOffsetTimeOrig    = 0x9011
	tagFocalLength       = 0x920A
	tagPixelXDimension   = 0xA002
	tagPixelYDimension   = 0xA003
	tagLensModel         = 0xA434

	tagGPSLatitudeRef  = 0x0001
	tagGPSLatitude     = 0x0002
	tagGPSLongitudeRef = 0x0003
	tagGPSLongitude    = 0x0004
)

// TIFF 값 형식.
const (
	typeByte      = 1
	typeASCII     = 2
	typeShort     = 3
	typeLong      = 4
	typeRational  = 5
	typeUndefined = 7
	typeSLong     = 9
	typeSRational = 10
)

var typeSize = map[uint16]int{
	typeByte: 1, typeASCII: 1, typeShort: 2, typeLong: 4, typeRational: 8,
	typeUndefined: 1, typeSLong: 4, typeSRational: 8,
}

const (
	maxEntries    = 1000    // IFD 하나의 최대 항목 수 (깨진 파일 방어)
	maxValueBytes = 1 << 16 // 값 하나의 최대 크기
)

var errBadTIFF = errors.New("exifmeta: bad TIFF data")

// tiffReader 는 r 의 base 위치부터 시작하는 TIFF 구조(EXIF 블록 또는 RAW 파일 전체)를 읽는다.
// 오프셋은 모두 base 기준이다.
type tiffReader struct {
	r    io.ReaderAt
	base int64
	bo   binary.ByteOrder
}

type ifdEntry struct {
	tag   uint16
	typ   uint16
	count uint32
	raw   [4]byte // 값이 4바이트 이하면 값 자체, 아니면 오프셋
}

func newTIFFReader(r io.ReaderAt, base int64) (*tiffReader, uint32, error) {
	var hdr [8]byte
	if _, err := r.ReadAt(hdr[:], base); err != nil {
		return nil, 0, fmt.Errorf("%w: header: %v", errBadTIFF, err)
	}
	t := &tiffReader{r: r, base: base}
	switch {
	case hdr[0] == 'I' && hdr[1] == 'I':
		t.bo = binary.LittleEndian
	case hdr[0] == 'M' && hdr[1] == 'M':
		t.bo = binary.BigEndian
	default:
		return nil, 0, errBadTIFF
	}
	if t.bo.Uint16(hdr[2:]) != 42 {
		return nil, 0, errBadTIFF
	}
	return t, t.bo.Uint32(hdr[4:]), nil
}

// readIFD 는 offset 의 IFD 항목들과 다음 IFD 오프셋을 돌려준다.
func (t *tiffReader) readIFD(offset uint32) (map[uint16]ifdEntry, uint32, error) {
	var cnt [2]byte
	if _, err := t.r.ReadAt(cnt[:], t.base+int64(offset)); err != nil {
		return nil, 0, fmt.Errorf("%w: ifd count: %v", errBadTIFF, err)
	}
	n := int(t.bo.Uint16(cnt[:]))
	if n == 0 || n > maxEntries {
		return nil, 0, errBadTIFF
	}
	buf := make([]byte, n*12+4)
	if _, err := t.r.ReadAt(buf, t.base+int64(offset)+2); err != nil && !(errors.Is(err, io.EOF) && len(buf) > 4) {
		return nil, 0, fmt.Errorf("%w: ifd entries: %v", errBadTIFF, err)
	}
	entries := make(map[uint16]ifdEntry, n)
	for i := 0; i < n; i++ {
		b := buf[i*12:]
		e := ifdEntry{tag: t.bo.Uint16(b), typ: t.bo.Uint16(b[2:]), count: t.bo.Uint32(b[4:])}
		copy(e.raw[:], b[8:12])
		if _, dup := entries[e.tag]; !dup {
			entries[e.tag] = e
		}
	}
	next := t.bo.Uint32(buf[n*12:])
	return entries, next, nil
}

// value 는 항목의 값 바이트를 읽는다.
func (t *tiffReader) value(e ifdEntry) ([]byte, bool) {
	size, ok := typeSize[e.typ]
	if !ok || e.count == 0 {
		return nil, false
	}
	total := int64(size) * int64(e.count)
	if total > maxValueBytes {
		return nil, false
	}
	if total <= 4 {
		return e.raw[:total], true
	}
	buf := make([]byte, total)
	if _, err := t.r.ReadAt(buf, t.base+int64(t.bo.Uint32(e.raw[:]))); err != nil {
		return nil, false
	}
	return buf, true
}

func (t *tiffReader) str(ifd map[uint16]ifdEntry, tag uint16) string {
	e, ok := ifd[tag]
	if !ok || (e.typ != typeASCII && e.typ != typeUndefined && e.typ != typeByte) {
		return ""
	}
	b, ok := t.value(e)
	if !ok {
		return ""
	}
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
}

// uint 은 SHORT/LONG 값 하나를 읽는다.
func (t *tiffReader) uint(ifd map[uint16]ifdEntry, tag uint16) (uint32, bool) {
	e, ok := ifd[tag]
	if !ok {
		return 0, false
	}
	b, ok := t.value(e)
	if !ok {
		return 0, false
	}
	switch e.typ {
	case typeShort:
		return uint32(t.bo.Uint16(b)), true
	case typeLong, typeSLong:
		return t.bo.Uint32(b), true
	case typeByte:
		return uint32(b[0]), true
	}
	return 0, false
}

type rational struct{ num, den int64 }

func (r rational) float() (float64, bool) {
	if r.den == 0 {
		return 0, false
	}
	return float64(r.num) / float64(r.den), true
}

func (t *tiffReader) rationals(ifd map[uint16]ifdEntry, tag uint16) []rational {
	e, ok := ifd[tag]
	if !ok || (e.typ != typeRational && e.typ != typeSRational) {
		return nil
	}
	b, ok := t.value(e)
	if !ok {
		return nil
	}
	out := make([]rational, 0, e.count)
	for i := 0; i+8 <= len(b); i += 8 {
		if e.typ == typeSRational {
			out = append(out, rational{int64(int32(t.bo.Uint32(b[i:]))), int64(int32(t.bo.Uint32(b[i+4:])))})
		} else {
			out = append(out, rational{int64(t.bo.Uint32(b[i:])), int64(t.bo.Uint32(b[i+4:]))})
		}
	}
	return out
}

func (t *tiffReader) float(ifd map[uint16]ifdEntry, tag uint16) (float64, bool) {
	rs := t.rationals(ifd, tag)
	if len(rs) == 0 {
		return 0, false
	}
	f, ok := rs[0].float()
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, false
	}
	return f, true
}

// parseTIFF 는 TIFF 구조에서 메타데이터를 읽어 m 에 채운다.
func parseTIFF(r io.ReaderAt, base int64, m *Meta) error {
	t, ifd0Off, err := newTIFFReader(r, base)
	if err != nil {
		return err
	}
	ifd0, _, err := t.readIFD(ifd0Off)
	if err != nil {
		return err
	}
	m.Make = t.str(ifd0, tagMake)
	m.Model = t.str(ifd0, tagModel)
	if v, ok := t.uint(ifd0, tagOrientation); ok && v >= 1 && v <= 8 {
		m.Orientation = int(v)
	}
	dateTime := t.str(ifd0, tagDateTime)

	var orig, digitized, offOrig, offAny string
	if off, ok := t.uint(ifd0, tagExifIFD); ok {
		if exif, _, err := t.readIFD(off); err == nil {
			orig = t.str(exif, tagDateTimeOriginal)
			digitized = t.str(exif, tagDateTimeDigitized)
			offOrig = t.str(exif, tagOffsetTimeOrig)
			offAny = t.str(exif, tagOffsetTime)
			m.LensModel = t.str(exif, tagLensModel)
			if v, ok := t.uint(exif, tagISO); ok && v > 0 {
				m.ISO = int(v)
			}
			if rs := t.rationals(exif, tagExposureTime); len(rs) > 0 {
				m.ExposureTime = formatExposure(rs[0])
			}
			if f, ok := t.float(exif, tagFNumber); ok {
				m.FNumber = round(f, 1)
			}
			if f, ok := t.float(exif, tagFocalLength); ok {
				m.FocalLength = round(f, 1)
			}
			w, okW := t.uint(exif, tagPixelXDimension)
			h, okH := t.uint(exif, tagPixelYDimension)
			if okW && okH && w > 0 && h > 0 {
				m.Width, m.Height = int(w), int(h)
			}
		}
	}
	if m.Width == 0 {
		// RAW 파일처럼 EXIF 에 크기가 없으면 IFD0 의 크기를 쓴다 (RAW 는 미리보기 크기일 수 있음).
		w, okW := t.uint(ifd0, tagImageWidth)
		h, okH := t.uint(ifd0, tagImageHeight)
		if okW && okH && w > 0 && h > 0 {
			m.Width, m.Height = int(w), int(h)
		}
	}

	// 촬영 시각: 원본 촬영 시각 → 디지털화 시각 → 파일 수정 시각 순으로 쓴다.
	switch {
	case orig != "":
		m.TakenAt, m.TakenOffset = parseExifTime(orig, offOrig)
	case digitized != "":
		m.TakenAt, m.TakenOffset = parseExifTime(digitized, offAny)
	case dateTime != "":
		m.TakenAt, m.TakenOffset = parseExifTime(dateTime, offAny)
	}

	if off, ok := t.uint(ifd0, tagGPSIFD); ok {
		if gps, _, err := t.readIFD(off); err == nil {
			m.GPS = readGPS(t, gps)
		}
	}
	return nil
}

func readGPS(t *tiffReader, gps map[uint16]ifdEntry) *GPS {
	lat, okLat := dms(t.rationals(gps, tagGPSLatitude))
	lon, okLon := dms(t.rationals(gps, tagGPSLongitude))
	if !okLat || !okLon || (lat == 0 && lon == 0) {
		return nil
	}
	if strings.EqualFold(t.str(gps, tagGPSLatitudeRef), "S") {
		lat = -lat
	}
	if strings.EqualFold(t.str(gps, tagGPSLongitudeRef), "W") {
		lon = -lon
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return nil
	}
	return &GPS{Lat: round(lat, 6), Lon: round(lon, 6)}
}

// dms 는 도/분/초 세 값을 십진 도로 바꾼다.
func dms(rs []rational) (float64, bool) {
	if len(rs) < 3 {
		return 0, false
	}
	var parts [3]float64
	for i := range 3 {
		f, ok := rs[i].float()
		if !ok && rs[i].num != 0 {
			return 0, false
		}
		parts[i] = f
	}
	return parts[0] + parts[1]/60 + parts[2]/3600, true
}

func formatExposure(r rational) string {
	if r.num <= 0 || r.den <= 0 {
		return ""
	}
	if r.num < r.den {
		// 1/250 같은 모양으로. 10/2500 처럼 기록된 값도 1/250 으로 줄인다.
		return fmt.Sprintf("1/%d", int64(math.Round(float64(r.den)/float64(r.num))))
	}
	f := float64(r.num) / float64(r.den)
	if f == math.Trunc(f) {
		return fmt.Sprintf("%d", int64(f))
	}
	return fmt.Sprintf("%.1f", f)
}

func round(f float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(f*p) / p
}
