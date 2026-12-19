package autotag

import (
	"context"
	"image"
	_ "image/jpeg" // 파생본은 JPEG
	"math"
	"os"
)

// Builtin 은 AI 없이 색 통계만으로 알 수 있는 태그(흑백, 야간)를 붙인다.
// 설치할 것이 없어서 기본으로 켜 두고, 내용 분류(인물·풍경 등)는 다른 분석기가 맡는다.
type Builtin struct{}

func (Builtin) Name() string { return "builtin" }

func (Builtin) Analyze(ctx context.Context, img Image) ([]Label, error) {
	f, err := os.Open(img.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	st := colorStats(m)
	var out []Label
	// 흑백: 거의 모든 픽셀의 채도가 낮다.
	if st.colorful < 0.02 {
		out = append(out, Label{Tag: "monochrome", Confidence: 0.95 - st.colorful*10})
	}
	// 야간: 전체가 어둡고, 아주 밝은 부분(조명)만 조금 있다.
	if st.meanLuma < 0.22 && st.dark > 0.6 {
		c := 0.6 + (0.22-st.meanLuma)*1.5
		out = append(out, Label{Tag: "night", Confidence: math.Min(c, 0.9)})
	}
	return out, nil
}

type stats struct {
	meanLuma float64 // 평균 밝기 0~1
	dark     float64 // 어두운(밝기 0.25 미만) 픽셀 비율
	colorful float64 // 채도가 눈에 띄는(0.15 이상) 픽셀 비율
}

// colorStats 는 최대 약 4만 개 픽셀을 골고루 뽑아 통계를 낸다.
func colorStats(m image.Image) stats {
	b := m.Bounds()
	step := int(math.Max(1, math.Sqrt(float64(b.Dx()*b.Dy())/40000)))
	var n, dark, colorful int
	var sum float64
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r, g, bl, _ := m.At(x, y).RGBA()
			rf, gf, bf := float64(r)/65535, float64(g)/65535, float64(bl)/65535
			l := 0.2126*rf + 0.7152*gf + 0.0722*bf
			mx := math.Max(rf, math.Max(gf, bf))
			mn := math.Min(rf, math.Min(gf, bf))
			sat := 0.0
			if mx > 0.04 {
				sat = (mx - mn) / mx
			}
			sum += l
			if l < 0.25 {
				dark++
			}
			if sat >= 0.15 && mx > 0.08 {
				colorful++
			}
			n++
		}
	}
	if n == 0 {
		return stats{}
	}
	return stats{meanLuma: sum / float64(n), dark: float64(dark) / float64(n), colorful: float64(colorful) / float64(n)}
}
