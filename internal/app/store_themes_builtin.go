package app

// The templates the platform carries besides classic (docs/STORE_THEME_DESIGN.md
// §6.3, the fourth batch): each mirrors its folder under web/src/themes
// (theme.json, presets/*.json), which TestThemesMatchTheirFiles holds it to.
// Being in Themes only puts a template in the build: no store may use it
// until the platform has reviewed and listed it (§17.11).

// galleryTheme: the cover across the top, categories that stay in reach
// and the goods as big pictures (web/src/themes/gallery).
var galleryTheme = ThemeDef{
	Key: "gallery", Version: "1.0.1", Name: "大图橱窗", Channels: []string{"delivery", "qr"}, Kinds: []string{"goods"},
	Fit: []string{"tea", "bakery"}, Needs: ThemeNeeds{ItemPhotos: 6}, Fonts: []string{"system", "rounded"},
	Presets: []ThemePreset{
		{Key: "milk", Tokens: themeTokens("#fbf7f1", "#ffffff", "#2a211c", "#6b5e54", "#eee4d8", "#b4532a", "#9c4a12", 16, "rounded")},
		{Key: "mint", Tokens: themeTokens("#f2f8f5", "#ffffff", "#1c2b26", "#53655e", "#dbe9e3", "#1f7a68", "#a2401c", 16, "rounded")},
		{Key: "cocoa", Tokens: themeTokens("#f6efe8", "#fffdfa", "#2b1d16", "#6c584b", "#e9ddd1", "#5b3a29", "#9a4a1c", 12, "system")},
	},
	Settings: []ThemeSetting{{ID: "shape", Type: "select", Options: []string{"square", "tall"}, Default: "square"}},
	Home:     []string{"deals", "picks", "goods"},
	Sections: []ThemeSectionDef{
		{Type: "deals", Max: 1, Settings: []ThemeSetting{{ID: "coupons", Type: "toggle", Default: true}}},
		{Type: "picks", Max: 1, Settings: []ThemeSetting{
			{ID: "title", Type: "text", Default: "", Max: 40},
			{ID: "items", Type: "items", Default: []any{}, Max: 8},
			{ID: "count", Type: "number", Default: 6, Min: 2, Max: 8},
		}},
		{Type: "media", Max: 1, Settings: []ThemeSetting{}},
		{Type: "goods", Required: true, Max: 1, Settings: []ThemeSetting{}},
		{Type: "reviews", Max: 1, Settings: []ThemeSetting{}},
	},
}

// quickTheme: no pictures needed, quick to open: search first, the
// customer's usual goods, one good a line with its code and stepper
// (web/src/themes/quick).
var quickTheme = ThemeDef{
	Key: "quick", Version: "1.0.0", Name: "速点", Channels: []string{"delivery", "qr"}, Kinds: []string{"goods"},
	Fit: []string{"quick"}, Fonts: []string{"system", "condensed"},
	Presets: []ThemePreset{
		{Key: "orange", Tokens: themeTokens("#f6f6f4", "#ffffff", "#1f1f1f", "#5c6066", "#e5e5e1", "#c2410c", "#a34a06", 10, "system")},
		{Key: "blue", Tokens: themeTokens("#f4f6fa", "#ffffff", "#111827", "#4b5563", "#e0e5ee", "#1d4ed8", "#b42318", 10, "system")},
	},
	Settings: []ThemeSetting{
		{ID: "codes", Type: "toggle", Default: true},
		{ID: "pictures", Type: "toggle", Default: false},
		{ID: "often", Type: "toggle", Default: true},
	},
	Home: []string{}, Sections: []ThemeSectionDef{},
}

// storyTheme: the brand before the order, a restaurant's own website on a
// computer (web/src/themes/story).
var storyTheme = ThemeDef{
	Key: "story", Version: "1.0.1", Name: "品牌故事", Channels: []string{"delivery"}, Kinds: []string{"goods"},
	Fit: []string{"full", "tea"}, Needs: ThemeNeeds{Media: 1, Intro: true}, Fonts: []string{"serif", "system"},
	Presets: []ThemePreset{
		{Key: "forest", Tokens: storyTokens("#f5efe4", "#fffaf2", "#1f2a24", "#5b6359", "#e6dccb", "#1f4d3a", "#fff8ea", "#86561a", 6)},
		{Key: "charcoal", Tokens: storyTokens("#f3f1ec", "#ffffff", "#1b1b1b", "#5f5b55", "#e3dfd6", "#222222", "#f2d68a", "#85621a", 2)},
	},
	Settings: []ThemeSetting{
		{ID: "headline", Type: "text", Default: "", Max: 40},
		{ID: "kicker", Type: "text", Default: "", Max: 40},
		{ID: "picture", Type: "media", Default: 0},
	},
	Home: []string{"story", "signature", "quote", "menu", "visit"},
	Sections: []ThemeSectionDef{
		{Type: "story", Max: 1, Settings: []ThemeSetting{
			{ID: "title", Type: "text", Default: "", Max: 40},
			{ID: "body", Type: "textarea", Default: "", Max: 600},
			{ID: "picture", Type: "media", Default: 0},
		}},
		{Type: "signature", Max: 1, Settings: []ThemeSetting{
			{ID: "title", Type: "text", Default: "", Max: 40},
			{ID: "items", Type: "items", Default: []any{}, Max: 6},
			{ID: "count", Type: "number", Default: 3, Min: 2, Max: 6},
		}},
		{Type: "quote", Max: 3, Settings: []ThemeSetting{
			{ID: "text", Type: "textarea", Default: "", Max: 200},
			{ID: "who", Type: "text", Default: "", Max: 40},
		}},
		{Type: "menu", Required: true, Max: 1, Settings: []ThemeSetting{}},
		{Type: "reviews", Max: 1, Settings: []ThemeSetting{}},
		{Type: "visit", Max: 1, Settings: []ThemeSetting{}},
	},
}

// martTheme: for customers who come to find things: search first, a grid
// of categories, shelves of deals and usual buys, goods three a row
// (web/src/themes/mart).
var martTheme = ThemeDef{
	Key: "mart", Version: "1.0.0", Name: "超市货架", Channels: []string{"delivery"}, Kinds: []string{"goods"},
	Fit: []string{"mart"}, Needs: ThemeNeeds{Items: 50}, Fonts: []string{"system", "rounded"},
	Presets: []ThemePreset{
		{Key: "green", Tokens: compactTokens("#f3f5f2", "#ffffff", "#1a1f1b", "#59625b", "#e2e8e2", "#15803d", "#c0262d", 12, "system")},
		{Key: "orange", Tokens: compactTokens("#f7f4f0", "#ffffff", "#211c18", "#625a52", "#ebe4dc", "#c2410c", "#b91c1c", 12, "rounded")},
	},
	Settings: []ThemeSetting{{ID: "columns", Type: "select", Options: []string{"3", "2"}, Default: "3"}},
	Home:     []string{"cats", "deals", "usual", "goods"},
	Sections: []ThemeSectionDef{
		{Type: "cats", Max: 1, Settings: []ThemeSetting{}},
		{Type: "deals", Max: 1, Settings: []ThemeSetting{{ID: "title", Type: "text", Default: "", Max: 40}}},
		{Type: "usual", Max: 1, Settings: []ThemeSetting{}},
		{Type: "picks", Max: 3, Settings: []ThemeSetting{
			{ID: "title", Type: "text", Default: "", Max: 40},
			{ID: "items", Type: "items", Default: []any{}, Max: 24},
			{ID: "category", Type: "category", Default: 0},
		}},
		{Type: "goods", Required: true, Max: 1, Settings: []ThemeSetting{}},
	},
}

// nightTheme: dark with neon touches, tonight's offer counting down, the
// best sellers first (web/src/themes/night).
var nightTheme = ThemeDef{
	Key: "night", Version: "1.0.1", Name: "夜宵", Channels: []string{"delivery", "qr"}, Kinds: []string{"goods"},
	Fit: []string{"full", "quick"}, Fonts: []string{"system", "condensed"},
	Presets: []ThemePreset{
		{Key: "red", Tokens: darkTokens("#121016", "#1e1a24", "#f5f1f7", "#aaa3b5", "#342e3d", "#ff4d6d", "#1a0b10", "#3dd6f5", "system")},
		{Key: "blue", Tokens: darkTokens("#0c1118", "#161e29", "#eef4fa", "#9aa8b8", "#283342", "#38d4f5", "#06141a", "#ff6b88", "condensed")},
	},
	Settings: []ThemeSetting{{ID: "hot", Type: "toggle", Default: true}},
	Home:     []string{"tonight", "goods"},
	Sections: []ThemeSectionDef{
		{Type: "tonight", Max: 1, Settings: []ThemeSetting{{ID: "sticker", Type: "text", Default: "", Max: 12}}},
		{Type: "media", Max: 1, Settings: []ThemeSetting{}},
		{Type: "goods", Required: true, Max: 1, Settings: []ThemeSetting{}},
		{Type: "reviews", Max: 1, Settings: []ThemeSetting{}},
	},
}

// tabletTheme: for a tablet on the table held sideways and ordering by QR:
// categories down the side, big pictures, this round always open beside
// them (web/src/themes/tablet).
var tabletTheme = ThemeDef{
	Key: "tablet", Version: "1.0.0", Name: "平板点单", Channels: []string{"ipad", "qr"}, Kinds: []string{"goods"},
	Fit: []string{"full"}, Needs: ThemeNeeds{ItemPhotos: 6}, Fonts: []string{"system", "rounded"},
	Presets: []ThemePreset{
		{Key: "wood", Tokens: themeTokens("#f4ede4", "#fffaf3", "#2b1f17", "#6b5a4c", "#e6d9c8", "#7a4a24", "#9a3412", 14, "system")},
		{Key: "stone", Tokens: themeTokens("#eef0f2", "#ffffff", "#1c232b", "#55606b", "#dde2e7", "#374151", "#b42318", 10, "system")},
	},
	Settings: []ThemeSetting{{ID: "hot", Type: "toggle", Default: true}},
	Home:     []string{}, Sections: []ThemeSectionDef{},
}

// darkTokens: night's schemes, dark words on the bright main colour.
func darkTokens(bg, surface, ink, muted, line, brand, onBrand, accent, font string) map[string]any {
	t := themeTokens(bg, surface, ink, muted, line, brand, accent, 14, font)
	t["on_brand"] = onBrand
	return t
}

// compactTokens: a scheme with the goods packed closer (mart).
func compactTokens(bg, surface, ink, muted, line, brand, accent string, radius int, font string) map[string]any {
	t := themeTokens(bg, surface, ink, muted, line, brand, accent, radius, font)
	t["density"] = "compact"
	return t
}

// storyTokens: story's schemes are serif and airy, their words on the
// main colour not always white.
func storyTokens(bg, surface, ink, muted, line, brand, onBrand, accent string, radius int) map[string]any {
	t := themeTokens(bg, surface, ink, muted, line, brand, accent, radius, "serif")
	t["on_brand"], t["density"] = onBrand, "airy"
	return t
}

// themeTokens is one colour scheme with white words on the main colour
// and the usual spacing.
func themeTokens(bg, surface, ink, muted, line, brand, accent string, radius int, font string) map[string]any {
	return map[string]any{
		"bg": bg, "surface": surface, "ink": ink, "muted": muted, "line": line,
		"brand": brand, "on_brand": "#ffffff", "accent": accent,
		"radius": radius, "font": font, "density": "normal",
	}
}
