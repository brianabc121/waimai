package app

// The languages of the public pages (docs/SEO_DESIGN.md §5.3): each public
// page has an address in every language, /th/… and so on, which shows it in
// that language; the address without one picks the language as before and is
// the x-default. Search engines are given the languages a store is written
// in: Chinese, Traditional Chinese, English and its country's own.

import (
	"net/url"
	"regexp"
	"strings"
)

// pageLangs are the languages pages have addresses in, in the order the
// alternates are listed.
var pageLangs = []string{"zh", "zh-Hant", "en", "th", "vi", "fr", "ar", "es", "ru", "ja", "my", "km"}

var langPrefix = regexp.MustCompile(`^/(zh-Hant|zh|en|th|vi|fr|ar|es|ru|ja|my|km)(/.*)?$`)

// splitLang takes the language off the front of a path: /th/mall/s/x is
// th and /mall/s/x; a path without one is "" and the path.
func splitLang(path string) (lang, rest string) {
	m := langPrefix.FindStringSubmatch(path)
	if m == nil {
		return "", path
	}
	rest = m[2]
	if rest == "" {
		rest = "/"
	}
	return m[1], rest
}

// langURL is the address of a page in a language: https://x/ in th is
// https://x/th/; "" leaves it as it is.
func langURL(abs, lang string) string {
	if lang == "" {
		return abs
	}
	u, err := url.Parse(abs)
	if err != nil {
		return abs
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/" + lang + "/"
	} else {
		u.Path = "/" + lang + u.Path
	}
	return u.String()
}

// hreflang is the code search engines know a language by.
func hreflang(lang string) string {
	if lang == "zh" {
		return "zh-Hans"
	}
	return lang
}

// ogLocale is the language and country Open Graph names a language by.
var ogLocales = map[string]string{"zh": "zh_CN", "zh-Hant": "zh_TW", "en": "en_US", "th": "th_TH", "vi": "vi_VN",
	"fr": "fr_FR", "ar": "ar_AR", "es": "es_ES", "ru": "ru_RU", "ja": "ja_JP", "my": "my_MM", "km": "km_KH"}

// htmlLang is the page's <html lang>.
func htmlLang(lang string) string {
	switch lang {
	case "zh":
		return "zh-CN"
	case "":
		return "en"
	}
	return lang
}

// countryLangs is the language of a country among ours, besides Chinese
// and English (§5.3).
var countryLangs = map[string]string{
	"TH": "th", "VN": "vi", "KH": "km", "MM": "my", "JP": "ja",
	"FR": "fr", "BE": "fr", "LU": "fr", "MC": "fr", "CH": "fr", "CA": "fr",
	"ES": "es", "MX": "es", "AR": "es", "CL": "es", "CO": "es", "PE": "es", "VE": "es", "EC": "es", "GT": "es",
	"CU": "es", "BO": "es", "DO": "es", "HN": "es", "PY": "es", "SV": "es", "NI": "es", "CR": "es", "PA": "es", "UY": "es",
	"RU": "ru", "BY": "ru", "KZ": "ru", "KG": "ru",
	"AE": "ar", "SA": "ar", "QA": "ar", "KW": "ar", "BH": "ar", "OM": "ar", "EG": "ar", "JO": "ar", "LB": "ar",
	"MA": "ar", "DZ": "ar", "TN": "ar", "IQ": "ar", "LY": "ar", "YE": "ar", "SD": "ar",
}

// indexLangs are the languages search engines are given for pages of these
// countries: Chinese, Traditional Chinese, English and the countries' own,
// without those the store does not translate its goods into (off).
func indexLangs(countries []string, off []string) []string {
	want := map[string]bool{"zh": true, "zh-Hant": true, "en": true}
	for _, c := range countries {
		if l := countryLangs[strings.ToUpper(c)]; l != "" {
			want[l] = true
		}
	}
	for _, l := range off {
		delete(want, l)
	}
	var out []string
	for _, l := range pageLangs {
		if want[l] {
			out = append(out, l)
		}
	}
	return out
}

func hasLang(langs []string, l string) bool {
	for _, x := range langs {
		if x == l {
			return true
		}
	}
	return false
}

// alternates are a page's addresses in the languages given to search
// engines, and the one without a language for everyone else (x-default).
func alternates(base string, langs []string) []PageAlt {
	out := make([]PageAlt, 0, len(langs)+1)
	for _, l := range langs {
		out = append(out, PageAlt{Lang: hreflang(l), URL: langURL(base, l)})
	}
	return append(out, PageAlt{Lang: "x-default", URL: base})
}

// PageAlt is one language's address of a page.
type PageAlt struct {
	Lang string
	URL  string
}

// HTMLLang is the language tag a page in lang is marked with.
func HTMLLang(lang string) string { return htmlLang(lang) }

// LangInPath says whether the address (a path, with or without its query)
// names its language: /th/….
func LangInPath(uri string) bool {
	if i := strings.IndexAny(uri, "?#"); i >= 0 {
		uri = uri[:i]
	}
	l, _ := splitLang(uri)
	return l != ""
}
