package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

// 评估 96a6f25 第 6 批: where in a body the value that does not fit is.
func TestBindErrorNamesTheField(t *testing.T) {
	type line struct {
		ItemID int64   `json:"item_id"`
		Qty    int     `json:"qty"`
		Opts   []int64 `json:"option_ids"`
	}
	type in struct {
		Note   string `json:"note"`
		Items  []line `json:"items"`
		Member struct {
			Phone string  `json:"phone"`
			Lat   float64 `json:"lat"`
		} `json:"member"`
		Paid bool `json:"paid"`
	}
	for _, c := range []struct {
		body, field, expected, got, msg string
	}{
		{`{"items":[{"item_id":1,"qty":1},{"item_id":2,"qty":1},{"item_id":3,"qty":"two"}]}`, "items[2].qty", "integer", "string",
			"invalid JSON body: items[2].qty must be an integer, not a string"},
		{`{"note":"x","items":[{"item_id":"abc","qty":1}]}`, "items[0].item_id", "id", "string",
			"invalid JSON body: items[0].item_id must be an id (a string of digits), not a string"},
		{`{"items":[{"item_id":1,"qty":1,"option_ids":[5,"six"]}]}`, "items[0].option_ids[1]", "id", "string", ""},
		{`{"items":[{"item_id":1,"qty":1.5}]}`, "items[0].qty", "integer", "number", ""},
		{`{"member":{"phone":"1","lat":"north"}}`, "member.lat", "number", "string",
			"invalid JSON body: member.lat must be a number, not a string"},
		{`{"member":[1,2]}`, "member", "object", "array", "invalid JSON body: member must be an object, not an array"},
		{`{"items":{"item_id":1}}`, "items", "array", "object", ""},
		{`{"paid":"yes","note":"]}{ [ in a string"}`, "paid", "boolean", "string", ""},
		{`{"note":{"a":[1,{"b":2}]},"paid":true}`, "note", "string", "object", ""},
		{`[1,2]`, "", "object", "array", "invalid JSON body: it must be an object"},
	} {
		var v in
		err := json.Unmarshal([]byte(c.body), &v)
		if err == nil {
			t.Fatalf("%s: read", c.body)
		}
		e := bindError([]byte(c.body), err, true)
		d, _ := e.Details.(map[string]any)
		field, _ := d["field"].(string)
		if e.Status != 422 || e.Code != "VALIDATION" || field != c.field || d["expected"] != c.expected || d["got"] != c.got ||
			c.msg != "" && e.Message != c.msg {
			t.Fatalf("%s: %d %s %q %v", c.body, e.Status, e.Code, e.Message, d)
		}
	}
	// not JSON, cut short, empty
	for body, want := range map[string]string{
		`{"note": x}`: "invalid JSON body: it is not JSON", `{"note": "x"`: "invalid JSON body: it ends early",
		``: "invalid JSON body: it is empty", "  \n": "invalid JSON body: it is empty"} {
		// as bind reads a body, with a decoder; and as json.Unmarshal says it
		var v in
		err := json.NewDecoder(strings.NewReader(body)).Decode(&v)
		if e := bindError([]byte(body), err, true); e.Message != want {
			t.Fatalf("%q: %q, want %q (%v)", body, e.Message, want, err)
		}
		if err = json.Unmarshal([]byte(body), &v); strings.TrimSpace(body) == "" {
			continue
		}
		if e := bindError([]byte(body), err, true); e.Message != want {
			t.Fatalf("%q: %q, want %q (%v)", body, e.Message, want, err)
		}
	}
	// a slip on the last character is a slip, not a body cut short (review
	// d70f746 B28a…B32-7)
	for body, want := range map[string]string{`{"note": "x",}`: "it is not JSON", `{"note": "x"]`: "it is not JSON",
		`{"items": [}`: "it is not JSON", `{"note": "x`: "it ends early", `{"items": [`: "it ends early"} {
		var v in
		for how, err := range map[string]error{"whole": json.Unmarshal([]byte(body), &v),
			"decoder": json.NewDecoder(strings.NewReader(body)).Decode(&v)} {
			if e := bindError([]byte(body), err, true); e.Message != "invalid JSON body: "+want {
				t.Fatalf("%s, %s: %q, want %q (%v)", body, how, e.Message, want, err)
			}
		}
	}
	// a route that is not of /open/v1 takes an id as a number only, and says
	// so (B28a…B32-8)
	var v in
	body := `{"items":[{"item_id":"5","qty":1}]}`
	e := bindError([]byte(body), json.Unmarshal([]byte(body), &v), false)
	if d, _ := e.Details.(map[string]any); e.Message != "invalid JSON body: items[0].item_id must be an integer, not a string" || d["expected"] != "integer" {
		t.Fatalf("an id in quotes on our own route: %q %v", e.Message, d)
	}
	// the place of a value: the text itself, a key after lists and objects
	for text, want := range map[string]string{
		`5`: "", `{"a":{"b":[[1,2],[3,{"c":4}]]}}`: "a.b[1][1].c", `{"a":[{"x":1},{"x":2}],"b":7}`: "b"} {
		if got := jsonPathAt([]byte(text), int64(len(text)-lastValueFromEnd(text))); got != want {
			t.Fatalf("%s: at %q, want %q", text, got, want)
		}
	}
}

// lastValueFromEnd is how far from the end of a text its last value ends:
// the closing brackets after it.
func lastValueFromEnd(text string) int {
	n := 0
	for i := len(text) - 1; i >= 0 && (text[i] == '}' || text[i] == ']'); i-- {
		n++
	}
	return n
}
