package imageedit

import "image"

// orient 은 이미지 방향 변환 8가지를 "먼저 좌우 반전(flip) → 시계 방향 90° x rot" 로 나타낸다.
type orient struct {
	flip bool
	rot  int // 0~3
}

// exifOrient 는 EXIF 방향 값을 똑바로 세우는 변환이다.
func exifOrient(v int) orient {
	switch v {
	case 2:
		return orient{flip: true}
	case 3:
		return orient{rot: 2}
	case 4:
		return orient{flip: true, rot: 2}
	case 5:
		return orient{flip: true, rot: 3}
	case 6:
		return orient{rot: 1}
	case 7:
		return orient{flip: true, rot: 1}
	case 8:
		return orient{rot: 3}
	}
	return orient{}
}

// userOrient 는 편집 화면의 "회전한 뒤 좌우 반전"을 orient 로 바꾼다.
// 반전 F 와 회전 R 사이에는 F·R = R⁻¹·F 가 성립한다.
func userOrient(rotate int, flipH bool) orient {
	r := (rotate / 90) % 4
	if flipH {
		return orient{flip: true, rot: (4 - r) % 4}
	}
	return orient{rot: r}
}

// then 은 o 를 적용한 뒤 next 를 적용하는 하나의 변환을 돌려준다.
func (o orient) then(next orient) orient {
	rot := o.rot
	if next.flip {
		rot = (4 - rot) % 4
	}
	return orient{flip: o.flip != next.flip, rot: (next.rot + rot) % 4}
}

// apply 는 src 전체에 변환을 적용한 새 이미지를 만든다.
func (o orient) apply(src *image.NRGBA) *image.NRGBA {
	if !o.flip && o.rot == 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o.rot%2 == 1 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		row := src.Pix[y*src.Stride : y*src.Stride+w*4]
		for x := range w {
			dx, dy := o.mapPoint(x, y, w, h)
			i := dy*dst.Stride + dx*4
			copy(dst.Pix[i:i+4], row[x*4:x*4+4])
		}
	}
	return dst
}

// mapPoint 는 w x h 이미지의 점 (x, y) 가 변환 뒤 어디로 가는지 계산한다.
func (o orient) mapPoint(x, y, w, h int) (int, int) {
	if o.flip {
		x = w - 1 - x
	}
	for range o.rot {
		// 시계 방향 90°: (x, y) → (h-1-y, x), 크기는 w x h → h x w
		x, y = h-1-y, x
		w, h = h, w
	}
	return x, y
}
