package autotag

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

type fakeAnalyzer struct {
	mu     sync.Mutex
	name   string
	labels []Label
	err    error
	calls  int
}

func (f *fakeAnalyzer) Name() string { return f.name }
func (f *fakeAnalyzer) Analyze(ctx context.Context, img Image) ([]Label, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.labels, f.err
}

func (f *fakeAnalyzer) set(labels []Label, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labels, f.err = labels, err
}

func (f *fakeAnalyzer) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func TestVocabularyUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Vocabulary {
		if c.Tag == "" || c.Prompt == "" || c.Hint == "" || seen[c.Tag] {
			t.Errorf("bad or duplicate category %+v", c)
		}
		seen[c.Tag] = true
	}
	if !Known("landscape") || Known("selfie") {
		t.Error("Known")
	}
}

func TestCleanDropsUnknownAndClamps(t *testing.T) {
	got := clean([]Label{
		{Tag: " Landscape ", Confidence: 1.4},
		{Tag: "selfie", Confidence: 0.9},
		{Tag: "night", Confidence: math.NaN()},
		{Tag: "landscape", Confidence: 0.2}, // 중복
		{Tag: "food", Confidence: -1, Analyzer: "x"},
	}, "a")
	want := []Label{{Tag: "landscape", Confidence: 1, Analyzer: "a"}, {Tag: "food", Confidence: 0, Analyzer: "x"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestChainMergesKeepingHighestConfidence(t *testing.T) {
	a := &fakeAnalyzer{name: "a", labels: []Label{{Tag: "portrait", Confidence: 0.6}, {Tag: "night", Confidence: 0.9}}}
	b := &fakeAnalyzer{name: "b", labels: []Label{{Tag: "portrait", Confidence: 0.8}, {Tag: "cosplay", Confidence: 0.7}}}
	c := Chain{a, b}
	if c.Name() != "a+b" {
		t.Fatal(c.Name())
	}
	got, err := c.Analyze(context.Background(), Image{})
	if err != nil {
		t.Fatal(err)
	}
	want := []Label{
		{Tag: "night", Confidence: 0.9, Analyzer: "a"},
		{Tag: "portrait", Confidence: 0.8, Analyzer: "b"},
		{Tag: "cosplay", Confidence: 0.7, Analyzer: "b"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestChainPartialAndTotalFailure(t *testing.T) {
	ok := &fakeAnalyzer{name: "ok", labels: []Label{{Tag: "food", Confidence: 0.7}}}
	bad := &fakeAnalyzer{name: "bad", err: errors.New("boom")}

	got, err := Chain{bad, ok}.Analyze(context.Background(), Image{})
	var partial *PartialError
	if !errors.As(err, &partial) || len(got) != 1 || got[0].Tag != "food" {
		t.Fatalf("partial: %v %+v", err, got)
	}
	if _, err := (Chain{bad, bad}).Analyze(context.Background(), Image{}); err == nil || errors.As(err, &partial) {
		t.Fatalf("total failure should be a plain error, got %v", err)
	}
}

func writeJPEG(t *testing.T, fill func(x, y int) color.Color) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := range 48 {
		for x := range 64 {
			img.Set(x, y, fill(x, y))
		}
	}
	p := filepath.Join(t.TempDir(), "p.jpg")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return p
}

func tagsOf(ls []Label) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Tag)
	}
	return out
}

func TestBuiltin(t *testing.T) {
	cases := []struct {
		name string
		fill func(x, y int) color.Color
		want []string
	}{
		{"colorful day", func(x, y int) color.Color { return color.RGBA{uint8(x * 4), 180, uint8(255 - y*5), 255} }, nil},
		{"black and white", func(x, y int) color.Color { v := uint8(x * 4); return color.RGBA{v, v, v, 255} }, []string{"monochrome"}},
		{"night with lights", func(x, y int) color.Color {
			if x%16 == 0 && y%12 == 0 {
				return color.RGBA{255, 200, 80, 255}
			}
			return color.RGBA{10, 12, 40, 255}
		}, []string{"night"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Builtin{}.Analyze(context.Background(), Image{Path: writeJPEG(t, tc.fill)})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(tagsOf(got), tc.want) {
				t.Fatalf("got %+v want %v", got, tc.want)
			}
			for _, l := range got {
				if l.Confidence < 0.5 || l.Confidence > 1 {
					t.Errorf("confidence %v", l.Confidence)
				}
			}
		})
	}
}

func TestSplitCommand(t *testing.T) {
	got, err := SplitCommand(`"C:\Program Files\Python\python.exe"  tools\autotag\clip_tagger.py --device cpu`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`C:\Program Files\Python\python.exe`, `tools\autotag\clip_tagger.py`, "--device", "cpu"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if got, _ := SplitCommand("  "); got != nil {
		t.Fatalf("%q", got)
	}
	if _, err := SplitCommand(`"open`); err == nil {
		t.Fatal("want error")
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	c, err := ConfigFromEnv(env(nil))
	if err != nil || !reflect.DeepEqual(c.Analyzers, []string{"builtin"}) || c.MinConfidence != 0.5 || c.Timeout != 3*time.Minute {
		t.Fatalf("default: %+v %v", c, err)
	}
	if a := c.Build(nil, ""); a == nil || a.Name() != "builtin" {
		t.Fatalf("build default: %v", a)
	}

	c, err = ConfigFromEnv(env(map[string]string{
		"AUTOTAG_ANALYZERS": "builtin, command,claude", "AUTOTAG_COMMAND": "python x.py",
		"AUTOTAG_MIN_CONFIDENCE": "0.3", "AUTOTAG_TIMEOUT_SEC": "20",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if a := c.Build(nil, ""); a.Name() != "builtin+command+claude" || c.MinConfidence != 0.3 || c.Timeout != 20*time.Second {
		t.Fatalf("%+v %s", c, a.Name())
	}

	c, _ = ConfigFromEnv(env(map[string]string{"AUTOTAG_ANALYZERS": "off"}))
	if c.Build(nil, "") != nil {
		t.Fatal("off should disable")
	}

	for _, bad := range []map[string]string{
		{"AUTOTAG_ANALYZERS": "magic"},
		{"AUTOTAG_ANALYZERS": "command"},
		{"AUTOTAG_MIN_CONFIDENCE": "2"},
		{"AUTOTAG_TIMEOUT_SEC": "0"},
		{"AUTOTAG_COMMAND": `"unclosed`},
	} {
		if _, err := ConfigFromEnv(env(bad)); err == nil {
			t.Errorf("%v: want error", bad)
		}
	}
}
