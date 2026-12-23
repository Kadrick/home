package autoadjust

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/Kadrick/home/backend/internal/imageedit"
)

// Teacher 는 사진 한 장을 보고 "이렇게 보정하면 좋겠다"는 슬라이더 값을 정해 준다.
// 학습기에 편집 기록이 없을 때 처음 몇 장의 정답(시드)을 만드는 데 쓴다.
type Teacher interface {
	// Grade 는 EXIF 를 지운 JPEG(jpegPath)와 자동 레벨 값을 받아 최종 슬라이더 값을 돌려준다.
	Grade(ctx context.Context, jpegPath string, baseline imageedit.Adjust) (Correction, error)
	// Name 은 시드에 남길 출처 (예: "claude-opus-5-5").
	Name() string
}

// Correction 은 Teacher 가 정한 보정이다.
type Correction struct {
	Adjust imageedit.Adjust
	Grade  *imageedit.Grade // 전문 보정. 쓰지 않았으면 nil
	Reason string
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

// 보정 식은 imageedit 의 Adjust.Matrix, Grade 와 같다. 모델이 숫자의 뜻을 정확히 알도록 식을 그대로 알려 준다.
const teacherPrompt = `You are a photo retoucher. Choose colour-correction values for this photo in a photo editor.

Every slider goes from -1 to 1 (sharpness 0 to 1) and 0 means unchanged. Values are sRGB in 0..1 unless noted. They are applied in the order listed.

1. "grade", the professional tools:
- exposure: light x 2^(2 x exposure) in linear light. 0.1 is +0.2 EV.
- tint: positive = magenta, negative = green.
- whites, blacks: move the white and black points. Positive whites push bright areas towards white; positive blacks lift the darkest areas, negative blacks deepen them.
- highlights, shadows: change only the bright or only the dark areas. Negative highlights recover bright detail, positive shadows open up dark areas.
- curve: a smooth tone curve through (0,0) and (1,1). shadows, midtones and highlights are how far the output moves from the straight line at inputs 0.25, 0.5 and 0.75. Useful values are within -0.1..0.1.
- mixer: adjusts one colour range at a time: hue shifts by 20 degrees x hue (positive = towards the next colour in the order red, orange, yellow, green, aqua, blue, purple, magenta), saturation x (1 + saturation), and luminance brightens or darkens it. Skin is mostly orange, with some red and yellow. List only the colours you change.
- vibrance: saturation that affects dull colours more and skin less.
- texture: fine detail such as skin texture (negative = smoother). clarity: local contrast over larger areas. sharpness: edge sharpening.
- vignette: negative darkens the edges of the frame, positive brightens them.

2. "adjust", the basic tools, applied to the result of "grade":
- warmth w: red x (1 + 0.2w), blue x (1 - 0.2w). Positive = warmer/yellower, negative = cooler/bluer.
- brightness b: every channel x (1 + 0.5b). So b = 0.2 is about +10%% brighter.
- contrast c: v -> (v - 0.5) x (1 + c) + 0.5.
- saturation s: CSS saturate(1 + s). s = -1 is greyscale.
Results are clipped to 0..1, so too much brightness or contrast blows out highlights.

An automatic levels tool, which knows only the basic tools, suggested: brightness %.3f, contrast %.3f, saturation %.3f, warmth %.3f.
Use it as a starting point only; it is often too strong or misses colour casts. When you do part of its work with "grade", reduce the basic values so the same change is not made twice.

The photographer's taste: %s

Return the final values you would set (not a change from the suggestion). Typical good edits are small, mostly within -0.4..0.4. Use the professional tools where they do the job better than the basic ones, and leave everything the photo does not need at 0.
In "reason", explain the edit in one short Korean sentence.`

// gradeSliders 는 Claude 가 정하는 전문 보정 슬라이더다 (imageedit.Grade 의 JSON 이름).
var gradeSliders = []string{
	"exposure", "tint", "whites", "blacks", "highlights", "shadows",
	"vibrance", "texture", "clarity", "sharpness", "vignette",
}

var teacherSchema = buildTeacherSchema()

func buildTeacherSchema() map[string]any {
	object := func(props map[string]any) map[string]any {
		return map[string]any{
			"type": "object", "properties": props,
			"required": slices.Sorted(maps.Keys(props)), "additionalProperties": false,
		}
	}
	numbers := func(names ...string) map[string]any {
		props := map[string]any{}
		for _, n := range names {
			props[n] = map[string]any{"type": "number"}
		}
		return props
	}
	colors := make([]string, 0, len(imageedit.MixerColors))
	for _, c := range imageedit.MixerColors {
		colors = append(colors, c.Name)
	}
	shift := numbers("hue", "saturation", "luminance")
	shift["color"] = map[string]any{"type": "string", "enum": colors}
	grade := numbers(gradeSliders...)
	grade["curve"] = object(numbers("shadows", "midtones", "highlights"))
	grade["mixer"] = map[string]any{"type": "array", "items": object(shift)}
	return object(map[string]any{
		"grade":  object(grade),
		"adjust": object(numbers("brightness", "contrast", "saturation", "warmth")),
		"reason": map[string]any{"type": "string"},
	})
}

// teacherReply 는 Claude 가 teacherSchema 대로 돌려주는 답이다.
type teacherReply struct {
	Adjust imageedit.Adjust `json:"adjust"`
	Grade  teacherGrade     `json:"grade"`
	Reason string           `json:"reason"`
}

// teacherGrade 의 색상별 조정은 바꾼 색만 담은 목록, 곡선은 세 자리의 이동량이다.
// 슬라이더 이름은 imageedit.Grade 와 같으므로 그대로 받는다.
type teacherGrade struct {
	imageedit.Grade
	Curve struct {
		Shadows    float64 `json:"shadows"`
		Midtones   float64 `json:"midtones"`
		Highlights float64 `json:"highlights"`
	} `json:"curve"`
	Mixer []struct {
		Color string `json:"color"`
		imageedit.MixerShift
	} `json:"mixer"`
}

// maxCurveShift 는 곡선 한 자리를 옮길 수 있는 최대 폭이다. 이보다 크면 색이 뭉친다.
const maxCurveShift = 0.2

// clean 은 범위를 넘는 값을 자르고 티가 안 나는 값을 버려, 저장할 수 있는 Grade 로 바꾼다. 남는 것이 없으면 nil.
func (t teacherGrade) clean() *imageedit.Grade {
	raw := t.Grade
	raw.Curves = nil
	raw.Mixer = map[string]imageedit.MixerShift{}
	for _, m := range t.Mixer {
		raw.Mixer[m.Color] = m.MixerShift
	}
	g := imageedit.GradeFromVector(raw.Vector())

	pts := []imageedit.CurvePoint{{X: 0, Y: 0}}
	bent := false
	for i, d := range []float64{t.Curve.Shadows, t.Curve.Midtones, t.Curve.Highlights} {
		x := float64(i+1) / 4
		d = math.Round(min(maxCurveShift, max(-maxCurveShift, d))*1000) / 1000
		bent = bent || math.Abs(d) >= 0.01
		pts = append(pts, imageedit.CurvePoint{X: x, Y: max(pts[i].Y, x+d)}) // 밝은 순서가 뒤집히지 않게 한다
	}
	if bent {
		if g == nil {
			g = &imageedit.Grade{}
		}
		g.Curves = &imageedit.Curves{RGB: append(pts, imageedit.CurvePoint{X: 1, Y: 1})}
	}
	return g
}

func (c *Claude) Grade(ctx context.Context, jpegPath string, base imageedit.Adjust) (Correction, error) {
	data, err := os.ReadFile(jpegPath)
	if err != nil {
		return Correction{}, err
	}
	prompt := fmt.Sprintf(teacherPrompt, base.Brightness, base.Contrast, base.Saturation, base.Warmth, c.style)
	resp, err := c.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: 16000, // 생각하는 토큰도 여기에 들어간다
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
			return Correction{}, fmt.Errorf("claude api %d: %w", apiErr.StatusCode, err)
		}
		return Correction{}, err
	}
	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return Correction{}, errors.New("claude refused to grade this photo")
	}
	var text strings.Builder
	for _, b := range resp.Content {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	var out teacherReply
	if err := json.Unmarshal([]byte(text.String()), &out); err != nil {
		return Correction{}, fmt.Errorf("claude: bad JSON (stop=%s): %w", resp.StopReason, err)
	}
	return Correction{Adjust: clampAdjust(out.Adjust), Grade: out.Grade.clean(), Reason: strings.TrimSpace(out.Reason)}, nil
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
