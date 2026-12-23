package imageedit

import (
	"fmt"
	"math"
)

// BackgroundAmount 는 배경 정리 값에서 마스크를 뺀 숫자다. 마스크는 사진마다 다르지만 이 값은 취향이라
// 학습기가 배우고 보정값 파일에도 담는다.
type BackgroundAmount struct {
	Blur       float64 `json:"blur"`
	Mute       float64 `json:"mute"`
	Brightness float64 `json:"brightness"`
}

// backgroundNoise 보다 작은 추천 값은 버린다. 배경 정리는 인물을 찾느라 오래 걸리므로 티가 날 때만 추천한다.
const backgroundNoise = 0.05

func (a *BackgroundAmount) fields() map[string]*float64 {
	return map[string]*float64{
		"background.blur": &a.Blur, "background.mute": &a.Mute, "background.brightness": &a.Brightness,
	}
}

// Amount 는 마스크를 뺀 값이다. 배경을 정리하지 않았거나 지우기만 했으면 nil 이다.
func (b *Background) Amount() *BackgroundAmount {
	if b == nil || (b.Blur == 0 && b.Mute == 0 && b.Brightness == 0) {
		return nil
	}
	return &BackgroundAmount{Blur: b.Blur, Mute: b.Mute, Brightness: b.Brightness}
}

// Validate 는 값의 범위를 확인한다. nil 은 괜찮다.
func (a *BackgroundAmount) Validate() error {
	if a == nil {
		return nil
	}
	bad := func(msg string) error { return fmt.Errorf("%w: background.%s", ErrInvalidRecipe, msg) }
	if !(a.Blur >= 0 && a.Blur <= 1) {
		return bad("blur 는 0 ~ 1 이어야 합니다")
	}
	if !(a.Mute >= 0 && a.Mute <= 1) {
		return bad("mute 는 0 ~ 1 이어야 합니다")
	}
	if !(a.Brightness >= -1 && a.Brightness <= 1) {
		return bad("brightness 는 -1 ~ 1 이어야 합니다")
	}
	return nil
}

// Vector 는 학습기에 넘길 이름 붙은 숫자다 (Grade.Vector 와 같은 방식). 0 은 뺀다.
func (a *BackgroundAmount) Vector() map[string]float64 {
	out := map[string]float64{}
	if a == nil {
		return out
	}
	for name, v := range a.fields() {
		if *v != 0 {
			out[name] = *v
		}
	}
	return out
}

// BackgroundFromVector 는 Vector 의 반대다. 범위를 넘는 값은 자르고, 남는 것이 없으면 nil 이다.
func BackgroundFromVector(v map[string]float64) *BackgroundAmount {
	a := &BackgroundAmount{}
	for name, field := range a.fields() {
		x := v[name]
		if math.IsNaN(x) || math.Abs(x) < backgroundNoise {
			continue
		}
		lo := 0.0
		if name == "background.brightness" {
			lo = -1
		}
		*field = round3(clamp(x, lo, 1))
	}
	if *a == (BackgroundAmount{}) {
		return nil
	}
	return a
}
