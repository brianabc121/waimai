package app

import (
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
// every built-in template is listed, with the version, channels, colour
// schemes and settings its theme.json and presets/*.json have.
func TestThemesMatchTheirFiles(t *testing.T) {
	root := filepath.Join("..", "..", "web", "src", "themes")
	dirs, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	type setting struct {
		ID             string            `json:"id"`
		Type           string            `json:"type"`
		Options        []string          `json:"options"`
		Default        string            `json:"default"`
		ChannelDefault map[string]string `json:"channel_default"`
	}
	type manifest struct {
		Key      string     `json:"key"`
		Version  string     `json:"version"`
		Builtin  bool       `json:"builtin"`
		Channels []string   `json:"channels"`
		Kinds    []string   `json:"kinds"`
		Fit      []string   `json:"fit"`
		Needs    ThemeNeeds `json:"needs"`
		Fonts    []string   `json:"fonts"`
		Presets  []string   `json:"presets"`
		Settings []setting  `json:"settings"`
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

	var onDisk []string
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
		if !m.Builtin {
			continue
		}
		onDisk = append(onDisk, m.Key)
		def, ok := themeDef(m.Key)
		if !ok {
			t.Errorf("built-in template %q is not in Themes", m.Key)
			continue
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
		if len(def.Settings) != len(m.Settings) {
			t.Errorf("%s: %d settings, Themes has %d", m.Key, len(m.Settings), len(def.Settings))
			continue
		}
		for i, s := range m.Settings {
			g := def.Settings[i]
			if g.ID != s.ID || g.Type != s.Type || g.Default != s.Default || !reflect.DeepEqual(g.Options, s.Options) ||
				!reflect.DeepEqual(norm(g.ChannelDefault), norm(s.ChannelDefault)) {
				t.Errorf("%s setting %s: file %+v, Themes %+v", m.Key, s.ID, s, g)
			}
		}
	}
	var listed []string
	for _, d := range Themes {
		listed = append(listed, d.Key)
	}
	sort.Strings(onDisk)
	sort.Strings(listed)
	if !reflect.DeepEqual(onDisk, listed) {
		t.Errorf("built-in templates on disk %v, Themes lists %v", onDisk, listed)
	}
}
