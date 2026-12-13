// Package exiftest 는 테스트용 사진 파일(JPEG, TIFF RAW, HEIC, PNG)을 메타데이터와 함께 만든다.
// 실제 카메라 파일을 저장소에 넣지 않고도 EXIF 처리 경로를 검사할 수 있게 한다.
package exiftest

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
)

// Photo 는 만들 파일에 넣을 메타데이터다. 빈 값은 넣지 않는다.
type Photo struct {
	Make, Model    string
	DateTimeOrig   string // "2024:05:01 13:45:10"
	OffsetTimeOrig string // "+09:00"
	Orientation    uint16
	ISO            uint16
	ExposureTime   [2]uint32 // {1, 250}
	FNumber        [2]uint32 // {28, 10}
	FocalLength    [2]uint32 // {50, 1}
	LensModel      string
	PixelX, PixelY uint32
	Lat, Lon       [3][2]uint32 // 도/분/초
	LatRef, LonRef string       // "N", "E"
	BigEndian      bool
}

type entry struct {
	tag, typ uint16
	count    uint32
	data     []byte
}

type tiffBuilder struct {
	bo binary.ByteOrder
}

func (b tiffBuilder) ascii(tag uint16, s string) entry {
	d := append([]byte(s), 0)
	return entry{tag, 2, uint32(len(d)), d}
}

func (b tiffBuilder) short(tag uint16, v uint16) entry {
	d := make([]byte, 2)
	b.bo.PutUint16(d, v)
	return entry{tag, 3, 1, d}
}

func (b tiffBuilder) long(tag uint16, v uint32) entry {
	d := make([]byte, 4)
	b.bo.PutUint32(d, v)
	return entry{tag, 4, 1, d}
}

func (b tiffBuilder) rationals(tag uint16, vs ...[2]uint32) entry {
	d := make([]byte, 8*len(vs))
	for i, v := range vs {
		b.bo.PutUint32(d[i*8:], v[0])
		b.bo.PutUint32(d[i*8+4:], v[1])
	}
	return entry{tag, 5, uint32(len(vs)), d}
}

// writeIFD 는 out 끝에 IFD 를 쓰고 그 오프셋을 돌려준다. 4바이트를 넘는 값은 IFD 뒤에 붙인다.
func (b tiffBuilder) writeIFD(out *bytes.Buffer, es []entry) uint32 {
	off := uint32(out.Len())
	dataOff := off + 2 + uint32(len(es))*12 + 4
	var extra bytes.Buffer
	binary.Write(out, b.bo, uint16(len(es)))
	for _, e := range es {
		d := e.data
		binary.Write(out, b.bo, e.tag)
		binary.Write(out, b.bo, e.typ)
		binary.Write(out, b.bo, e.count)
		if len(d) <= 4 {
			var v [4]byte
			copy(v[:], d)
			out.Write(v[:])
		} else {
			binary.Write(out, b.bo, dataOff+uint32(extra.Len()))
			extra.Write(d)
			if extra.Len()%2 == 1 {
				extra.WriteByte(0)
			}
		}
	}
	binary.Write(out, b.bo, uint32(0)) // 다음 IFD 없음
	out.Write(extra.Bytes())
	return off
}

// TIFF 는 p 의 메타데이터를 담은 TIFF 구조(EXIF 블록, 또는 RAW 파일 앞부분)를 만든다.
func TIFF(p Photo) []byte {
	b := tiffBuilder{bo: binary.LittleEndian}
	var out bytes.Buffer
	if p.BigEndian {
		b.bo = binary.BigEndian
		out.WriteString("MM\x00*")
	} else {
		out.WriteString("II*\x00")
	}
	binary.Write(&out, b.bo, uint32(8))

	var exif []entry
	if p.ExposureTime[1] != 0 {
		exif = append(exif, b.rationals(0x829A, p.ExposureTime))
	}
	if p.FNumber[1] != 0 {
		exif = append(exif, b.rationals(0x829D, p.FNumber))
	}
	if p.ISO != 0 {
		exif = append(exif, b.short(0x8827, p.ISO))
	}
	if p.DateTimeOrig != "" {
		exif = append(exif, b.ascii(0x9003, p.DateTimeOrig))
	}
	if p.OffsetTimeOrig != "" {
		exif = append(exif, b.ascii(0x9011, p.OffsetTimeOrig))
	}
	if p.FocalLength[1] != 0 {
		exif = append(exif, b.rationals(0x920A, p.FocalLength))
	}
	if p.PixelX != 0 {
		exif = append(exif, b.long(0xA002, p.PixelX), b.long(0xA003, p.PixelY))
	}
	if p.LensModel != "" {
		exif = append(exif, b.ascii(0xA434, p.LensModel))
	}
	var gps []entry
	if p.LatRef != "" {
		gps = append(gps,
			b.ascii(1, p.LatRef), b.rationals(2, p.Lat[:]...),
			b.ascii(3, p.LonRef), b.rationals(4, p.Lon[:]...))
	}

	var ifd0 []entry
	if p.Make != "" {
		ifd0 = append(ifd0, b.ascii(0x010F, p.Make))
	}
	if p.Model != "" {
		ifd0 = append(ifd0, b.ascii(0x0110, p.Model))
	}
	if p.Orientation != 0 {
		ifd0 = append(ifd0, b.short(0x0112, p.Orientation))
	}
	exifIdx, gpsIdx := -1, -1
	if len(exif) > 0 {
		exifIdx = len(ifd0)
		ifd0 = append(ifd0, b.long(0x8769, 0))
	}
	if len(gps) > 0 {
		gpsIdx = len(ifd0)
		ifd0 = append(ifd0, b.long(0x8825, 0))
	}

	// IFD0 를 먼저 쓰고, 하위 IFD 를 뒤에 쓴 다음 포인터를 고친다.
	ifd0Off := b.writeIFD(&out, ifd0)
	var exifOff, gpsOff uint32
	if exifIdx >= 0 {
		exifOff = b.writeIFD(&out, exif)
	}
	if gpsIdx >= 0 {
		gpsOff = b.writeIFD(&out, gps)
	}
	raw := out.Bytes()
	patch := func(idx int, v uint32) {
		if idx >= 0 {
			b.bo.PutUint32(raw[ifd0Off+2+uint32(idx)*12+8:], v)
		}
	}
	patch(exifIdx, exifOff)
	patch(gpsIdx, gpsOff)
	return raw
}

// JPEG 은 w×h 크기의 실제로 열리는 JPEG 에 p 의 EXIF(APP1)를 넣어 만든다.
func JPEG(p Photo, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x * 255 / max(w, 1)), uint8(y * 255 / max(h, 1)), 128, 255})
		}
	}
	var enc bytes.Buffer
	jpeg.Encode(&enc, img, &jpeg.Options{Quality: 80})
	plain := enc.Bytes()

	tiff := TIFF(p)
	var out bytes.Buffer
	out.Write(plain[:2]) // SOI
	out.Write([]byte{0xFF, 0xE1})
	binary.Write(&out, binary.BigEndian, uint16(2+6+len(tiff)))
	out.WriteString("Exif\x00\x00")
	out.Write(tiff)
	out.Write(plain[2:])
	return out.Bytes()
}

// RAW 는 Sony ARW 처럼 TIFF 로 시작하는 RAW 파일을 흉내 낸다 (메타데이터 뒤에 가짜 센서 데이터).
func RAW(p Photo, padding int) []byte {
	return append(TIFF(p), make([]byte, padding)...)
}

// PNG 는 1×1 PNG 에 eXIf 청크를 넣어 만든다.
func PNG(p Photo) []byte {
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(typ string, data []byte) {
		binary.Write(&out, binary.BigEndian, uint32(len(data)))
		out.WriteString(typ)
		out.Write(data)
		crc := crc32.NewIEEE()
		crc.Write([]byte(typ))
		crc.Write(data)
		binary.Write(&out, binary.BigEndian, crc.Sum32())
	}
	chunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0})
	chunk("eXIf", TIFF(p))
	chunk("IDAT", []byte{0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0x00, 0x00, 0x03, 0x01, 0x01, 0x00})
	chunk("IEND", nil)
	return out.Bytes()
}

func bmffBox(typ string, body ...[]byte) []byte {
	n := 8
	for _, b := range body {
		n += len(b)
	}
	out := make([]byte, 8, n)
	binary.BigEndian.PutUint32(out, uint32(n))
	copy(out[4:], typ)
	for _, b := range body {
		out = append(out, b...)
	}
	return out
}

func be16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func be32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

// HEIC 는 iPhone HEIC 의 박스 구조(ftyp, meta[iinf, iloc, iprp/ispe], mdat)를 흉내 낸다.
// 실제 이미지 데이터는 없고 EXIF 항목과 크기 정보만 있다.
func HEIC(p Photo, w, h uint32) []byte {
	exifItem := append(be32(6), []byte("Exif\x00\x00")...)
	exifItem = append(exifItem, TIFF(p)...)

	ftyp := bmffBox("ftyp", []byte("heic"), be32(0), []byte("mif1heic"))
	infe := func(id uint16, typ string) []byte {
		return bmffBox("infe", []byte{2, 0, 0, 0}, be16(id), be16(0), []byte(typ), []byte{0})
	}
	iinf := bmffBox("iinf", []byte{0, 0, 0, 0}, be16(2), infe(1, "hvc1"), infe(2, "Exif"))
	ispe := func(w, h uint32) []byte { return bmffBox("ispe", []byte{0, 0, 0, 0}, be32(w), be32(h)) }
	iprp := bmffBox("iprp", bmffBox("ipco", ispe(512, 512), ispe(w, h)))

	// iloc v1: offset_size=4, length_size=4, base_offset_size=0, index_size=0
	build := func(exifOff uint32) []byte {
		body := [][]byte{{1, 0, 0, 0}, {0x44, 0x00}, be16(2),
			be16(1), be16(0), be16(0), be16(1), be32(0), be32(0),
			be16(2), be16(0), be16(0), be16(1), be32(exifOff), be32(uint32(len(exifItem)))}
		return bmffBox("iloc", body...)
	}
	meta := func(exifOff uint32) []byte {
		return bmffBox("meta", []byte{0, 0, 0, 0}, bmffBox("hdlr", make([]byte, 24)), iinf, build(exifOff), iprp)
	}
	head := append(ftyp, meta(0)...)
	exifOff := uint32(len(head) + 8)
	head = append(ftyp, meta(exifOff)...)
	return append(head, bmffBox("mdat", exifItem)...)
}
