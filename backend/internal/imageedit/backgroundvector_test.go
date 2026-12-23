package imageedit

import (
	"errors"
	"maps"
	"math"
	"testing"
)

func TestBackgroundVector(t *testing.T) {
	var none *Background
	if none.Amount() != nil || (&Background{Mask: []byte("x")}).Amount() != nil {
		t.Fatal("지우기만 한 편집은 배울 값이 없다")
	}
	a := (&Background{Mask: []byte("x"), Blur: 0.5, Brightness: -0.2}).Amount()
	v := a.Vector()
	if !maps.Equal(v, map[string]float64{"background.blur": 0.5, "background.brightness": -0.2}) {
		t.Fatalf("vector = %v", v)
	}
	if got := BackgroundFromVector(v); got == nil || *got != *a {
		t.Fatalf("round trip = %+v", got)
	}
	got := BackgroundFromVector(map[string]float64{"background.blur": 1.4, "background.mute": -0.3, "background.brightness": 0.02, "exposure": 1})
	if got == nil || *got != (BackgroundAmount{Blur: 1}) {
		t.Fatalf("clamped = %+v", got)
	}
	if got := BackgroundFromVector(map[string]float64{"background.blur": 0.04, "background.mute": math.NaN()}); got != nil {
		t.Fatalf("noise = %+v", got)
	}
}

func TestBackgroundAmountValidate(t *testing.T) {
	var none *BackgroundAmount
	if err := none.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, a := range []BackgroundAmount{{Blur: -0.1}, {Mute: 1.1}, {Brightness: math.NaN()}} {
		if err := a.Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("%+v: %v", a, err)
		}
	}
}
