package httpapi

import (
	_ "embed"
	"strings"
	"sync"
)

// The fields the stable API answers with (docs/OPEN_API_DESIGN.md §6.4,
// §6.9; 评估 96a6f25 第 3 批): open_shapes.txt lists, by route, where each
// field is in the answer and its type. It is written from the answers the
// tests of this package get (make open-shapes) and they fail when it and
// the answers part ways, so it is what the routes answer. openapi.json
// gives it as what each route answers.

//go:embed open_shapes.txt
var openShapesText string

// openShape is what a route answers a call that went through with: the
// statuses it says yes with (200; 201 for what it made) and the answer's
// fields.
type openShape struct {
	Status []string
	Schema map[string]any
}

// openShapeList is the list read: the routes' answers, and the things
// several of them answer with (an order, an item) by their names, which a
// route's schema points at with a $ref.
type openShapeList struct {
	Routes map[string]openShape
	Named  map[string]map[string]any
}

var openShapes = sync.OnceValue(func() openShapeList { return parseOpenShapes(openShapesText) })

// openShapeRef is where openapi.json keeps a named thing.
const openShapeRef = "#/components/schemas/"

// parseOpenShapes makes the list into a schema for each route
// ("GET /orders/:order") and each named thing ("@order"): $ is the answer,
// [] each of a list, {} each value of a table by a key that is data. A
// route's line ends with " = 201" when that is what it answers with. A
// field's types are parted by |, and @name among them is a named thing.
func parseOpenShapes(text string) openShapeList {
	out := openShapeList{Routes: map[string]openShape{}, Named: map[string]map[string]any{}}
	var root map[string]any
	for _, line := range strings.Split(text, "\n") {
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "@"):
			root = map[string]any{}
			out.Named[line[1:]] = root
		case !strings.HasPrefix(line, "  "):
			route, status, _ := strings.Cut(line, " = ")
			if status == "" {
				status = "200"
			}
			root = map[string]any{}
			out.Routes[route] = openShape{Status: strings.Split(status, ","), Schema: root}
		case root != nil:
			at, types, _ := strings.Cut(strings.TrimSpace(line), " ")
			shapeType(shapeNode(root, strings.TrimPrefix(at, "$")), strings.Split(types, "|"))
		}
	}
	return out
}

// shapeType writes a field's types on its schema: one type, several, a
// named thing, or a named thing that may be null.
func shapeType(node map[string]any, types []string) {
	var ref string
	plain := []string{}
	for _, t := range types {
		if strings.HasPrefix(t, "@") {
			ref = openShapeRef + t[1:]
		} else if t != "" {
			plain = append(plain, t)
		}
	}
	switch {
	case ref != "" && len(plain) == 0:
		node["$ref"] = ref
	case ref != "":
		node["anyOf"] = []map[string]any{{"$ref": ref}, {"type": shapeTypes(plain)}}
	case len(plain) > 0:
		node["type"] = shapeTypes(plain)
	}
}

func shapeTypes(ts []string) any {
	if len(ts) == 1 {
		return ts[0]
	}
	return ts
}

// shapeNode is the schema of the field at a place under root, made on the
// way: ".lines[].name" is root's property lines, its items, their
// property name.
func shapeNode(root map[string]any, at string) map[string]any {
	child := func(of map[string]any, key string) map[string]any {
		c, _ := of[key].(map[string]any)
		if c == nil {
			c = map[string]any{}
			of[key] = c
		}
		return c
	}
	node := root
	for at != "" {
		switch {
		case strings.HasPrefix(at, "[]"):
			node, at = child(node, "items"), at[2:]
		case strings.HasPrefix(at, "{}"):
			node, at = child(node, "additionalProperties"), at[2:]
		default: // .name
			name := at[1:]
			if i := strings.IndexAny(name, ".[{"); i >= 0 {
				name = name[:i]
			}
			node, at = child(child(node, "properties"), name), at[1+len(name):]
		}
	}
	return node
}
