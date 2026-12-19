package autotag

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultClaudeModel 은 AUTOTAG_CLAUDE_MODEL 이 없을 때 쓰는 모델이다.
const DefaultClaudeModel = "claude-opus-5-5"

// Claude 는 Claude API(Messages)로 사진을 분류하는 어댑터다.
// 사진 한 장당 요청 하나를 보내고, 정해진 JSON 모양(structured outputs)으로 태그를 받는다.
// API 키는 ANTHROPIC_API_KEY 환경 변수(.env)에서 SDK 가 읽는다.
type Claude struct {
	client anthropic.Client
	model  string
}

// NewClaude 는 Claude 분석기를 만든다. opts 는 테스트에서 주소를 바꿀 때 쓴다.
func NewClaude(model string, opts ...option.RequestOption) *Claude {
	if model == "" {
		model = DefaultClaudeModel
	}
	return &Claude{client: anthropic.NewClient(opts...), model: model}
}

func (c *Claude) Name() string { return "claude" }

const claudePrompt = `You tag photos for a personal photo library. The photographer mostly shoots cosplayers at conventions, but also landscapes, cities and everyday scenes.

Return every tag from the list below that applies to the photo, each with a confidence between 0 and 1. Leave out tags that clearly do not apply. Use only these tags:
%s
Judge only what is visible in the photo.`

// claudeSchema 는 응답 JSON 모양이다. tag 는 Vocabulary 안의 값만 나오도록 enum 으로 묶는다.
var claudeSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"labels": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tag":        map[string]any{"type": "string", "enum": Tags()},
					"confidence": map[string]any{"type": "number"},
				},
				"required":             []string{"tag", "confidence"},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"labels"},
	"additionalProperties": false,
}

func (c *Claude) Analyze(ctx context.Context, img Image) ([]Label, error) {
	data, err := os.ReadFile(img.Path)
	if err != nil {
		return nil, err
	}
	var list strings.Builder
	for _, cat := range Vocabulary {
		fmt.Fprintf(&list, "- %s: %s\n", cat.Tag, cat.Hint)
	}
	resp, err := c.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: 2048,
		Messages: []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(
			anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
				Data:      base64.StdEncoding.EncodeToString(data),
				MediaType: anthropic.BetaBase64ImageSourceMediaTypeImageJPEG,
			}),
			anthropic.NewBetaTextBlock(fmt.Sprintf(claudePrompt, list.String())),
		)},
		// 분류는 단순한 일이라 낮은 effort 로 충분하다.
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortLow,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: claudeSchema},
		},
		// 안전 분류기가 거절하면 서버가 알맞은 다른 모델로 다시 처리한다.
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
	})
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return nil, fmt.Errorf("claude api %d: %w", apiErr.StatusCode, err)
		}
		return nil, err
	}
	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return nil, errors.New("claude refused to tag this photo")
	}
	var text strings.Builder
	for _, b := range resp.Content {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	var out struct {
		Labels []Label `json:"labels"`
	}
	if err := json.Unmarshal([]byte(text.String()), &out); err != nil {
		return nil, fmt.Errorf("claude: bad JSON (stop=%s): %w", resp.StopReason, err)
	}
	return out.Labels, nil
}
