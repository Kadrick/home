package imageedit

import (
	"math"
	"sort"
)

// AutoMethod 는 자동 보정 방식의 이름이다. 나중에 AI 모델로 바꾸면 이름도 바꾼다.
const AutoMethod = "auto-levels-v1"

// 자동 보정이 너무 세지 않게 막는 값들.
const (
	autoSamples    = 250_000 // 이 정도 픽셀만 고르게 뽑아서 본다
	autoLowTarget  = 0.02    // 어두운 끝(하위 0.5%)을 여기로
	autoHighTarget = 0.97    // 밝은 끝(상위 0.5%)을 여기로
	autoStrength   = 0.8     // 계산한 보정을 이만큼만 적용
	autoMidTarget  = 0.46    // 중간 밝기 목표
)

// AutoAdjust 는 사진을 분석해 자동 보정 값을 계산한다. 원본은 바꾸지 않는다.
//
// 지금은 AI 모델 없이 사진 보정 프로그램의 "자동 레벨"과 같은 방식이다:
//   - 회색 세계 가정으로 색 틀어짐(너무 푸르거나 노란 것)을 색온도로 조금 되돌리고
//   - 밝기 분포의 양 끝(0.5%, 99.5%)을 펴서 대비를 맞추고
//   - 중간 밝기가 너무 어둡거나 밝으면 밝기를 옮기고
//   - 색이 흐린 사진은 채도를 살짝 올린다.
func AutoAdjust(data []byte, mimeType string) (Adjust, error) {
	img, _, err := decode(data, mimeType)
	if err != nil {
		return Adjust{}, err
	}
	pix := img.Pix
	n := len(pix) / 4
	step := max(1, n/autoSamples)

	type px struct{ r, g, b float64 }
	samples := make([]px, 0, n/step+1)
	var sumR, sumB, sumChroma float64
	for i := 0; i < n; i += step {
		p := pix[i*4 : i*4+4]
		if p[3] < 128 { // 투명한 부분은 빼고 본다
			continue
		}
		s := px{float64(p[0]) / 255, float64(p[1]) / 255, float64(p[2]) / 255}
		samples = append(samples, s)
		sumR += s.r
		sumB += s.b
		sumChroma += max(s.r, s.g, s.b) - min(s.r, s.g, s.b)
	}
	if len(samples) == 0 {
		return Adjust{}, nil
	}
	count := float64(len(samples))

	var a Adjust

	// 1) 색온도: R 평균과 B 평균을 가깝게. 노을처럼 원래 따뜻한 사진을 망치지 않게 절반만.
	meanR, meanB := sumR/count, sumB/count
	if meanR+meanB > 0.02 {
		ratio := (meanB - meanR) / (meanR + meanB)
		if math.Abs(ratio) > 0.03 {
			a.Warmth = clamp(ratio/warmthGain*0.5, -0.4, 0.4)
		}
	}

	// 2) 대비·밝기: 색온도를 적용한 밝기 분포의 양 끝을 편다.
	gr, gb := 1+warmthGain*a.Warmth, 1-warmthGain*a.Warmth
	lum := make([]float64, len(samples))
	for i, s := range samples {
		lum[i] = min(1, 0.2126*s.r*gr+0.7152*s.g+0.0722*s.b*gb)
	}
	sort.Float64s(lum)
	lo := lum[int(0.005*count)]
	hi := lum[min(len(lum)-1, int(0.995*count))]
	mid := lum[len(lum)/2]

	k, m := 1.0, 1.0
	if hi-lo > 0.05 {
		// y = k·(m·x - 0.5) + 0.5 에서 y(lo)=lowTarget, y(hi)=highTarget 를 푼다.
		km := min(1.8, (autoHighTarget-autoLowTarget)/(hi-lo))
		k = 2 * (km*lo + 0.5 - autoLowTarget)
		if k > 0.1 {
			m = km / k
		} else {
			k = 1
		}
	}
	// 대비를 줄이는 쪽(이미 대비가 센 사진)은 건드리지 않는다.
	k = max(1, k)
	// 펴고 난 뒤의 중간 밝기가 목표와 멀면 밝기를 더 옮긴다.
	if after := k*(m*mid-0.5) + 0.5; after > 0.02 && after < 0.98 {
		m *= math.Pow(autoMidTarget/after, 0.5)
	}
	a.Contrast = clamp((k-1)*autoStrength, 0, 0.5)
	a.Brightness = clamp((m-1)/brightnessGain*autoStrength, -0.5, 0.6)

	// 3) 채도: 흐린 사진만 조금.
	chroma := sumChroma / count
	switch {
	case chroma < 0.02: // 흑백 사진
	case chroma < 0.08:
		a.Saturation = 0.25
	case chroma < 0.18:
		a.Saturation = 0.15
	case chroma < 0.3:
		a.Saturation = 0.06
	}

	a.Brightness = round3(a.Brightness)
	a.Contrast = round3(a.Contrast)
	a.Saturation = round3(a.Saturation)
	a.Warmth = round3(a.Warmth)
	return a, nil
}

func clamp(v, lo, hi float64) float64 { return min(hi, max(lo, v)) }

func round3(v float64) float64 {
	r := math.Round(v*1000) / 1000
	if r == 0 {
		return 0 // -0 대신 0
	}
	return r
}
