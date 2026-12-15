package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/brianabc121/waimai/internal/config"
)

// The second reading of a picture (docs/MENU_IMAGE_IMPORT_DESIGN.md 6.2).
// A plain text recogniser reads the same picture, and every price the model
// reported is looked up among the numbers it found. A price that is not there
// is not thrown away: the row is only marked, so that the merchant looks at
// that price before confirming. The recogniser never supplies a price itself.

// PriceChecker returns all the text printed on a picture.
type PriceChecker interface {
	Text(ctx context.Context, image []byte) (string, error)
}

func newPriceChecker(cfg config.Config) PriceChecker {
	switch key := strings.TrimSpace(cfg.GoogleVisionKey); key {
	case "":
		return nil
	case "stub":
		return stubPriceChecker{}
	default:
		return &googleVision{key: key, client: &http.Client{Timeout: 30 * time.Second}}
	}
}

type googleVision struct {
	key    string
	client *http.Client
	url    string // tests
}

func (g *googleVision) Text(ctx context.Context, image []byte) (string, error) {
	body, _ := json.Marshal(map[string]any{"requests": []any{map[string]any{
		"image":    map[string]string{"content": base64.StdEncoding.EncodeToString(image)},
		"features": []any{map[string]string{"type": "TEXT_DETECTION"}},
	}}})
	u := g.url
	if u == "" {
		u = "https://vision.googleapis.com/v1/images:annotate"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u+"?key="+url.QueryEscape(g.key), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := g.client.Do(req)
	if err != nil {
		// The address carries the key: never pass the raw error on.
		return "", fmt.Errorf("vision: request failed")
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("vision: status %d", res.StatusCode)
	}
	var out struct {
		Responses []struct {
			FullTextAnnotation struct {
				Text string `json:"text"`
			} `json:"fullTextAnnotation"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"responses"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("vision: bad answer")
	}
	if len(out.Responses) == 0 {
		return "", nil
	}
	if e := out.Responses[0].Error; e != nil {
		return "", fmt.Errorf("vision: %s", e.Message)
	}
	return out.Responses[0].FullTextAnnotation.Text, nil
}

// stubPriceChecker stands in for the recogniser in tests. It "sees" every
// price of the stub reader's first page except the 160 of C2.
type stubPriceChecker struct{}

func (stubPriceChecker) Text(context.Context, []byte) (string, error) {
	return "A1 119 134\nA2 130\nA3 125\nA4 135\nB1 74\nB2 90\nB3 120\nC1 150\nC2 16O\nC3 85\nD1 168P\nD2 95P", nil
}

// numbersIn lists the numbers in a text as digit strings. Separators inside
// a number are dropped ("1,200" and "1.200" are both 1200), and so is a
// decimal part of zeros ("95.00" is 95), because the two readings often
// differ in exactly these.
func numbersIn(text string) []string {
	var out []string
	r := []rune(toHalfWidth(text))
	for i := 0; i < len(r); {
		if !unicode.IsDigit(r[i]) {
			i++
			continue
		}
		j := i
		for j < len(r) && (unicode.IsDigit(r[j]) || ((r[j] == ',' || r[j] == '.') && j+1 < len(r) && unicode.IsDigit(r[j+1]))) {
			j++
		}
		tok := string(r[i:j])
		i = j
		// A last group of one or two digits after a separator is a decimal
		// part; every other separator, a dot as much as a comma, is between
		// thousands: "1.200" is 1200 and "1.200,50" is 1200.5 (review 5b80f72
		// B11-11)
		whole, dec := tok, ""
		if k := strings.LastIndexAny(tok, ",."); k >= 0 && len(tok)-k-1 <= 2 {
			whole, dec = tok[:k], strings.TrimRight(tok[k+1:], "0")
		}
		whole = strings.TrimLeft(strings.NewReplacer(",", "", ".", "").Replace(whole), "0")
		if whole == "" {
			whole = "0"
		}
		if dec != "" {
			whole += "." + dec
		}
		out = append(out, whole)
	}
	return out
}

// pricesNotIn returns the positions of the items that have a price whose
// number the second reading did not find.
func pricesNotIn(items []ReadItem, text string) map[int]bool {
	seen := map[string]bool{}
	for _, n := range numbersIn(text) {
		seen[n] = true
	}
	out := map[int]bool{}
	for i, it := range items {
		texts := []string{it.PriceText}
		for _, v := range it.Variants {
			texts = append(texts, v.PriceText)
		}
		for _, t := range texts {
			for _, n := range numbersIn(t) {
				if !seen[n] {
					out[i] = true
				}
			}
		}
	}
	return out
}
