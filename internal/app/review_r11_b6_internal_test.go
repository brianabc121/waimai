package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Code review R11 (main 21f1e0c), batch 6: the words of a job.

// B22b…B27-7: the age of work the law sets, said in English, is not an age
// the store asks for; a range or a top still is.
func TestReviewR11B6LegalAgeInEnglish(t *testing.T) {
	for _, text := range []string{"Bartender, minimum age 18 required by law", "Legal age of 18", "Must be aged 18 and above",
		"Age 18+ for the night shift", "Over 18 years old", "Min. age 21 to serve drinks", "年满18周岁"} {
		if c := checkJobText(text); len(c.Discrim) > 0 || c.blocked() {
			t.Errorf("%q: %+v", text, c.Discrim)
		}
	}
	for _, text := range []string{"aged 18-35 only", "Age 35 and below", "minimum age 18, maximum age 35", "over 40 years old",
		"age 25+", "18-35岁"} {
		if c := checkJobText(text); len(c.Discrim) == 0 {
			t.Errorf("%q is an age asked for", text)
		}
	}
}

// B22b…B27-13: the words on either side of a phrase taken out as allowed do
// not join into one of the list.
func TestReviewR11B6NoJoinAcrossTheGap(t *testing.T) {
	if c := checkJobText("female, any gender, only weekends"); len(c.Discrim) > 0 {
		t.Fatalf("joined across what was taken out: %v", c.Discrim)
	}
	if c := checkJobText("Any gender. Female only for the night shift"); len(c.Discrim) == 0 {
		t.Fatal("said outright, it still counts")
	}
}

// B22b…B27-8: one list that stays unreadable is the only one asked again,
// and less and less often; the lists that were read are left alone.
func TestReviewR11B6OnlyTheMissingListAgain(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path == "/gone.json" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"prefixes":[{"ipv4Prefix":"10.78.0.0/16"}]}`)
	}))
	t.Cleanup(srv.Close)
	lists, retry, top := geoBotLists, geoListsRetry, geoListsRetryMax
	geoBotLists = map[string]string{"ChatGPT-User": srv.URL + "/good.json", "Claude-User": srv.URL + "/gone.json"}
	geoListsRetry, geoListsRetryMax = 10*time.Millisecond, 80*time.Millisecond
	t.Cleanup(func() { geoBotLists, geoListsRetry, geoListsRetryMax = lists, retry, top })
	g := (*App)(nil).NewGeoTally(func(string, ...any) {})
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	g.readListsTillHad(ctx)
	mu.Lock()
	defer mu.Unlock()
	if asked["/good.json"] != 1 {
		t.Fatalf("the list that was read was asked for %d times", asked["/good.json"])
	}
	// waits of 10, 20, 40, 80, 80… ms in 600 ms: about ten tries, where
	// every 10 ms would be sixty
	if n := asked["/gone.json"]; n < 3 || n > 20 {
		t.Fatalf("the missing list was asked for %d times", n)
	}
}

// B22b…B27-9: one model of a service taking only max_completion_tokens does
// not turn the name on for the service's other models.
func TestReviewR11B6LimitNameByModel(t *testing.T) {
	var mu sync.Mutex
	got := map[string][]string{} // model → the name of the limit, by request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model, _ := body["model"].(string)
		_, old := body["max_tokens"]
		_, nw := body["max_completion_tokens"]
		name := "none"
		switch {
		case old:
			name = "max_tokens"
		case nw:
			name = "max_completion_tokens"
		}
		mu.Lock()
		got[model] = append(got[model], name)
		mu.Unlock()
		bad := func(msg string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "type": "invalid_request_error"}})
			_, _ = w.Write(b)
		}
		switch {
		case model == "o9" && old:
			bad("Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead.")
			return
		case model == "elder" && !old:
			// an older model of the same service does not know the new name
			bad("Unrecognized request argument supplied: max_completion_tokens")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(v map[string]any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		chunk(map[string]any{"id": "c1", "model": model, "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "好"}}}})
		chunk(map[string]any{"id": "c1", "model": model, "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	g := testLines(t, lineSpec{RelayID: 1, KeyID: 11, Key: "key-o1", Protocol: "openai", BaseURL: srv.URL})
	ctx := withAIUse(context.Background(), AIUse{Feature: "translate_menu"})
	for _, model := range []string{"o9", "elder", "o9", "elder"} {
		res, err := g.Call(ctx, aiRequest{Model: model, MaxTokens: 100, Parts: []aiPart{{Text: "hi"}}})
		if err != nil || res.Text != "好" {
			t.Fatalf("%s: %v %+v", model, err, res)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	// o9: refused once with the old name, then the new one, remembered;
	// elder: the old name both times
	if fmt.Sprint(got["o9"]) != "[max_tokens max_completion_tokens max_completion_tokens]" ||
		fmt.Sprint(got["elder"]) != "[max_tokens max_tokens]" {
		t.Fatalf("the names sent: %v", got)
	}
}

// B22b…B27-14: the towns across the Colorado River from Arizona, and
// Nevada's east edge, keep Pacific time; Arizona's own keep Phoenix.
func TestReviewR11B6ArizonaStopsAtTheRiver(t *testing.T) {
	for _, c := range []struct {
		name     string
		lat, lng float64
		want     string
	}{
		{"Laughlin NV", 35.17, -114.57, "America/Los_Angeles"},
		{"Mesquite NV", 36.80, -114.07, "America/Los_Angeles"},
		{"Boulder City NV", 35.98, -114.83, "America/Los_Angeles"},
		{"Needles CA", 34.848, -114.614, "America/Los_Angeles"},
		{"Blythe CA", 33.61, -114.596, "America/Los_Angeles"},
		{"Winterhaven CA", 32.74, -114.635, "America/Los_Angeles"},
		{"Las Vegas NV", 36.17, -115.14, "America/Los_Angeles"},
		{"Ely NV", 39.25, -114.89, "America/Los_Angeles"},
		{"Bullhead City AZ", 35.148, -114.568, "America/Phoenix"},
		{"Fort Mohave AZ", 35.025, -114.595, "America/Phoenix"},
		{"Lake Havasu City AZ", 34.48, -114.32, "America/Phoenix"},
		{"Parker AZ", 34.15, -114.289, "America/Phoenix"},
		{"Ehrenberg AZ", 33.60, -114.525, "America/Phoenix"},
		{"Yuma AZ", 32.69, -114.62, "America/Phoenix"},
		{"Kingman AZ", 35.19, -114.05, "America/Phoenix"},
		{"Phoenix AZ", 33.45, -112.07, "America/Phoenix"},
		{"St George UT", 37.10, -113.58, "America/Denver"},
		{"Salt Lake City UT", 40.76, -111.89, "America/Denver"},
	} {
		if got := TimezoneOf("US", c.lat, c.lng); got != c.want {
			t.Errorf("%s (%.3f, %.3f): %s, want %s", c.name, c.lat, c.lng, got, c.want)
		}
	}
}
