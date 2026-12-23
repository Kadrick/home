package aifiles

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	dir     string
	args    []string
	broken  map[string]bool // 실행되지 않는 환경 (폴더 이름)
	busy    bool
	cmdErr  error
	cleaner *Cleaner
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{dir: t.TempDir(), broken: map[string]bool{}}
	f.cleaner = New(Options{
		Tools: []Tool{
			{Name: "autotag", Dir: filepath.Join(f.dir, "autotag"), ModelParts: []string{"tokenizer_config.json"}},
			{Name: "autoadjust", Dir: filepath.Join(f.dir, "autoadjust")},
			{Name: "cutout", Dir: filepath.Join(f.dir, "cutout"), ModelFiles: []string{"a.onnx", "b.onnx"}},
		},
		Commands: func() ([]string, error) { return f.args, f.cmdErr },
		Works:    func(venv string) bool { return !f.broken[filepath.Base(filepath.Dir(venv))+"/"+filepath.Base(venv)] },
		Busy:     func() bool { return f.busy },
		Log:      slog.New(slog.DiscardHandler),
	})
	return f
}

// add 는 오래전에 만든 파일을 둔다.
func (f *fixture) add(t *testing.T, rel, text string) {
	t.Helper()
	path := filepath.Join(f.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f.age(t, time.Hour)
}

func (f *fixture) age(t *testing.T, d time.Duration) {
	t.Helper()
	old := time.Now().Add(-d)
	filepath.WalkDir(f.dir, func(p string, _ os.DirEntry, _ error) error { return os.Chtimes(p, old, old) })
}

func (f *fixture) items(t *testing.T) map[string]Item {
	t.Helper()
	list, err := f.cleaner.List()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Item{}
	for _, it := range list {
		m[it.ID] = it
	}
	return m
}

func (f *fixture) path(rel string) string { return filepath.Join(f.dir, filepath.FromSlash(rel)) }

func (f *fixture) installed(t *testing.T) {
	f.add(t, "autotag/venv/pyvenv.cfg", "home = C:\\Python312\nversion = 3.12.4\n")
	f.add(t, "autotag/venv-gpu/pyvenv.cfg", "home = /usr/bin\nversion = 3.13.1\n")
	f.add(t, "autotag/model/tokenizer_config.json", "{}")
	f.add(t, "autotag/clip_tagger.py", "x")
	f.add(t, "autoadjust/venv/pyvenv.cfg", "")
	f.add(t, "autoadjust/model.json", "배운 모델")
	f.add(t, "cutout/venv/pyvenv.cfg", "")
	f.add(t, "cutout/model/a.onnx", "aaaa")
	f.add(t, "cutout/model/b.onnx", "bb")
	f.args = []string{
		filepath.ToSlash(f.path("autotag/venv-gpu/bin/python")), f.path("autotag/clip_tagger.py"), "--model=" + f.path("autotag/model"),
		f.path("autoadjust/venv/bin/python"), f.path("autoadjust/autoadjust.py"),
		f.path("cutout/venv/bin/python"), "--model", f.path("cutout/model"),
	}
}

func TestList(t *testing.T) {
	f := newFixture(t)
	if got := f.items(t); len(got) != 0 {
		t.Errorf("설치 전 = %v", got)
	}
	f.installed(t)
	f.add(t, "autotag/tmpab12/models--openai--clip/blob", "half")
	f.add(t, "autotag/tmpmine/note.txt", "모르는 폴더")
	f.add(t, "cutout/model/b.onnx.part", "h")

	got := f.items(t)
	want := map[string]struct {
		kind            Kind
		used, removable bool
	}{
		"autotag/venv":             {KindEnv, false, true}, // venv-gpu 와 이름 앞부분만 같다
		"autotag/venv-gpu":         {KindEnv, true, false},
		"autotag/model":            {KindModel, true, false},
		"autotag/tmpab12":          {KindLeftover, false, true},
		"autoadjust/venv":          {KindEnv, true, false},
		"cutout/venv":              {KindEnv, true, false},
		"cutout/model/a.onnx":      {KindModel, true, false},
		"cutout/model/b.onnx":      {KindModel, false, true},
		"cutout/model/b.onnx.part": {KindLeftover, false, true},
	}
	if len(got) != len(want) {
		t.Errorf("%d개, %d개여야 한다: %v", len(got), len(want), got)
	}
	for id, w := range want {
		if g := got[id]; g.Kind != w.kind || g.Used != w.used || g.Removable != w.removable || g.Broken {
			t.Errorf("%s = %+v", id, g)
		}
	}
	if v := got["autotag/venv"]; v.Python != "3.12.4" || v.PythonHome != `C:\Python312` {
		t.Errorf("python = %+v", v)
	}
	if got["cutout/model/a.onnx"].Bytes != 4 {
		t.Errorf("bytes = %d", got["cutout/model/a.onnx"].Bytes)
	}
}

func TestRemove(t *testing.T) {
	f := newFixture(t)
	f.installed(t)
	freed, err := f.cleaner.Remove([]string{"cutout/model/b.onnx", "autotag/venv", "cutout/model/b.onnx"})
	if err != nil || freed < 3 {
		t.Fatalf("freed %d, %v", freed, err)
	}
	for _, gone := range []string{"autotag/venv", "cutout/model/b.onnx"} {
		if exists(f.path(gone)) {
			t.Errorf("%s 이 남았다", gone)
		}
	}
	for _, kept := range []string{"autotag/venv-gpu/pyvenv.cfg", "autotag/clip_tagger.py", "autoadjust/model.json", "cutout/model/a.onnx"} {
		if !exists(f.path(kept)) {
			t.Errorf("%s 이 지워졌다", kept)
		}
	}
	if left, _ := filepath.Glob(f.path("*/" + trashPrefix + "*")); len(left) != 0 {
		t.Errorf("임시 폴더가 남았다: %v", left)
	}
}

func TestRemoveRefuses(t *testing.T) {
	f := newFixture(t)
	f.installed(t)
	for _, c := range []struct {
		id   string
		want error
	}{
		{"autotag/venv-gpu", ErrInUse},
		{"autotag/clip_tagger.py", ErrUnknown},
		{"autoadjust/model.json", ErrUnknown},
		{"autotag/../autoadjust/venv", ErrUnknown},
		{"../../etc", ErrUnknown},
	} {
		// 지울 수 있는 것과 함께 보내도 아무것도 지우지 않는다
		if _, err := f.cleaner.Remove([]string{"autotag/venv", c.id}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.id, err)
		}
	}
	f.busy = true
	if _, err := f.cleaner.Remove([]string{"autotag/venv"}); !errors.Is(err, ErrBusy) {
		t.Errorf("설치 중: %v", err)
	}
	f.busy, f.cmdErr = false, errors.New("설정을 못 읽음")
	if _, err := f.cleaner.Remove([]string{"autotag/venv"}); err == nil {
		t.Error("무엇을 쓰는지 모르면 지우면 안 된다")
	}
	if !exists(f.path("autotag/venv")) {
		t.Error("거절했는데 지워졌다")
	}
}

// 서버가 실행하지 못하는 환경은 설정에 연결돼 있어도 지우고 다시 설치할 수 있다.
func TestBrokenEnvIsRemovable(t *testing.T) {
	f := newFixture(t)
	f.installed(t)
	f.broken["autoadjust/venv"] = true
	if it := f.items(t)["autoadjust/venv"]; !it.Used || !it.Broken || !it.Removable {
		t.Errorf("%+v", it)
	}
	// 받다 만 모델도 마찬가지다
	os.Remove(f.path("autotag/model/tokenizer_config.json"))
	f.age(t, time.Hour)
	if it := f.items(t)["autotag/model"]; !it.Broken || !it.Removable {
		t.Errorf("%+v", it)
	}
}

func TestRecentIsKept(t *testing.T) {
	f := newFixture(t)
	f.installed(t)
	os.WriteFile(f.path("autotag/venv/new.txt"), nil, 0o644) // 터미널에서 설치하는 중
	if it := f.items(t)["autotag/venv"]; !it.Recent || it.Removable {
		t.Errorf("%+v", it)
	}
}

// 쓰는 환경이 다른 환경의 Python 으로 만들어졌으면 바탕이 된 환경도 지우지 않는다.
func TestBaseEnvIsKept(t *testing.T) {
	f := newFixture(t)
	f.installed(t)
	f.add(t, "autotag/venv-gpu/pyvenv.cfg", "home = "+f.path("autotag/venv/bin")+"\n")
	if it := f.items(t)["autotag/venv"]; !it.Used || it.Removable {
		t.Errorf("%+v", it)
	}
}

func TestLeftoverTrash(t *testing.T) {
	f := newFixture(t)
	f.add(t, "autotag/"+trashPrefix+"1/venv/x", "xx")
	f.age(t, 0)
	id := "autotag/" + trashPrefix + "1"
	if it := f.items(t)[id]; it.Kind != KindLeftover || !it.Removable {
		t.Fatalf("%+v", it)
	}
	if _, err := f.cleaner.Remove([]string{id}); err != nil || exists(f.path(id)) {
		t.Errorf("%v", err)
	}
}

func TestSymlinkIsIgnored(t *testing.T) {
	f := newFixture(t)
	f.add(t, "other/keep.txt", "x")
	os.MkdirAll(f.path("autotag"), 0o755)
	if err := os.Symlink(f.path("other"), f.path("autotag/venv")); err != nil {
		t.Skip(err)
	}
	if got := f.items(t); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
