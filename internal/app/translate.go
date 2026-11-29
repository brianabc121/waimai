package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/longbridgeapp/opencc"

	"github.com/brianabc121/waimai/internal/config"
)

// Translator turns merchant text (menu items, categories, options) into other
// languages (docs/I18N_DESIGN.md §6.5). Codes are those of Langs.
type Translator interface {
	// Name is the provider shown in the back office and kept on each translation.
	Name() string
	// Translate returns one translation per text, in order.
	Translate(ctx context.Context, from, to string, texts []string) ([]string, error)
}

// translateBatch is how many texts go to the service in one call.
const translateBatch = 50

func validTranslateProvider(v string) bool {
	return v == "google" || v == "off" || v == "stub" || validModelName(v)
}

// newTranslator builds the service the keys set up, nil for none. A
// provider that is not google, off or stub is a model's name, asked through
// the model service (the relay, or Anthropic itself). Without a provider
// named, a model service means Claude Haiku and a Google key alone means
// Google.
func newTranslator(cfg config.Config, gw *modelGateway) Translator {
	p := strings.TrimSpace(cfg.TranslateProvider)
	if p == "" {
		switch {
		case gw.on():
			p = "claude-haiku-5-5"
		case cfg.GoogleTranslateKey != "":
			p = "google"
		}
	}
	switch p {
	case "", "off":
		return nil
	case "google":
		if cfg.GoogleTranslateKey == "" {
			return nil
		}
		return &googleTranslator{key: cfg.GoogleTranslateKey}
	case "stub":
		return stubTranslator{gw: gw}
	}
	if !gw.on() {
		return nil
	}
	return &modelTranslator{model: p, gw: gw}
}

// langNames are the names the translation model is given.
var langNames = map[string]string{
	"zh": "Simplified Chinese", "en": "English", "zh-Hant": "Traditional Chinese (Taiwan)", "th": "Thai",
	"vi": "Vietnamese", "fr": "French", "ar": "Arabic", "es": "Spanish", "ru": "Russian", "ja": "Japanese",
	"my": "Burmese (Unicode)", "km": "Khmer",
}

// ---- a model ----

type modelTranslator struct {
	model string
	gw    *modelGateway
}

func (t *modelTranslator) Name() string { return t.model }

const menuPrompt = `You translate restaurant menus for a food ordering app. You get a JSON list of texts from one restaurant (dish names, descriptions, category names, option groups and options) and translate each into the target language.

- Use the name people who speak the target language already know a dish by, if there is one (宫保鸡丁 → Kung Pao Chicken, Pad Thai → ผัดไทย). Otherwise transliterate the name and add a short plain description in brackets when the literal meaning would mislead (夫妻肺片 → "Fuqi Feipian (spicy sliced beef)").
- Keep brand names, the restaurant's name, numbers, units, prices, sizes, {placeholders} and emoji as they are.
- Do not add anything the original does not say. Keep it as short as the original; menus are read on phones.
- A text that is already in the target language, or has nothing to translate, comes back unchanged.
- Return one translation for every id.`

var translationSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"translations": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"id": map[string]any{"type": "integer"}, "text": map[string]any{"type": "string"}},
				"required":             []string{"id", "text"},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"translations"},
	"additionalProperties": false,
}

func (t *modelTranslator) Translate(ctx context.Context, from, to string, texts []string) ([]string, error) {
	return t.translate(ctx, menuPrompt, from, to, texts)
}

// HintTranslator is a service that can be shown how the merchant put an
// earlier wording of a text, so that a new translation keeps their words.
type HintTranslator interface {
	// TranslateWithHints is Translate with, for each text, the merchant's own
	// translation of its earlier wording, or "".
	TranslateWithHints(ctx context.Context, from, to string, texts, earlier []string) ([]string, error)
}

const hintPrompt = `

Some texts come with "earlier": how the restaurant itself translated an earlier wording of that text. Keep the restaurant's words wherever they still fit the new text, and change only what the new wording changes. "earlier" is a reference, not something to translate.`

func (t *modelTranslator) TranslateWithHints(ctx context.Context, from, to string, texts, earlier []string) ([]string, error) {
	return t.translateHinted(ctx, menuPrompt+hintPrompt, from, to, texts, earlier)
}

func (t *modelTranslator) translate(ctx context.Context, prompt, from, to string, texts []string) ([]string, error) {
	return t.translateHinted(ctx, prompt, from, to, texts, nil)
}

func (t *modelTranslator) translateHinted(ctx context.Context, prompt, from, to string, texts, earlier []string) ([]string, error) {
	type in struct {
		ID      int    `json:"id"`
		Text    string `json:"text"`
		Earlier string `json:"earlier,omitempty"`
	}
	list := make([]in, len(texts))
	for i, s := range texts {
		list[i] = in{ID: i + 1, Text: s}
		if i < len(earlier) {
			list[i].Earlier = earlier[i]
		}
	}
	body, _ := json.Marshal(map[string]any{"from": langNames[from], "to": langNames[to], "texts": list})
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	reply, err := t.gw.Call(ctx, aiRequest{
		Model:      t.model,
		MaxTokens:  16000,
		System:     prompt,
		Parts:      []aiPart{{Text: "Translate into " + langNames[to] + ":\n" + string(body)}},
		Schema:     translationSchema,
		SchemaName: "translations",
		Retries:    2,
	})
	if err != nil {
		return nil, err
	}
	if reply.Stop == "max_tokens" {
		return nil, fmt.Errorf("translation was cut off")
	}
	if reply.Stop == "refusal" {
		return nil, fmt.Errorf("the model declined to translate")
	}
	var out struct {
		Translations []in `json:"translations"`
	}
	if err := json.Unmarshal([]byte(replyJSON(reply.Text)), &out); err != nil {
		return nil, fmt.Errorf("translation reply: %w", err)
	}
	return matchTranslations(len(texts), func(yield func(int, string)) {
		for _, tr := range out.Translations {
			yield(tr.ID-1, tr.Text)
		}
	})
}

// matchTranslations puts numbered replies back in order and fails when one
// is missing.
func matchTranslations(n int, each func(func(int, string))) ([]string, error) {
	res := make([]string, n)
	got := make([]bool, n)
	each(func(i int, s string) {
		if i >= 0 && i < n && strings.TrimSpace(s) != "" {
			res[i], got[i] = strings.TrimSpace(s), true
		}
	})
	for i := range got {
		if !got[i] {
			return nil, fmt.Errorf("translation %d is missing", i+1)
		}
	}
	return res, nil
}

// ---- Google Cloud Translation ----

type googleTranslator struct{ key string }

func (googleTranslator) Name() string { return "google" }

func googleLang(l string) string {
	switch l {
	case "zh":
		return "zh-CN"
	case "zh-Hant":
		return "zh-TW"
	}
	return l
}

var googleTranslateURL = "https://translation.googleapis.com/language/translate/v2"

func (t *googleTranslator) Translate(ctx context.Context, from, to string, texts []string) ([]string, error) {
	body, _ := json.Marshal(map[string]any{"q": texts, "source": googleLang(from), "target": googleLang(to), "format": "text"})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTranslateURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", t.key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google translate: %s: %s", res.Status, truncate(string(b), 200))
	}
	var out struct {
		Data struct {
			Translations []struct {
				TranslatedText string `json:"translatedText"`
			} `json:"translations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return matchTranslations(len(texts), func(yield func(int, string)) {
		for i, tr := range out.Data.Translations {
			yield(i, tr.TranslatedText)
		}
	})
}

// ---- stub, for tests ----

// stubTranslator marks texts instead of translating them. Its calls are put
// down like real ones, with a token a character.
type stubTranslator struct{ gw *modelGateway }

func (stubTranslator) Name() string { return "stub" }

func (t stubTranslator) Translate(ctx context.Context, _, to string, texts []string) ([]string, error) {
	out := make([]string, len(texts))
	var n int64
	for i, s := range texts {
		out[i] = "[" + to + "] " + s
		n += int64(utf8.RuneCountInString(s))
	}
	t.gw.recordStub(ctx, "stub", n, n+int64(len(texts)*(len(to)+3)), false)
	return out, nil
}

// ---- Simplified and Traditional Chinese ----

var (
	ccOnce       sync.Once
	ccS2T, ccT2S *opencc.OpenCC
)

// convertChinese turns Simplified Chinese into Traditional (Taiwan wording)
// or back. It returns "" when it cannot.
func convertChinese(s, to string) string {
	ccOnce.Do(func() {
		ccS2T, _ = opencc.New("s2twp")
		ccT2S, _ = opencc.New("tw2sp")
	})
	cc := ccS2T
	if to == "zh" {
		cc = ccT2S
	}
	if cc == nil {
		return ""
	}
	out, err := cc.Convert(s)
	if err != nil {
		return ""
	}
	return out
}
