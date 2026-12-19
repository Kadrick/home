// Package autotag 는 업로드한 사진을 분석해 '풍경', '인물' 같은 기본 분류 태그를 자동으로 붙인다.
//
// 분석은 Analyzer 인터페이스(어댑터)로 갈아끼울 수 있다:
//   - builtin: 순수 Go 색 통계 (흑백·야간). 설치할 것이 없어 기본으로 켜진다.
//   - command: 로컬 프로그램(예: Python CLIP 스크립트)과 JSON 줄 단위로 주고받는다.
//   - claude:  Claude API 로 사진을 보내 분류한다 (ANTHROPIC_API_KEY 필요).
//
// 여러 분석기를 함께 쓰면(Chain) 결과를 합친다. 분석에는 원본이 아니라 EXIF(GPS 포함)를
// 지운 파생본(크게 보기용 JPEG)을 쓰므로 외부 API 로 위치 정보가 나가지 않는다.
package autotag

// Category 는 자동 분류 태그 하나다. Tag 는 고정된 영어 slug 로, 태그 저장소에서
// kind='category' 태그의 이름으로 쓰인다. 화면 이름(한국어 등)은 웹이 번역한다.
type Category struct {
	Tag string `json:"tag"`
	// Prompt 는 CLIP 같은 이미지-텍스트 모델에 넘길 영어 설명이다.
	Prompt string `json:"prompt"`
	// Hint 는 LLM 분석기에 넘길, 언제 이 태그를 붙이는지에 대한 설명이다.
	Hint string `json:"hint"`
}

// Vocabulary 는 분석기가 붙일 수 있는 태그 전체다. 분석기가 이 밖의 태그를 돌려주면 버린다.
// 순서를 바꾸지 말고 뒤에 추가한다 (Python 스크립트·웹 번역과 같은 목록).
var Vocabulary = []Category{
	{"portrait", "a portrait photo of a person", "one or two people are the main subject"},
	{"group", "a photo of a group of people", "three or more people are the main subject"},
	{"cosplay", "a photo of a cosplayer in a costume of a game or anime character", "a person wears a costume, wig or props of a fictional character"},
	{"landscape", "a landscape photo of nature", "nature scenery such as mountains, sea, sky or fields is the main subject"},
	{"cityscape", "a photo of a city street or skyline", "streets, skylines or urban scenery"},
	{"architecture", "a photo of a building", "a building or architectural detail is the main subject"},
	{"food", "a photo of food or a drink", "food or drinks are the main subject"},
	{"animal", "a photo of an animal", "an animal or pet is the main subject"},
	{"plant", "a photo of flowers or plants", "flowers or plants are the main subject"},
	{"vehicle", "a photo of a car, train or other vehicle", "a car, train, plane or other vehicle is the main subject"},
	{"indoor", "a photo taken indoors", "taken inside a room, hall or studio"},
	{"outdoor", "a photo taken outdoors", "taken outside"},
	{"night", "a photo taken at night", "taken at night or in a very dark scene"},
	{"monochrome", "a black and white photo", "black-and-white or single-tone image"},
}

var vocabIndex = func() map[string]int {
	m := make(map[string]int, len(Vocabulary))
	for i, c := range Vocabulary {
		m[c.Tag] = i
	}
	return m
}()

// Known 은 tag 가 자동 분류 태그 목록에 있는지 알려준다.
func Known(tag string) bool { _, ok := vocabIndex[tag]; return ok }

// Tags 는 태그 slug 목록이다 (Vocabulary 순서).
func Tags() []string {
	out := make([]string, len(Vocabulary))
	for i, c := range Vocabulary {
		out[i] = c.Tag
	}
	return out
}
