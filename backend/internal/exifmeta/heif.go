package exifmeta

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// HEIF/HEIC/AVIF 는 ISO BMFF(박스) 구조다. EXIF 는 meta 박스 안에 "Exif" 형식의 항목(item)으로 들어 있다:
//
//	meta ─┬─ iinf ─ infe(item_id, item_type="Exif")
//	      ├─ iloc ─ item_id → 파일 안 위치(offset, length)
//	      └─ iprp ─ ipco ─ ispe(가로, 세로)
//
// 항목 데이터는 [4바이트 TIFF 헤더까지의 거리][...]["II*\0" TIFF] 모양이다.

var errBadBMFF = errors.New("exifmeta: bad HEIF data")

type box struct {
	typ        string
	start, end int64 // 본문(헤더 다음) 범위
}

// readBoxes 는 [start, end) 범위의 박스 목록을 읽는다.
func readBoxes(r io.ReaderAt, start, end int64) ([]box, error) {
	var out []box
	pos := start
	for pos+8 <= end && len(out) < 256 {
		var hdr [16]byte
		if _, err := r.ReadAt(hdr[:8], pos); err != nil {
			return out, err
		}
		size := int64(binary.BigEndian.Uint32(hdr[:4]))
		typ := string(hdr[4:8])
		hdrLen := int64(8)
		switch size {
		case 0: // 파일 끝까지
			size = end - pos
		case 1: // 64비트 크기
			if _, err := r.ReadAt(hdr[8:16], pos+8); err != nil {
				return out, err
			}
			size = int64(binary.BigEndian.Uint64(hdr[8:16]))
			hdrLen = 16
		}
		if size < hdrLen || pos+size > end {
			return out, errBadBMFF
		}
		out = append(out, box{typ: typ, start: pos + hdrLen, end: pos + size})
		pos += size
	}
	return out, nil
}

func findBox(boxes []box, typ string) (box, bool) {
	for _, b := range boxes {
		if b.typ == typ {
			return b, true
		}
	}
	return box{}, false
}

// bmff 는 박스 본문을 순서대로 읽는 도우미다.
type bmff struct {
	r   io.ReaderAt
	pos int64
	end int64
	err error
}

func (b *bmff) read(n int) []byte {
	if b.err != nil {
		return make([]byte, n)
	}
	buf := make([]byte, n)
	if b.pos+int64(n) > b.end {
		b.err = errBadBMFF
		return buf
	}
	if _, err := b.r.ReadAt(buf, b.pos); err != nil {
		b.err = err
	}
	b.pos += int64(n)
	return buf
}

func (b *bmff) u8() uint8   { return b.read(1)[0] }
func (b *bmff) u16() uint16 { return binary.BigEndian.Uint16(b.read(2)) }
func (b *bmff) u32() uint32 { return binary.BigEndian.Uint32(b.read(4)) }

// uintN 은 0, 4, 8 바이트 크기의 정수를 읽는다 (iloc 의 가변 길이 필드).
func (b *bmff) uintN(size int) uint64 {
	switch size {
	case 0:
		return 0
	case 4:
		return uint64(b.u32())
	case 8:
		return binary.BigEndian.Uint64(b.read(8))
	}
	b.err = fmt.Errorf("%w: field size %d", errBadBMFF, size)
	return 0
}

func parseISOBMFF(r io.ReaderAt, size int64, m *Meta) error {
	top, err := readBoxes(r, 0, size)
	if len(top) == 0 {
		return errBadBMFF
	}
	meta, ok := findBox(top, "meta")
	if !ok {
		if err != nil {
			return err
		}
		return ErrNoMetadata
	}
	// meta 는 FullBox: version(1) + flags(3) 다음에 자식 박스가 온다.
	children, _ := readBoxes(r, meta.start+4, meta.end)

	if iprp, ok := findBox(children, "iprp"); ok {
		readISPE(r, iprp, m)
	}

	iinf, ok1 := findBox(children, "iinf")
	iloc, ok2 := findBox(children, "iloc")
	if !ok1 || !ok2 {
		return ErrNoMetadata
	}
	exifID, ok := findExifItem(r, iinf)
	if !ok {
		return ErrNoMetadata
	}
	off, length, ok := itemLocation(r, iloc, exifID)
	if !ok || length < 10 || off+length > size {
		return errBadBMFF
	}
	var skip [4]byte
	if _, err := r.ReadAt(skip[:], off); err != nil {
		return err
	}
	tiffStart := off + 4 + int64(binary.BigEndian.Uint32(skip[:]))
	if tiffStart >= off+length {
		return errBadBMFF
	}
	sec := io.NewSectionReader(r, tiffStart, off+length-tiffStart)
	w, h := m.Width, m.Height
	if err := parseTIFF(sec, 0, m); err != nil {
		return err
	}
	// HEIC 의 EXIF 크기 값은 타일 크기 등으로 틀린 경우가 있어 ispe(전체 이미지 크기)를 우선한다.
	if w > 0 && h > 0 {
		m.Width, m.Height = w, h
	}
	return nil
}

// findExifItem 은 iinf 에서 item_type 이 "Exif" 인 항목 번호를 찾는다.
func findExifItem(r io.ReaderAt, iinf box) (uint32, bool) {
	b := &bmff{r: r, pos: iinf.start, end: iinf.end}
	version := b.u8()
	b.read(3)
	if version == 0 {
		b.u16()
	} else {
		b.u32()
	}
	if b.err != nil {
		return 0, false
	}
	entries, _ := readBoxes(r, b.pos, iinf.end)
	for _, e := range entries {
		if e.typ != "infe" {
			continue
		}
		eb := &bmff{r: r, pos: e.start, end: e.end}
		v := eb.u8()
		eb.read(3)
		if v < 2 {
			continue // 옛 형식에는 item_type 이 없다
		}
		var id uint32
		if v == 2 {
			id = uint32(eb.u16())
		} else {
			id = eb.u32()
		}
		eb.u16() // protection index
		typ := string(eb.read(4))
		if eb.err == nil && typ == "Exif" {
			return id, true
		}
	}
	return 0, false
}

// itemLocation 은 iloc 에서 항목의 파일 안 위치를 찾는다 (첫 extent 만, construction_method 0 만).
func itemLocation(r io.ReaderAt, iloc box, itemID uint32) (int64, int64, bool) {
	b := &bmff{r: r, pos: iloc.start, end: iloc.end}
	version := b.u8()
	b.read(3)
	sizes := b.u16()
	offSize := int(sizes >> 12)
	lenSize := int(sizes >> 8 & 0xF)
	baseSize := int(sizes >> 4 & 0xF)
	idxSize := 0
	if version == 1 || version == 2 {
		idxSize = int(sizes & 0xF)
	}
	var count uint32
	if version < 2 {
		count = uint32(b.u16())
	} else {
		count = b.u32()
	}
	for i := uint32(0); i < count && b.err == nil; i++ {
		var id uint32
		if version < 2 {
			id = uint32(b.u16())
		} else {
			id = b.u32()
		}
		method := uint16(0)
		if version == 1 || version == 2 {
			method = b.u16() & 0xF
		}
		b.u16() // data_reference_index
		base := b.uintN(baseSize)
		extents := b.u16()
		var firstOff, firstLen uint64
		for j := uint16(0); j < extents && b.err == nil; j++ {
			if idxSize > 0 {
				b.uintN(idxSize)
			}
			o := b.uintN(offSize)
			l := b.uintN(lenSize)
			if j == 0 {
				firstOff, firstLen = o, l
			}
		}
		if b.err != nil {
			return 0, 0, false
		}
		if id == itemID {
			if method != 0 || extents == 0 {
				return 0, 0, false
			}
			off := base + firstOff
			if off > 1<<50 || firstLen > 1<<30 {
				return 0, 0, false
			}
			return int64(off), int64(firstLen), true
		}
	}
	return 0, 0, false
}

// readISPE 는 iprp/ipco 의 ispe 중 가장 큰 크기(주 이미지)를 m 에 넣는다.
func readISPE(r io.ReaderAt, iprp box, m *Meta) {
	kids, _ := readBoxes(r, iprp.start, iprp.end)
	ipco, ok := findBox(kids, "ipco")
	if !ok {
		return
	}
	props, _ := readBoxes(r, ipco.start, ipco.end)
	for _, p := range props {
		if p.typ != "ispe" {
			continue
		}
		b := &bmff{r: r, pos: p.start, end: p.end}
		b.read(4)
		w, h := int(b.u32()), int(b.u32())
		if b.err == nil && w*h > m.Width*m.Height {
			m.Width, m.Height = w, h
		}
	}
}
