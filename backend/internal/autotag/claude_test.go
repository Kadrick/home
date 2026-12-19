package autotag

import (
	"context"
	"encoding/json"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fakeClaude 는 Messages API 흉내를 낸다. 받은 요청 본문을 기록하고 reply 를 텍스트로 돌려준다.
func fakeClaude(t *testing.T, stop, reply string, got *map[string]any) *Claude {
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
	return NewClaude("", option.WithBaseURL(srv.URL), option.WithAPIKey("test"), option.WithMaxRetries(0))
}

func TestClaudeRequestAndParse(t *testing.T) {
	var req map[string]any
	c := fakeClaude(t, "end_turn", `{"labels":[{"tag":"cosplay","confidence":0.92},{"tag":"indoor","confidence":0.7}]}`, &req)
	img := writeJPEG(t, func(x, y int) color.Color { return color.RGBA{200, 100, 50, 255} })

	got, err := c.Analyze(context.Background(), Image{Path: img, MimeType: "image/jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Tag != "cosplay" || got[0].Confidence != 0.92 {
		t.Fatalf("got %+v", got)
	}

	if req["model"] != DefaultClaudeModel {
		t.Errorf("model %v", req["model"])
	}
	if req["fallbacks"] != "default" || !strings.Contains(req["_beta"].(string), "server-side-fallback") {
		t.Errorf("fallbacks %v beta %v", req["fallbacks"], req["_beta"])
	}
	oc := req["output_config"].(map[string]any)
	format := oc["format"].(map[string]any)
	if format["type"] != "json_schema" || oc["effort"] != "low" {
		t.Errorf("output_config %v", oc)
	}
	schema, _ := json.Marshal(format["schema"])
	if !strings.Contains(string(schema), `"monochrome"`) {
		t.Errorf("schema should list vocabulary: %s", schema)
	}
	content := req["messages"].([]any)[0].(map[string]any)["content"].([]any)
	image := content[0].(map[string]any)
	src := image["source"].(map[string]any)
	if image["type"] != "image" || src["media_type"] != "image/jpeg" || src["data"] == "" {
		t.Errorf("image block %v", image["type"])
	}
	if text := content[1].(map[string]any)["text"].(string); !strings.Contains(text, "cosplay:") {
		t.Errorf("prompt should list tags: %s", text)
	}
}

func TestClaudeRefusalAndBadJSON(t *testing.T) {
	img := writeJPEG(t, func(x, y int) color.Color { return color.White })
	var req map[string]any
	if _, err := fakeClaude(t, "refusal", "", &req).Analyze(context.Background(), Image{Path: img}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refusal: %v", err)
	}
	if _, err := fakeClaude(t, "max_tokens", `{"labels":[`, &req).Analyze(context.Background(), Image{Path: img}); err == nil {
		t.Fatal("bad JSON: want error")
	}
}
