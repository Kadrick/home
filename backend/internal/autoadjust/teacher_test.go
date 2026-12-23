package autoadjust

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/Kadrick/home/backend/internal/imageedit"
)

// fakeClaude 는 Messages API 흉내를 낸다. 받은 요청 본문을 기록하고 reply 를 텍스트로 돌려준다.
func fakeClaude(t *testing.T, style, stop, reply string, got *map[string]any) *Claude {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, got)
		(*got)["_beta"] = r.Header.Get("anthropic-beta")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
			"stop_reason": stop,
			"content":     []any{map[string]any{"type": "text", "text": reply}},
			"usage":       map[string]any{"input_tokens": 10, "output_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	return NewClaude("", style, option.WithBaseURL(srv.URL), option.WithAPIKey("test"), option.WithMaxRetries(0))
}

func jpegFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.jpg")
	if err := os.WriteFile(path, []byte("\xff\xd8 not really a jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClaudeTeacherRequestAndParse(t *testing.T) {
	var req map[string]any
	c := fakeClaude(t, "", "end_turn",
		`{"adjust":{"brightness":0.21,"contrast":-1.7,"saturation":-0.0004,"warmth":0.05},
		  "grade":{"exposure":0.12,"highlights":-3,"shadows":0.004,"sharpness":-0.5,
		    "curve":{"shadows":-0.05,"midtones":0,"highlights":0.9},
		    "mixer":[{"color":"orange","hue":0,"saturation":-0.1,"luminance":0.15},{"color":"blue","hue":0,"saturation":0,"luminance":0}]},
		  "reason":" 피부를 조금 밝게 "}`, &req)
	if c.Name() != DefaultTeacherModel {
		t.Fatalf("name %s", c.Name())
	}
	base := imageedit.Adjust{Brightness: 0.1, Contrast: 0.25}
	got, err := c.Grade(context.Background(), jpegFile(t), base)
	if err != nil {
		t.Fatal(err)
	}
	// -1~1 로 자르고 소수 셋째 자리로
	if got.Adjust != (imageedit.Adjust{Brightness: 0.21, Contrast: -1, Saturation: 0, Warmth: 0.05}) || got.Reason != "피부를 조금 밝게" {
		t.Fatalf("got %+v", got)
	}
	// 전문 보정도 범위로 자르고, 티가 안 나는 값(그림자 0.004, 파랑)은 버린다.
	want := &imageedit.Grade{
		Exposure: 0.12, Highlights: -1,
		Mixer:  map[string]imageedit.MixerShift{"orange": {Saturation: -0.1, Luminance: 0.15}},
		Curves: &imageedit.Curves{RGB: []imageedit.CurvePoint{{X: 0, Y: 0}, {X: 0.25, Y: 0.2}, {X: 0.5, Y: 0.5}, {X: 0.75, Y: 0.95}, {X: 1, Y: 1}}},
	}
	if !reflect.DeepEqual(got.Grade, want) {
		t.Fatalf("grade = %+v, want %+v", got.Grade, want)
	}
	if err := (imageedit.Recipe{Adjust: got.Adjust, Grade: got.Grade}).Validate(); err != nil {
		t.Fatalf("answer cannot be saved as an edit: %v", err)
	}

	if req["model"] != DefaultTeacherModel {
		t.Errorf("model %v", req["model"])
	}
	if req["fallbacks"] != "default" || !strings.Contains(req["_beta"].(string), "server-side-fallback") {
		t.Errorf("fallbacks %v beta %v", req["fallbacks"], req["_beta"])
	}
	oc := req["output_config"].(map[string]any)
	format := oc["format"].(map[string]any)
	if format["type"] != "json_schema" || oc["effort"] != "medium" {
		t.Errorf("output_config %v", oc)
	}
	content := req["messages"].([]any)[0].(map[string]any)["content"].([]any)
	image := content[0].(map[string]any)
	if src := image["source"].(map[string]any); image["type"] != "image" || src["media_type"] != "image/jpeg" || src["data"] == "" {
		t.Errorf("image block %v", image)
	}
	text := content[1].(map[string]any)["text"].(string)
	for _, want := range []string{"brightness 0.100, contrast 0.250", "(1 + 0.5b)", "+10% brighter", "cosplay", "Korean"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt should contain %q:\n%s", want, text)
		}
	}
}

func TestClaudeTeacherStyleRefusalAndBadJSON(t *testing.T) {
	var req map[string]any
	c := fakeClaude(t, "pastel film look", "end_turn", `{"adjust":{"brightness":0,"contrast":0,"saturation":0,"warmth":0},"grade":{"mixer":[]},"reason":""}`, &req)
	if got, err := c.Grade(context.Background(), jpegFile(t), imageedit.Adjust{}); err != nil || got.Grade != nil {
		t.Fatalf("got %+v %v, want no grade", got, err)
	}
	text := req["messages"].([]any)[0].(map[string]any)["content"].([]any)[1].(map[string]any)["text"].(string)
	if !strings.Contains(text, "pastel film look") || strings.Contains(text, "cosplay") {
		t.Errorf("style not used: %s", text)
	}
	if _, err := fakeClaude(t, "", "refusal", "", &req).Grade(context.Background(), jpegFile(t), imageedit.Adjust{}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refusal: %v", err)
	}
	if _, err := fakeClaude(t, "", "max_tokens", `{"brightness":`, &req).Grade(context.Background(), jpegFile(t), imageedit.Adjust{}); err == nil {
		t.Fatal("bad JSON: want error")
	}
	if _, err := c.Grade(context.Background(), filepath.Join(t.TempDir(), "none.jpg"), imageedit.Adjust{}); err == nil {
		t.Fatal("missing file: want error")
	}
}

// 전문 보정에 슬라이더를 더하면 Claude 에게도 알려야 한다. 빠뜨리면 여기서 알 수 있다.
func TestClaudeTeacherKnowsEverySlider(t *testing.T) {
	asked := teacherSchema["properties"].(map[string]any)["grade"].(map[string]any)["properties"].(map[string]any)
	grade := reflect.TypeOf(imageedit.Grade{})
	for i := range grade.NumField() {
		f := grade.Field(i)
		if f.Type.Kind() != reflect.Float64 {
			continue // 곡선과 색상별 조정은 모양이 달라 따로 받는다
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if asked[name] == nil || !strings.Contains(teacherPrompt, name) {
			t.Errorf("Claude is not asked about %q (gradeSliders, teacherPrompt)", name)
		}
	}
	for _, c := range imageedit.MixerColors {
		if !strings.Contains(teacherPrompt, c.Name) {
			t.Errorf("prompt does not name the colour %q", c.Name)
		}
	}
}

func TestTeacherConfig(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c, err := ConfigFromEnv(get(map[string]string{"AUTOADJUST_TEACHER": "Claude", "AUTOADJUST_TEACHER_MODEL": "claude-sonnet-5-5", "AUTOADJUST_TEACHER_STYLE": " moody "}))
	if err != nil || c.Teacher != "claude" || c.TeacherModel != "claude-sonnet-5-5" || c.TeacherStyle != "moody" {
		t.Fatalf("%+v %v", c, err)
	}
	if tc := c.BuildTeacher(); tc == nil || tc.Name() != "claude-sonnet-5-5" {
		t.Fatalf("teacher %v", tc)
	}
	if c, _ := ConfigFromEnv(get(nil)); c.BuildTeacher() != nil {
		t.Fatal("teacher should be off by default")
	}
	if _, err := ConfigFromEnv(get(map[string]string{"AUTOADJUST_TEACHER": "gpt"})); err == nil {
		t.Fatal("unknown teacher: want error")
	}
}
