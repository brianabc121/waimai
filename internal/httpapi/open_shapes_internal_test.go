package httpapi

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// The list of answer fields read into schemas (评估 96a6f25 第 3 批).
func TestParseOpenShapes(t *testing.T) {
	l := parseOpenShapes(`# a comment
@order
  $ object
  $.id string
  $.lines array
  $.lines[] object
  $.lines[].qty integer
  $.by_day object
  $.by_day{} integer
GET /orders/:order
  $ object
  $.data @order
POST /orders/:order/refunds = 201
  $ object
  $.data object
  $.data.order @order|null
  $.data.amount integer|null
  $.data.rate number
`)
	if len(l.Routes) != 2 || len(l.Named) != 1 {
		t.Fatalf("read %d routes and %d things", len(l.Routes), len(l.Named))
	}
	js := func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	if got, want := js(l.Named["order"]), `{"properties":{"by_day":{"additionalProperties":{"type":"integer"},"type":"object"},"id":{"type":"string"},`+
		`"lines":{"items":{"properties":{"qty":{"type":"integer"}},"type":"object"},"type":"array"}},"type":"object"}`; got != want {
		t.Fatalf("the order:\n%s\nwant\n%s", got, want)
	}
	get := l.Routes["GET /orders/:order"]
	if !reflect.DeepEqual(get.Status, []string{"200"}) || js(get.Schema) != `{"properties":{"data":{"$ref":"#/components/schemas/order"}},"type":"object"}` {
		t.Fatalf("the read: %v %s", get.Status, js(get.Schema))
	}
	post := l.Routes["POST /orders/:order/refunds"]
	if !reflect.DeepEqual(post.Status, []string{"201"}) || js(post.Schema) != `{"properties":{"data":{"properties":{`+
		`"amount":{"type":["integer","null"]},"order":{"anyOf":[{"$ref":"#/components/schemas/order"},{"type":"null"}]},"rate":{"type":"number"}},`+
		`"type":"object"}},"type":"object"}` {
		t.Fatalf("the write: %v %s", post.Status, js(post.Schema))
	}
	// the list in the repository reads: every route of the API has its answer
	// (the tests of the package's routes compare it with the real answers)
	real := openShapes()
	if len(real.Routes) < 90 || real.Named["order"] == nil {
		t.Fatalf("open_shapes.txt: %d routes, an order %v", len(real.Routes), real.Named["order"] != nil)
	}
}

// A body read off the struct its handler binds.
func TestOpenBodyOf(t *testing.T) {
	type line struct {
		ItemID    int64   `json:"item_id"`
		Qty       int     `json:"qty"`
		OptionIDs []int64 `json:"option_ids"`
		Weight    float64 `json:"weight"`
	}
	type inner struct {
		Note string `json:"note"`
	}
	type form struct {
		inner
		ID       int64            `json:"id"`
		ToBranch *int64           `json:"to_branch"`
		Count    int              `json:"count"`
		At       *time.Time       `json:"at"`
		Lines    []line           `json:"lines"`
		Prices   *map[int64]int64 `json:"prices"`
		Raw      json.RawMessage  `json:"raw"`
		Pay      *inner           `json:"pay"`
		By       int64            `json:"-"`
		hidden   bool
	}
	_ = form{}.hidden
	got := openBodyOf(form{}, map[string]string{"lines[].qty": "how many", "at": "when"}, []string{"pay"}, "lines")
	b, _ := json.Marshal(got)
	want := `{"properties":{"at":{"description":"when","format":"date-time","type":"string"},"count":{"type":"integer"},"id":{"type":"string"},` +
		`"lines":{"items":{"properties":{"item_id":{"type":"string"},"option_ids":{"items":{"type":"string"},"type":"array"},` +
		`"qty":{"description":"how many","type":"integer"},"weight":{"type":"number"}},"type":"object"},"type":"array"},` +
		`"note":{"type":"string"},"prices":{"additionalProperties":{"type":"integer"},"type":"object"},"raw":{},"to_branch":{"type":"string"}},` +
		`"required":["lines"],"type":"object"}`
	if string(b) != want {
		t.Fatalf("the body:\n%s\nwant\n%s", b, want)
	}
}
