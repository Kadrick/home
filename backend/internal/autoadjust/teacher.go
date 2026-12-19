package autoadjust

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/Kadrick/home/backend/internal/imageedit"
)

// Teacher 는 사진 한 장을 보고 "이렇게 보정하면 좋겠다"는 슬라이더 값을 정해 준다.
// 학습기에 편집 기록이 없을 때 처음 몇 장의 정답(시드)을 만드는 데 쓴다.
type Teacher interface {
	// Grade 는 EXIF 를 지운 JPEG(jpegPath)와 자동 레벨 값을 받아 최종 슬라이더 값과 짧은 이유를 돌려준다.
	Grade(ctx context.Context, jpegPath string, baseline imageedit.Adjust) (imageedit.Adjust, string, error)
	// Name 은 시드에 남길 출처 (예: "claude-opus-5-5").
	Name() string
}

// DefaultTeacherModel 은 AUTOADJUST_TEACHER_MODEL 이 없을 때 쓰는 모델이다.
const DefaultTeacherModel = "claude-opus-5-5"

// DefaultTeacherStyle 은 AUTOADJUST_TEACHER_STYLE 이 없을 때 Claude 에게 주는 보정 취향이다.
const DefaultTeacherStyle = "Natural, flattering edits for cosplay and portrait photos: clean, slightly bright skin, " +
	"true-to-life costume colours, no heavy colour grading. Landscapes: natural, balanced and not oversaturated."

// Claude 는 Claude API(Messages)로 보정 값을 정하는 Teacher 다. API 키는 ANTHROPIC_API_KEY 에서 SDK 가 읽는다.
type Claude struct {
	client anthropic.Client
	model  string
	style  string
}

// NewClaude 는 Claude Teacher 를 만든다. opts 는 테스트에서 주소를 바꿀 때 쓴다.
func NewClaude(model, style string, opts ...option.RequestOption) *Claude {
	if model == "" {
		model = DefaultTeacherModel
	}
	if strings.TrimSpace(style) == "" {
		style = DefaultTeacherStyle
	}
	return &Claude{client: anthropic.NewClient(opts...), model: model, style: style}
}

func (c *Claude) Name() string { return c.model }

// 보정 식은 imageedit.Adjust.Matrix 와 같다. 모델이 숫자의 뜻을 정확히 알도록 식을 그대로 알려 준다.
const teacherPrompt = `You are a photo retoucher. Choose global colour-correction values for this photo in a simple editor.

The editor has exactly four sliders, each from -1 to 1 (0 = unchanged). They are applied to sRGB values in 0..1, in this order:
- warmth w: red x (1 + 0.2w), blue x (1 - 0.2w). Positive = warmer/yellower, negative = cooler/bluer.
- brightness b: every channel x (1 + 0.5b). So b = 0.2 is about +10%% brighter.
- contrast c: v -> (v - 0.5) x (1 + c) + 0.5.
- saturation s: CSS saturate(1 + s). s = -1 is greyscale.
Results are clipped to 0..1, so too much brightness or contrast blows out highlights.

An automatic levels tool suggested: brightness %.3f, contrast %.3f, saturation %.3f, warmth %.3f.
Use it as a starting point only; it is often too strong or misses colour casts.

The photographer's taste: %s

Return the final values you would set (not a change from the suggestion). Typical good edits are small, mostly within -0.4..0.4.
In "reason", explain the edit in one short Korean sentence.`

var teacherSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"brightness": map[string]any{"type": "number"},
		"contrast":   map[string]any{"type": "number"},
		"saturation": map[string]any{"type": "number"},
		"warmth":     map[string]any{"type": "number"},
		"reason":     map[string]any{"type": "string"},
	},
	"required":             []string{"brightness", "contrast", "saturation", "warmth", "reason"},
	"additionalProperties": false,
}

func (c *Claude) Grade(ctx context.Context, jpegPath string, base imageedit.Adjust) (imageedit.Adjust, string, error) {
	data, err := os.ReadFile(jpegPath)
	if err != nil {
		return imageedit.Adjust{}, "", err
	}
	prompt := fmt.Sprintf(teacherPrompt, base.Brightness, base.Contrast, base.Saturation, base.Warmth, c.style)
	resp, err := c.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: 4096,
		Messages: []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(
			anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
				Data:      base64.StdEncoding.EncodeToString(data),
				MediaType: anthropic.BetaBase64ImageSourceMediaTypeImageJPEG,
			}),
			anthropic.NewBetaTextBlock(prompt),
		)},
		// 보정은 눈으로 보고 판단하는 일이라 중간 effort 로 둔다 (Opus 5.5 기본값도 medium).
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortMedium,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: teacherSchema},
		},
		// 안전 분류기가 거절하면 서버가 알맞은 다른 모델로 다시 처리한다.
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
	})
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return imageedit.Adjust{}, "", fmt.Errorf("claude api %d: %w", apiErr.StatusCode, err)
		}
		return imageedit.Adjust{}, "", err
	}
	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return imageedit.Adjust{}, "", errors.New("claude refused to grade this photo")
	}
	var text strings.Builder
	for _, b := range resp.Content {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	var out struct {
		imageedit.Adjust
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(text.String()), &out); err != nil {
		return imageedit.Adjust{}, "", fmt.Errorf("claude: bad JSON (stop=%s): %w", resp.StopReason, err)
	}
	return clampAdjust(out.Adjust), strings.TrimSpace(out.Reason), nil
}

// clampAdjust 는 값을 -1~1 로 자르고 소수 셋째 자리로 맞춘다.
func clampAdjust(a imageedit.Adjust) imageedit.Adjust {
	f := func(v float64) float64 {
		if math.IsNaN(v) {
			return 0
		}
		v = math.Round(min(1, max(-1, v))*1000) / 1000
		if v == 0 {
			return 0
		}
		return v
	}
	return imageedit.Adjust{Brightness: f(a.Brightness), Contrast: f(a.Contrast), Saturation: f(a.Saturation), Warmth: f(a.Warmth)}
}
