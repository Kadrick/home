package preview

import (
	"bytes"
	"encoding/binary"
)

// jpegMeta 는 원본 JPEG 에서 파생본에 필요한 정보다.
type jpegMeta struct {
	orientation orientation // EXIF 방향 (없으면 1)
	icc         [][]byte    // APP2 ICC_PROFILE 세그먼트들 (마커 포함, 그대로 옮긴다)
}

var (
	exifHeader = []byte("Exif\x00\x00")
	iccHeader  = []byte("ICC_PROFILE\x00")
)

// readJPEGMeta 는 JPEG 앞부분(SOS 전까지)에서 EXIF 방향과 ICC 프로필을 찾는다.
// 형식이 이상해도 오류 없이 찾은 만큼만 돌려준다.
func readJPEGMeta(data []byte) jpegMeta {
	meta := jpegMeta{orientation: 1}
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return meta
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return meta
		}
		marker := data[pos+1]
		switch {
		case marker == 0xFF: // 채움 바이트
			pos++
			continue
		case marker == 0xDA || marker == 0xD9: // SOS, EOI: 메타데이터 끝
			return meta
		case marker >= 0xD0 && marker <= 0xD7 || marker == 0x01: // 길이 없는 마커
			pos += 2
			continue
		}
		size := int(binary.BigEndian.Uint16(data[pos+2:]))
		end := pos + 2 + size
		if size < 2 || end > len(data) {
			return meta
		}
		body := data[pos+4 : end]
		switch {
		case marker == 0xE1 && bytes.HasPrefix(body, exifHeader):
			if o := exifOrientation(body[len(exifHeader):]); o.valid() {
				meta.orientation = o
			}
		case marker == 0xE2 && bytes.HasPrefix(body, iccHeader):
			meta.icc = append(meta.icc, data[pos:end])
		}
		pos = end
	}
	return meta
}

// exifOrientation 은 TIFF 구조(EXIF 본문)의 IFD0 에서 Orientation(0x0112) 값을 읽는다. 없으면 0.
func exifOrientation(tiff []byte) orientation {
	if len(tiff) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(tiff[:4]) {
	case "II*\x00":
		bo = binary.LittleEndian
	case "MM\x00*":
		bo = binary.BigEndian
	default:
		return 0
	}
	ifd := int(bo.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 0
	}
	n := int(bo.Uint16(tiff[ifd:]))
	for i := range n {
		e := ifd + 2 + i*12
		if e+12 > len(tiff) {
			return 0
		}
		if bo.Uint16(tiff[e:]) != 0x0112 {
			continue
		}
		// 형식 SHORT(3), 개수 1 → 값은 엔트리 안(오프셋 8)에 바로 들어 있다.
		if bo.Uint16(tiff[e+2:]) != 3 {
			return 0
		}
		return orientation(bo.Uint16(tiff[e+8:]))
	}
	return 0
}

// insertSegments 는 JPEG(SOI 로 시작) 의 SOI 바로 뒤에 segs 를 넣는다.
func insertSegments(jpg []byte, segs [][]byte) []byte {
	if len(segs) == 0 || len(jpg) < 2 {
		return jpg
	}
	n := len(jpg)
	for _, s := range segs {
		n += len(s)
	}
	out := make([]byte, 0, n)
	out = append(out, jpg[:2]...)
	for _, s := range segs {
		out = append(out, s...)
	}
	return append(out, jpg[2:]...)
}
