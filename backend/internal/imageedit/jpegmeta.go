package imageedit

import (
	"bytes"
	"encoding/binary"
)

// jpegMeta 는 원본 JPEG 에서 편집본으로 옮길 메타데이터다.
type jpegMeta struct {
	// Orientation 은 EXIF 방향 값(1~8)이다. 없으면 1.
	Orientation int
	// segments 는 편집본에 그대로 넣을 APP1(EXIF)·APP2(ICC 색 프로필) 세그먼트다.
	// EXIF 의 방향 값은 이미 1 로 바꿔 둔다 (편집본은 픽셀을 바로 세워서 저장하므로).
	segments [][]byte
}

var (
	exifHeader = []byte("Exif\x00\x00")
	iccHeader  = []byte("ICC_PROFILE\x00")
)

// readJPEGMeta 는 JPEG 의 앞부분(SOS 전까지)에서 EXIF 방향과 옮길 세그먼트를 찾는다.
// 형식이 이상해도 오류 없이 찾은 만큼만 돌려준다.
func readJPEGMeta(data []byte) jpegMeta {
	meta := jpegMeta{Orientation: 1}
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return meta
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return meta
		}
		marker := data[pos+1]
		if marker == 0xFF { // 채움 바이트
			pos++
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // SOS, EOI: 메타데이터 끝
			return meta
		}
		if marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 {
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
			seg := bytes.Clone(data[pos:end])
			if o, off := exifOrientation(seg[4+len(exifHeader):]); o != 0 {
				meta.Orientation = o
				patchOrientation(seg[4+len(exifHeader):], off)
			}
			meta.segments = append(meta.segments, seg)
		case marker == 0xE2 && bytes.HasPrefix(body, iccHeader):
			meta.segments = append(meta.segments, bytes.Clone(data[pos:end]))
		}
		pos = end
	}
	return meta
}

// exifOrientation 은 TIFF 구조의 IFD0 에서 방향 태그(0x0112)를 찾아
// 값(1~8)과 값이 있는 위치를 돌려준다. 없거나 잘못됐으면 0.
func exifOrientation(tiff []byte) (orientation, offset int) {
	if len(tiff) < 8 {
		return 0, 0
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0, 0
	}
	ifd := int(bo.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 0, 0
	}
	n := int(bo.Uint16(tiff[ifd:]))
	for i := range n {
		e := ifd + 2 + i*12
		if e+12 > len(tiff) {
			return 0, 0
		}
		if bo.Uint16(tiff[e:]) != 0x0112 {
			continue
		}
		if bo.Uint16(tiff[e+2:]) != 3 { // SHORT
			return 0, 0
		}
		v := int(bo.Uint16(tiff[e+8:]))
		if v < 1 || v > 8 {
			return 0, 0
		}
		return v, e + 8
	}
	return 0, 0
}

func patchOrientation(tiff []byte, offset int) {
	if string(tiff[:2]) == "II" {
		binary.LittleEndian.PutUint16(tiff[offset:], 1)
	} else {
		binary.BigEndian.PutUint16(tiff[offset:], 1)
	}
}

// insertSegments 는 인코딩한 JPEG 의 SOI 바로 뒤에 세그먼트를 넣는다.
func insertSegments(jpeg []byte, segments [][]byte) []byte {
	if len(segments) == 0 || len(jpeg) < 2 {
		return jpeg
	}
	size := len(jpeg)
	for _, s := range segments {
		size += len(s)
	}
	out := make([]byte, 0, size)
	out = append(out, jpeg[:2]...)
	for _, s := range segments {
		out = append(out, s...)
	}
	return append(out, jpeg[2:]...)
}
