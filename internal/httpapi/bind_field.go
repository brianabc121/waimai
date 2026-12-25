package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/brianabc121/waimai/internal/app"
)

// A body that does not fit what a route takes says where (docs/
// OPEN_API_DESIGN.md §6.4; 评估 96a6f25 第 6 批): 422 VALIDATION with
// details.field, the path of the value that does not fit as the caller
// wrote it (items[2].qty), details.expected and details.got, the JSON
// types. A body that is not JSON says at which byte it stops being so.

// bindError is the 422 of a body bind could not read into its type. open:
// the route is one of /open/v1, whose bodies may write an id as a string of
// digits (openNumberIDs); the others take the number, and "must be a string
// of digits, not a string" sent their callers round in circles (review
// d70f746 B28a…B32-8).
func bindError(raw []byte, err error, open bool) *app.Error {
	var te *json.UnmarshalTypeError
	var se *json.SyntaxError
	switch {
	case errors.As(err, &te):
		field := jsonPathAt(raw, te.Offset)
		if field == "" {
			field = te.Field
		}
		want := jsonTypeName(te.Type)
		if open && jsonIDField(field) && want == "integer" {
			// the stable API writes ids as strings of digits (§6.4)
			want = "id"
		}
		// "number 1.5" of a number that is no whole one: the type is enough
		got, _, _ := strings.Cut(te.Value, " ")
		d := map[string]any{"expected": want, "got": got}
		if field == "" {
			return app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body: it must be "+jsonArticle(want), d)
		}
		d["field"] = field
		return app.ErrD(http.StatusUnprocessableEntity, "VALIDATION",
			fmt.Sprintf("invalid JSON body: %s must be %s, not %s", field, jsonArticle(want), jsonArticle(got)), d)
	case errors.As(err, &se):
		// not by where it stops: a last comma or a wrong bracket at the end is
		// a slip there, not a body cut short (review d70f746 B28a…B32-7)
		if se.Error() == "unexpected end of JSON input" && len(bytes.TrimSpace(raw)) > 0 {
			return app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body: it ends early",
				map[string]any{"offset": len(raw)})
		}
		return app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body: it is not JSON",
			map[string]any{"offset": se.Offset})
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		if len(bytes.TrimSpace(raw)) == 0 {
			return app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body: it is empty")
		}
		return app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body: it ends early",
			map[string]any{"offset": len(raw)})
	}
	return app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body")
}

// jsonTypeName is what JSON calls a Go type.
func jsonTypeName(t reflect.Type) string {
	if t == nil {
		return "value"
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Struct, reflect.Map:
		return "object"
	}
	return "value"
}

func jsonArticle(t string) string {
	switch t {
	case "id":
		return "an id (a string of digits)"
	case "integer", "array", "object":
		return "an " + t
	case "value":
		return "another value"
	}
	return "a " + t
}

// jsonIDField says a path ends in an id as openNumberIDs knows them: id,
// to_branch, …_id, and the items of …_ids.
func jsonIDField(path string) bool {
	item := strings.HasSuffix(path, "]")
	if i := strings.LastIndexByte(path, '['); item && i >= 0 {
		path = path[:i]
	}
	name := path[strings.LastIndexByte(path, '.')+1:]
	if item {
		return strings.HasSuffix(name, "_ids")
	}
	return name == "id" || name == "to_branch" || strings.HasSuffix(name, "_id")
}

// jsonPathAt is where in a JSON text the value that ends at offset is, or
// the first one that ends after it: "items[2].qty", "" for the text itself
// or when it cannot be read that far. encoding/json names the field of a
// value that does not fit without its place in a list; this finds it.
func jsonPathAt(raw []byte, offset int64) string {
	type frame struct {
		array bool
		n     int    // a list: the place of the next value
		key   string // an object: the key the next value is under
		keyed bool
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var stack []frame
	next := func() {
		if top := len(stack) - 1; top >= 0 {
			if stack[top].array {
				stack[top].n++
			} else {
				stack[top].key, stack[top].keyed = "", false
			}
		}
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return ""
		}
		top := len(stack) - 1
		if k, ok := tok.(string); ok && top >= 0 && !stack[top].array && !stack[top].keyed {
			stack[top].key, stack[top].keyed = k, true
			continue
		}
		delim, isDelim := tok.(json.Delim)
		if isDelim && (delim == '}' || delim == ']') {
			if top < 0 {
				return ""
			}
			stack = stack[:top]
			next()
			continue
		}
		// a value, or the opening of one
		if d.InputOffset() >= offset {
			var b strings.Builder
			for _, f := range stack {
				switch {
				case f.array:
					fmt.Fprintf(&b, "[%d]", f.n)
				case b.Len() > 0:
					b.WriteString("." + f.key)
				default:
					b.WriteString(f.key)
				}
			}
			return b.String()
		}
		if isDelim {
			stack = append(stack, frame{array: delim == '['})
			continue
		}
		next()
	}
}
