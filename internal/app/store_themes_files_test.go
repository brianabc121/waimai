package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"
)

// TestThemesMatchTheirFiles holds the platform's list of templates to the
// templates' own files under web/src/themes (docs/STORE_THEME_API.md §6.2):
// every built-in template is listed (and those still being made that are in
// DevThemes), with the version, channels, colour schemes, settings and
// blocks its theme.json and presets/*.json have.
func TestThemesMatchTheirFiles(t *testing.T) {
	root := filepath.Join("..", "..", "web", "src", "themes")
	dirs, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	type setting struct {
		ID             string         `json:"id"`
		Type           string         `json:"type"`
		Options        []string       `json:"options"`
		Default        any            `json:"default"`
		ChannelDefault map[string]any `json:"channel_default"`
		Min            int            `json:"min"`
		Max            int            `json:"max"`
	}
	type section struct {
		Required bool      `json:"required"`
		Max      int       `json:"max"`
		Settings []setting `json:"settings"`
	}
	type manifest struct {
		Key     string `json:"key"`
		Version string `json:"version"`
		Name    struct {
			Zh string `json:"zh"`
		} `json:"name"`
		Builtin  bool       `json:"builtin"`
		Channels []string   `json:"channels"`
		Kinds    []string   `json:"kinds"`
		Fit      []string   `json:"fit"`
		Needs    ThemeNeeds `json:"needs"`
		Fonts    []string   `json:"fonts"`
		Presets  []string   `json:"presets"`
		Settings []setting  `json:"settings"`
		Pages    struct {
			Home struct {
				Sections []string `json:"sections"`
			} `json:"home"`
		} `json:"pages"`
		Sections json.RawMessage `json:"sections"`
	}
	read := func(path string, v any) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	// the same value once it has been through JSON, as the page gets it
	norm := func(v any) any {
		b, _ := json.Marshal(v)
		var out any
		_ = json.Unmarshal(b, &out)
		return out
	}

	// a template's settings, the page's or a block's, as its file has them
	sameSettings := func(where string, file []setting, def []ThemeSetting) {
		t.Helper()
		if len(def) != len(file) {
			t.Errorf("%s: %d settings, the platform has %d", where, len(file), len(def))
			return
		}
		for i, s := range file {
			g := def[i]
			if g.ID != s.ID || g.Type != s.Type || !reflect.DeepEqual(norm(g.Options), norm(s.Options)) ||
				!reflect.DeepEqual(norm(g.Default), norm(s.Default)) || !reflect.DeepEqual(norm(g.ChannelDefault), norm(s.ChannelDefault)) ||
				g.Min != s.Min || g.Max != s.Max {
				t.Errorf("%s setting %s: file %+v, the platform %+v", where, s.ID, s, g)
			}
		}
	}
	// the blocks, in the order theme.json has them
	blocks := func(raw json.RawMessage) (kinds []string, out map[string]section) {
		t.Helper()
		out = map[string]section{}
		dec := json.NewDecoder(bytes.NewReader(raw))
		if _, err := dec.Token(); err != nil { // {
			t.Fatal(err)
		}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				t.Fatal(err)
			}
			var s section
			if err := dec.Decode(&s); err != nil {
				t.Fatal(err)
			}
			kinds = append(kinds, k.(string))
			out[k.(string)] = s
		}
		return kinds, out
	}
	listed := func(list []ThemeDef, key string) (ThemeDef, bool) {
		for _, d := range list {
			if d.Key == key {
				return d, true
			}
		}
		return ThemeDef{}, false
	}

	var onDisk, beingMade []string
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		file := filepath.Join(root, d.Name(), "theme.json")
		if _, err := os.Stat(file); err != nil {
			continue // the SDK, the starter and other helpers
		}
		var m manifest
		read(file, &m)
		if m.Key != d.Name() {
			t.Errorf("%s: key %q is not its folder's name", file, m.Key)
		}
		// a built-in one is in Themes; one still being made may be in DevThemes
		def, ok := listed(Themes, m.Key)
		if m.Builtin {
			onDisk = append(onDisk, m.Key)
			if !ok {
				t.Errorf("built-in template %q is not in Themes", m.Key)
				continue
			}
		} else {
			beingMade = append(beingMade, m.Key)
			if def, ok = listed(DevThemes, m.Key); !ok {
				continue
			}
			if !def.Dev {
				t.Errorf("%s: a template still being made is Dev", m.Key)
			}
		}
		if def.Name != m.Name.Zh {
			t.Errorf("%s: name %q, Themes has %q", m.Key, m.Name.Zh, def.Name)
		}
		if def.Version != m.Version {
			t.Errorf("%s: version %s, Themes has %s", m.Key, m.Version, def.Version)
		}
		if !reflect.DeepEqual(def.Channels, m.Channels) {
			t.Errorf("%s: channels %v, Themes has %v", m.Key, m.Channels, def.Channels)
		}
		if !reflect.DeepEqual(def.Kinds, m.Kinds) || !reflect.DeepEqual(norm(def.Fit), norm(m.Fit)) || def.Needs != m.Needs {
			t.Errorf("%s: kinds %v fit %v needs %+v, Themes has %v %v %+v", m.Key, m.Kinds, m.Fit, m.Needs, def.Kinds, def.Fit, def.Needs)
		}
		if !reflect.DeepEqual(def.Fonts, m.Fonts) {
			t.Errorf("%s: fonts %v, Themes has %v", m.Key, m.Fonts, def.Fonts)
		}
		var keys []string
		for _, p := range def.Presets {
			keys = append(keys, p.Key)
		}
		if !reflect.DeepEqual(keys, m.Presets) {
			t.Errorf("%s: presets %v, Themes has %v", m.Key, m.Presets, keys)
		}
		for _, p := range def.Presets {
			var f struct {
				Key    string         `json:"key"`
				Tokens map[string]any `json:"tokens"`
			}
			read(filepath.Join(root, d.Name(), "presets", p.Key+".json"), &f)
			if f.Key != p.Key {
				t.Errorf("%s/presets/%s.json: key %q", m.Key, p.Key, f.Key)
			}
			if !reflect.DeepEqual(norm(f.Tokens), norm(p.Tokens)) {
				t.Errorf("%s preset %s: tokens %v, Themes has %v", m.Key, p.Key, f.Tokens, p.Tokens)
			}
			// what make theme-check holds the files to, the platform holds an
			// owner's colours to before they go live (MB11)
			if found := contrastFindings(p.Tokens); len(found) > 0 {
				t.Errorf("%s preset %s: colours too close %+v", m.Key, p.Key, found)
			}
			if font, _ := p.Tokens["font"].(string); !slices.Contains(def.Fonts, font) {
				t.Errorf("%s preset %s: font %q is not one of %v", m.Key, p.Key, font, def.Fonts)
			}
		}
		sameSettings(m.Key, m.Settings, def.Settings)
		// the blocks: those the page starts with, and each the owner may put in
		if !reflect.DeepEqual(norm(def.Home), norm(m.Pages.Home.Sections)) {
			t.Errorf("%s: the page starts with blocks %v, the platform has %v", m.Key, m.Pages.Home.Sections, def.Home)
		}
		kinds, secs := blocks(m.Sections)
		var have []string
		for _, sd := range def.Sections {
			have = append(have, sd.Type)
		}
		if !reflect.DeepEqual(norm(have), norm(kinds)) {
			t.Errorf("%s: blocks %v, the platform has %v", m.Key, kinds, have)
			continue
		}
		for _, sd := range def.Sections {
			f := secs[sd.Type]
			if want := max(f.Max, 1); sd.Required != f.Required || sd.max() != want || sd.Max != want {
				t.Errorf("%s block %s: required %v max %d, the platform has %v %d", m.Key, sd.Type, f.Required, f.Max, sd.Required, sd.Max)
			}
			sameSettings(m.Key+" block "+sd.Type, f.Settings, sd.Settings)
		}
	}
	keys := func(list []ThemeDef) []string {
		var out []string
		for _, d := range list {
			out = append(out, d.Key)
		}
		sort.Strings(out)
		return out
	}
	sort.Strings(onDisk)
	if got := keys(Themes); !reflect.DeepEqual(onDisk, got) {
		t.Errorf("built-in templates on disk %v, Themes lists %v", onDisk, got)
	}
	for _, k := range keys(DevThemes) {
		if !slices.Contains(beingMade, k) {
			t.Errorf("DevThemes lists %q, which is not a template being made on disk (%v)", k, beingMade)
		}
	}
}
