package autoadjust

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
		`{"brightness":0.21,"contrast":-1.7,"saturation":-0.0004,"warmth":0.05,"reason":" 피부를 조금 밝게 "}`, &req)
	if c.Name() != DefaultTeacherModel {
		t.Fatalf("name %s", c.Name())
	}
	base := imageedit.Adjust{Brightness: 0.1, Contrast: 0.25}
	adj, reason, err := c.Grade(context.Background(), jpegFile(t), base)
	if err != nil {
		t.Fatal(err)
	}
	// -1~1 로 자르고 소수 셋째 자리로
	if adj != (imageedit.Adjust{Brightness: 0.21, Contrast: -1, Saturation: 0, Warmth: 0.05}) || reason != "피부를 조금 밝게" {
		t.Fatalf("got %+v %q", adj, reason)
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
	c := fakeClaude(t, "pastel film look", "end_turn", `{"brightness":0,"contrast":0,"saturation":0,"warmth":0,"reason":""}`, &req)
	if _, _, err := c.Grade(context.Background(), jpegFile(t), imageedit.Adjust{}); err != nil {
		t.Fatal(err)
	}
	text := req["messages"].([]any)[0].(map[string]any)["content"].([]any)[1].(map[string]any)["text"].(string)
	if !strings.Contains(text, "pastel film look") || strings.Contains(text, "cosplay") {
		t.Errorf("style not used: %s", text)
	}
	if _, _, err := fakeClaude(t, "", "refusal", "", &req).Grade(context.Background(), jpegFile(t), imageedit.Adjust{}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refusal: %v", err)
	}
	if _, _, err := fakeClaude(t, "", "max_tokens", `{"brightness":`, &req).Grade(context.Background(), jpegFile(t), imageedit.Adjust{}); err == nil {
		t.Fatal("bad JSON: want error")
	}
	if _, _, err := c.Grade(context.Background(), filepath.Join(t.TempDir(), "none.jpg"), imageedit.Adjust{}); err == nil {
		t.Fatal("missing file: want error")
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
