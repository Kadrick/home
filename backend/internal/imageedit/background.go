package imageedit

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
)

// Background 는 인물은 그대로 두고 배경만 정리하는 값이다. 0 이면 그대로다.
//
// 리터치한 다음, 회전·반전·자르기보다 먼저 적용한다. 마스크도 EXIF 방향만 바로 세운 원본 기준이라
// 나중에 사진을 돌리거나 잘라도 어긋나지 않는다.
//
// 계산식은 웹(web/src/lib/edit/background.ts)과 똑같아야 미리보기와 저장본이 같다.
// 두 쪽 테스트가 testdata/background.json 의 같은 정답을 확인한다.
type Background struct {
	// Mask 는 사진 전체를 덮는 PNG(JSON 에서는 base64)다. 크기는 사진과 달라도 되고 긴 변 MaxMaskSide 까지다.
	// 빨강 = 인물(남길 정도), 초록 = 지울 자리(둘레 배경으로 채움).
	Mask []byte `json:"mask,omitempty"`
	// Blur 는 배경을 흐리는 정도(0~1)다.
	Blur float64 `json:"blur"`
	// Mute 는 배경의 색을 누르는 정도(0~1)다. 튀는 색일수록 많이 누른다.
	Mute float64 `json:"mute"`
	// Brightness 는 배경 밝기(-1~1)다. + 면 하얗게, - 면 어둡게.
	Brightness float64 `json:"brightness"`
}

// MaxMaskSide 는 마스크 한 변의 최대 픽셀 수다.
const MaxMaskSide = 2048

const (
	// 배경은 긴 변을 이만큼 줄인 그림에서 채우고 흐린다.
	backgroundPlane = 1024
	// 지운 자리를 채운 뒤 이음매를 고르는 흐림 (긴 변 비율).
	fillSigma = 0.006
	// blur 1 일 때의 흐림 (긴 변 비율). 뒤에 선 사람의 모양이 사라질 정도다.
	blurSigma = 0.05
	// blur 가 이 값의 역수보다 작을 때는 흐린 그림을 조금만 섞어서 0 과 자연스럽게 이어진다.
	blurRamp = 5
	// 인물·지울 자리가 조금이라도 섞인 픽셀은 배경 색을 낼 때 빼서, 인물 둘레에 색이 번지지 않게 한다.
	holeGain = 4

	muteBase   = 0.4 // mute 1 일 때 옅은 색도 누르는 정도
	muteVivid  = 0.4 // 이보다 진한 색은 mute 1 에서 회색이 된다
	brightGain = 0.8
)

func (b *Background) validate() error {
	bad := func(msg string) error { return fmt.Errorf("%w: background.%s", ErrInvalidRecipe, msg) }
	if !(b.Blur >= 0 && b.Blur <= 1) {
		return bad("blur 는 0 ~ 1 이어야 합니다")
	}
	if !(b.Mute >= 0 && b.Mute <= 1) {
		return bad("mute 는 0 ~ 1 이어야 합니다")
	}
	if !(b.Brightness >= -1 && b.Brightness <= 1) {
		return bad("brightness 는 -1 ~ 1 이어야 합니다")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b.Mask))
	if err != nil {
		return bad("mask 는 PNG 여야 합니다")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxMaskSide || cfg.Height > MaxMaskSide {
		return bad(fmt.Sprintf("mask 는 한 변이 %d 픽셀 이하여야 합니다", MaxMaskSide))
	}
	return nil
}

// masks 는 마스크 PNG 를 인물과 지울 자리(0~1)로 나눈다.
func (b *Background) masks() (subject, erase *plane, err error) {
	src, err := png.Decode(bytes.NewReader(b.Mask))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: background.mask: %v", ErrInvalidRecipe, err)
	}
	img := toNRGBA(src)
	w, h := img.Rect.Dx(), img.Rect.Dy()
	subject, erase = newPlane(w, h), newPlane(w, h)
	for y := range h {
		row := img.Pix[y*img.Stride:]
		for x := range w {
			subject.v[y*w+x] = float32(row[x*4]) / 255
			erase.v[y*w+x] = float32(row[x*4+1]) / 255
		}
	}
	return subject, erase, nil
}

func newPlane(w, h int) *plane { return &plane{w: w, h: h, v: make([]float32, w*h)} }

func (b *Background) apply(img *image.NRGBA) error {
	subject, erase, err := b.masks()
	if err != nil {
		return err
	}
	applyBackground(img, subject, erase, b)
	return nil
}

// applyBackground 는 배경 정리를 제자리에서 적용한다. img 는 방향을 바로 세운 원본이다.
func applyBackground(img *image.NRGBA, subject, erase *plane, b *Background) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	fill, weight := shrinkColors(img, subject, erase)
	fillHoles(fill, weight)
	long := float64(max(fill[0].w, fill[0].h))

	// 채운 자리는 이음매가 보이지 않게 한 번 고른다.
	for _, p := range fill {
		soft := &plane{w: p.w, h: p.h, v: append([]float32(nil), p.v...)}
		boxBlur(soft, fillSigma*long)
		for i, k := range weight.v {
			p.v[i] = float32(float64(p.v[i])*float64(k) + float64(soft.v[i])*(1-float64(k)))
		}
	}
	blurred := fill
	if b.Blur > 0 {
		for c, p := range fill {
			blurred[c] = &plane{w: p.w, h: p.h, v: append([]float32(nil), p.v...)}
			boxBlur(blurred[c], blurSigma*math.Pow(b.Blur, 1.5)*long)
		}
	}
	mix := min(1, b.Blur*blurRamp)

	parallelRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+w*4]
			for x := range w {
				keep := subject.at(x, y, w, h)
				if keep >= 1 {
					continue
				}
				gone := erase.at(x, y, w, h)
				var v [3]float64
				for c := range 3 {
					v[c] = float64(row[x*4+c]) / 255
					if gone > 0 {
						v[c] += (fill[c].at(x, y, w, h) - v[c]) * gone
					}
					if mix > 0 {
						v[c] += (blurred[c].at(x, y, w, h) - v[c]) * mix
					}
				}
				v = b.tone(v)
				for c := range 3 {
					o := float64(row[x*4+c])
					row[x*4+c] = to8(255*v[c] + (o-255*v[c])*keep)
				}
			}
		}
	})
}

// tone 은 배경 한 점의 색을 누르고 밝기를 바꾼다.
func (b *Background) tone(v [3]float64) [3]float64 {
	if b.Mute > 0 {
		chroma := max(v[0], v[1], v[2]) - min(v[0], v[1], v[2])
		k := 1 - b.Mute*(muteBase+(1-muteBase)*smooth(chroma/muteVivid))
		l := lumaR*v[0] + lumaG*v[1] + lumaB*v[2]
		for c := range 3 {
			v[c] = l + (v[c]-l)*k
		}
	}
	for c := range 3 {
		if b.Brightness > 0 {
			v[c] += (1 - v[c]) * b.Brightness * brightGain
		} else {
			v[c] *= 1 + b.Brightness*brightGain
		}
	}
	return v
}

// shrinkColors 는 줄인 사진(0~1)과, 배경 색을 낼 때 픽셀마다 믿을 정도(인물·지울 자리는 0)를 만든다.
func shrinkColors(img *image.NRGBA, subject, erase *plane) (color [3]*plane, weight *plane) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	scale := min(1, float64(backgroundPlane)/float64(max(w, h)))
	pw, ph := max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
	sum := make([][3]uint32, pw*ph)
	count := make([]uint32, pw*ph)
	for y := range h {
		row := img.Pix[y*img.Stride:]
		oy := y * ph / h * pw
		for x := range w {
			i := oy + x*pw/w
			for c := range 3 {
				sum[i][c] += uint32(row[x*4+c])
			}
			count[i]++
		}
	}
	for c := range 3 {
		color[c] = newPlane(pw, ph)
		for i := range sum {
			color[c].v[i] = float32(float64(sum[i][c]) / float64(count[i]) / 255)
		}
	}
	weight = newPlane(pw, ph)
	for y := range ph {
		for x := range pw {
			weight.v[y*pw+x] = float32(max(0, 1-holeGain*subject.at(x, y, pw, ph)) * max(0, 1-holeGain*erase.at(x, y, pw, ph)))
		}
	}
	return color, weight
}

// fillHoles 는 weight 가 0 인 자리를 둘레의 색으로 메운다. 절반씩 줄이며 아는 색만 평균 내고,
// 다시 키우면서 빈 자리에만 넣는다(push-pull). 큰 구멍도 부드러운 그러데이션으로 채워진다.
func fillHoles(color [3]*plane, weight *plane) {
	w, h := weight.w, weight.h
	if w == 1 && h == 1 {
		return
	}
	hw, hh := (w+1)/2, (h+1)/2
	small, sw := [3]*plane{newPlane(hw, hh), newPlane(hw, hh), newPlane(hw, hh)}, newPlane(hw, hh)
	for y := range hh {
		for x := range hw {
			var sum [3]float64
			total := 0.0
			for j := y * 2; j < min(h, y*2+2); j++ {
				for i := x * 2; i < min(w, x*2+2); i++ {
					k := float64(weight.v[j*w+i])
					total += k
					for c := range 3 {
						sum[c] += k * float64(color[c].v[j*w+i])
					}
				}
			}
			if total > 0 {
				for c := range 3 {
					small[c].v[y*hw+x] = float32(sum[c] / total)
				}
				sw.v[y*hw+x] = float32(min(1, total))
			}
		}
	}
	fillHoles(small, sw)
	for y := range h {
		for x := range w {
			i := y*w + x
			k := float64(weight.v[i])
			if k >= 1 {
				continue
			}
			for c := range 3 {
				color[c].v[i] = float32(float64(color[c].v[i])*k + small[c].at(x, y, w, h)*(1-k))
			}
		}
	}
}

// IsZero 는 배경을 바꾸지 않는 값인지 알려준다. 지울 자리가 있으면 바꾸는 것이다.
func (b *Background) IsZero() bool {
	if b == nil {
		return true
	}
	if b.Blur != 0 || b.Mute != 0 || b.Brightness != 0 {
		return false
	}
	_, erase, err := b.masks()
	if err != nil {
		return false
	}
	for _, v := range erase.v {
		if v > 0 {
			return false
		}
	}
	return true
}
