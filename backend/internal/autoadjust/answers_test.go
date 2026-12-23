package autoadjust

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

// scene 은 seed 마다 색 배치가 다른 그림이다. 크기를 바꿔도 같은 장면이다.
func scene(seed, w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			fx, fy := x*256/w, y*256/h
			img.Set(x, y, color.RGBA{uint8(fx * (seed + 1)), uint8(fy + seed*70), uint8((fx + fy) / 2 * seed), 255})
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// scenePreviews 는 사진 id 마다 정해 둔 장면을 썸네일로 준다.
type scenePreviews struct {
	t      *testing.T
	scenes map[string]int
}

func (p scenePreviews) Preview(_ context.Context, m media.Media, size gallery.Size) (string, error) {
	seed, ok := p.scenes[m.ID]
	if !ok || size != gallery.SizeThumb {
		return "", gallery.ErrNoPreview
	}
	path := filepath.Join(p.t.TempDir(), m.ID+".jpg")
	return path, os.WriteFile(path, encodeJPEG(p.t, scene(seed, 640, 427), 82), 0o644)
}

func TestImportFindsMyPhotos(t *testing.T) {
	s, store, log := newFake(t, "ok", Config{})
	ctx := context.Background()
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		store.photo(t, id)
	}
	store.photos[0].SHA256 = "abc123"
	store.photos[1].Name, store.photos[2].Name = "IMG_1.JPG", "IMG_1.JPG" // 카메라가 번호를 다시 쓴 두 장
	store.photos[4].Name = "IMG_9.JPG"                                    // 이름은 같지만 다른 사진
	edited := jpegMedia("copy")
	edited.SourceID, edited.SHA256 = "a", "eee" // 편집본에는 붙이지 않는다
	store.photos = append(store.photos, edited)
	s.SetPreviews(scenePreviews{t, map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6}})
	if st := s.Status(ctx); st.Teacher != "" {
		t.Fatalf("previews alone must not turn the teacher on: %+v", st)
	}

	look := func(seed int) []byte { // 줄이고 세게 압축한 사본에서 잰 생김새
		img, err := jpeg.Decode(bytes.NewReader(encodeJPEG(t, scene(seed, 300, 200), 60)))
		if err != nil {
			t.Fatal(err)
		}
		return Look(img)
	}
	fix := imageedit.Adjust{Brightness: 0.2}
	res, err := s.Import(ctx, []Answer{
		{Name: "renamed.jpg", SHA256: "ABC123", Adjust: fix, Grade: &imageedit.Grade{Exposure: 0.1}, Reason: "밝게", Origin: "claude-opus-5-6"},
		{Name: "img_1.jpg", Look: look(3), Adjust: fix},
		{Name: "IMG_9.JPG", Look: look(4), Adjust: fix}, // 이름이 같은 e 가 아니라 생김새가 같은 d
		{Name: "f.jpg", Adjust: fix},                    // 이름뿐이지만 하나밖에 없다
		{Name: "IMG_1.JPG", Adjust: fix},                // b 하나가 남았다
		{Name: "gone.jpg", Look: look(0), Adjust: fix},
		{Name: "copy.jpg", SHA256: "eee", Adjust: fix},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range res.Matched {
		got[m.Name] = m.MediaID
	}
	want := map[string]string{"renamed.jpg": "a", "img_1.jpg": "c", "IMG_9.JPG": "d", "f.jpg": "f", "IMG_1.JPG": "b"}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(res.Missing, []string{"gone.jpg", "copy.jpg"}) {
		t.Fatalf("matched %v missing %v, want %v", got, res.Missing, want)
	}
	seeds, _ := s.Seeds()
	if len(seeds) != 5 || seeds[0].SourceID != "a" || seeds[0].Grade.Exposure != 0.1 || seeds[0].Reason != "밝게" || seeds[0].Origin != "claude-opus-5-6" {
		t.Fatalf("seeds = %+v", seeds)
	}

	// 저절로 다시 배운다.
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if st := s.Status(ctx); st.Samples == 5 && !st.Training {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("not trained: %+v", st)
		}
	}
	if sent := trainedOn(t, log); len(sent) != 5 || sent[0].Baseline != (imageedit.Adjust{Contrast: 0.2}) || sent[0].Extra["exposure"] != 0.1 {
		t.Fatalf("learner got %+v", sent)
	}

	// 내보낸 파일을 빈 서버에 그대로 넣으면 같은 값이 된다.
	store.pairs = append(store.pairs, media.EditPair{EditID: "e1", Source: store.photos[1], Recipe: `{"adjust":{"contrast":-0.2},"grade":{"tint":0.1}}`})
	out, err := s.Export(ctx)
	if err != nil || len(out) != 5 {
		t.Fatalf("export %+v %v", out, err)
	}
	if mine := out[0]; mine.MediaID != "b" || mine.Origin != OriginMe || mine.Adjust.Contrast != -0.2 || mine.Grade.Tint != 0.1 || len(mine.Look) != lookSize {
		t.Fatalf("my edit = %+v", mine)
	}
	other, otherStore, _ := newFake(t, "ok", Config{})
	otherStore.dir, otherStore.photos = store.dir, store.photos
	if res, err := other.Import(ctx, out); err != nil || len(res.Matched) != 5 || res.Matched[0].MediaID != "b" {
		t.Fatalf("round trip %+v %v", res, err)
	}
	again, err := other.Export(ctx)
	if err != nil || len(again) != 5 || !reflect.DeepEqual(again[0].Grade, out[0].Grade) || again[1].Reason != "밝게" {
		t.Fatalf("exported again = %+v %v", again, err)
	}
	waitTrained(other)

	// 다시 가져오면 바꾼다 (두 번 쌓이지 않는다).
	if _, err := s.Import(ctx, []Answer{{SHA256: "abc123", Adjust: imageedit.Adjust{Brightness: 0.4}}}); err != nil {
		t.Fatal(err)
	}
	if seeds, _ = s.Seeds(); len(seeds) != 5 || seeds[4].Adjust.Brightness != 0.4 {
		t.Fatalf("after second import = %+v", seeds)
	}
	waitTrained(s)
}

// waitTrained 는 뒤에서 도는 학습이 끝나기를 기다린다 (임시 폴더를 지우기 전에).
func waitTrained(s *Service) {
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if st := s.Status(context.Background()); !st.Training && st.Samples > 0 {
			return
		}
	}
}

func trainedOn(t *testing.T, log string) []sample {
	t.Helper()
	raw, _ := os.ReadFile(log)
	var sent []sample
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	return sent
}

// 학습기를 설치하기 전에 가져온 값은 보관했다가, 설치하고 서버를 켜면 배운다.
func TestImportBeforeInstall(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	m := jpegMedia("a")
	m.Name = "a.jpg"
	builtin, store, _ := newFakeIn(t, "", Config{Mode: "builtin"}, dir)
	store.photos = []media.Media{m}
	res, err := builtin.Import(ctx, []Answer{{Name: "a.jpg", Adjust: imageedit.Adjust{Brightness: 0.2}}})
	if err != nil || len(res.Matched) != 1 {
		t.Fatalf("import: %+v %v", res, err)
	}
	if st := builtin.Status(ctx); st.Available != 1 || st.Samples != 0 {
		t.Fatalf("status: %+v", st)
	}
	s, store, _ := newFakeIn(t, "ok", Config{}, dir)
	store.photo(t, "a")
	s.Start(t.Context())
	for deadline := time.Now().Add(10 * time.Second); s.Status(ctx).Samples != 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("imported values were not learned after install")
		}
	}
}

func TestImportRejects(t *testing.T) {
	ctx := context.Background()
	ok := []Answer{{Name: "a.jpg"}}
	s, _, _ := newFake(t, "ok", Config{})
	for name, answers := range map[string][]Answer{
		"empty":          nil,
		"too many":       make([]Answer, MaxAnswers+1),
		"bad value":      {{Name: "a.jpg", Adjust: imageedit.Adjust{Brightness: 3}}},
		"bad background": {{Name: "a.jpg", Background: &imageedit.BackgroundAmount{Blur: 2}}},
		"bad grade":      {{Name: "a.jpg", Grade: &imageedit.Grade{Sharpness: -1}}},
	} {
		if _, err := s.Import(ctx, answers); !errors.Is(err, ErrBadAnswers) {
			t.Errorf("%s: %v", name, err)
		}
	}
	res, err := s.Import(ctx, ok)
	if err != nil || len(res.Matched) != 0 || !reflect.DeepEqual(res.Missing, []string{"a.jpg"}) {
		t.Fatalf("no photos: %+v %v", res, err)
	}
}
