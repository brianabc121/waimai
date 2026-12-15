package app

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Where the customer is, from what they pasted (docs/MANUAL_ADDRESS_DESIGN.md
// §6, docs/ADDRESS_PASTE_DESIGN.md step 5): a Google Maps link (long, or
// short, opened by ExpandMapLink), the one WhatsApp makes of a shared
// location, Apple Maps and Waze links, coordinates, a Plus Code. These were
// the order desk's rules in the browser; the pasted text is read here now,
// for the desk and for customers alike.

// MapFind is what one link says: the point (none for a short link, or a link
// with only a name), the place's name when the link has it, the short link
// to open.
type MapFind struct {
	At    *LatLng
	Name  string
	Short string
	// Plus: the point came from a Plus Code; Link: from a link
	Plus, Link bool
}

func okPoint(lat, lng float64) *LatLng {
	if math.IsNaN(lat) || math.IsNaN(lng) || math.IsInf(lat, 0) || math.IsInf(lng, 0) ||
		math.Abs(lat) > 90 || math.Abs(lng) > 180 || (lat == 0 && lng == 0) {
		return nil
	}
	return &LatLng{lat, lng}
}

// "14.5547,121.0244", "14.5547, 121.0244", "14.5547 121.0244"
var pairRe = regexp.MustCompile(`(?i)^(-?\d{1,2}(?:\.\d+)?)\s*(?:,|，|%2C|\s)\s*\+?(-?\d{1,3}(?:\.\d+)?)$`)

func pairOf(s string) *LatLng {
	m := pairRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil
	}
	lat, _ := strconv.ParseFloat(m[1], 64)
	lng, _ := strconv.ParseFloat(m[2], 64)
	return okPoint(lat, lng)
}

func mapLinkWords(s string) string {
	if d, err := url.PathUnescape(strings.ReplaceAll(s, "+", " ")); err == nil {
		s = d
	}
	return strings.Join(strings.Fields(s), " ")
}

var (
	mapSegRe = regexp.MustCompile(`/maps/(?:place|search|dir/[^/]*)/([^/]+)`)
	ownPtRe  = regexp.MustCompile(`!3d(-?\d+(?:\.\d+)?)!4d(-?\d+(?:\.\d+)?)`)
	atPtRe   = regexp.MustCompile(`@(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?)`)
)

func floats(m []string) *LatLng {
	lat, _ := strconv.ParseFloat(m[1], 64)
	lng, _ := strconv.ParseFloat(m[2], 64)
	return okPoint(lat, lng)
}

// ReadMapURL says what one link says; nil when it is not a map's link.
func ReadMapURL(raw string) *MapFind {
	if !schemeRe.MatchString(raw) {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	h, q := strings.ToLower(u.Hostname()), u.Query()
	if shortMapLink(u) {
		return &MapFind{Short: u.String()}
	}
	switch {
	case googleHost(h) && (strings.HasPrefix(h, "maps.") || strings.HasPrefix(u.Path, "/maps")):
		var name string
		if seg := mapSegRe.FindStringSubmatch(u.EscapedPath()); seg != nil {
			s := mapLinkWords(seg[1])
			if p := pairOf(s); p != nil {
				return &MapFind{At: p}
			}
			if s != "" && !strings.HasPrefix(s, "@") {
				name = s
			}
		}
		// the place's own point comes before the map's middle (@…)
		var at *LatLng
		if m := ownPtRe.FindStringSubmatch(u.String()); m != nil {
			at = floats(m)
		}
		for _, k := range []string{"q", "query", "ll", "center", "destination", "daddr", "sll"} {
			if at != nil {
				break
			}
			if q.Has(k) {
				at = pairOf(q.Get(k))
			}
		}
		if at == nil {
			if m := atPtRe.FindStringSubmatch(u.Path); m != nil {
				at = floats(m)
			}
		}
		if name == "" {
			t := q.Get("q")
			if !q.Has("q") {
				t = q.Get("query")
			}
			if t != "" && pairOf(t) == nil {
				name = strings.TrimSpace(t)
			}
		}
		if at == nil && name == "" {
			return nil
		}
		return &MapFind{At: at, Name: name}
	case h == "maps.apple.com" || h == "maps.apple":
		var at *LatLng
		for _, k := range []string{"coordinate", "ll", "sll", "q"} {
			if at = pairOf(q.Get(k)); at != nil {
				break
			}
		}
		n := q.Get("name")
		if !q.Has("name") {
			if pairOf(q.Get("q")) == nil && q.Has("q") {
				n = q.Get("q")
			} else {
				n = q.Get("address")
			}
		}
		n = strings.TrimSpace(n)
		if at == nil && n == "" {
			return nil
		}
		return &MapFind{At: at, Name: n}
	case h == "waze.com" || strings.HasSuffix(h, ".waze.com"):
		at := pairOf(q.Get("ll"))
		if to := q.Get("to"); at == nil && strings.HasPrefix(to, "ll.") {
			at = pairOf(to[3:])
		}
		if at == nil {
			return nil
		}
		return &MapFind{At: at}
	}
	return nil
}

// ---- Plus Codes (Open Location Code: https://github.com/google/open-location-code) ----

const olcDigits = "23456789CFGHJMPQRVWX"

var olcPairs = []float64{20, 1, 0.05, 0.0025, 0.000125}

// olcDecode: the middle of the area a full code names.
func olcDecode(code string) *LatLng {
	d := strings.TrimRight(strings.Replace(strings.ToUpper(code), "+", "", 1), "0")
	if len(d) < 2 {
		return nil
	}
	for _, c := range d {
		if !strings.ContainsRune(olcDigits, c) {
			return nil
		}
	}
	var lat, lng, hLat, hLng float64
	for i := 0; i < len(d) && i < 10; i += 2 {
		r := olcPairs[i/2]
		lat += float64(strings.IndexByte(olcDigits, d[i])) * r
		x := byte('2')
		if i+1 < len(d) {
			x = d[i+1]
		}
		lng += float64(strings.IndexByte(olcDigits, x)) * r
		hLat, hLng = r, r
	}
	for i := 10; i < len(d); i++ {
		hLat /= 5
		hLng /= 4
		x := strings.IndexByte(olcDigits, d[i])
		lat += float64(x/4) * hLat
		lng += float64(x%4) * hLng
	}
	return okPoint(math.Min(90, lat-90+hLat/2), lng-180+hLng/2)
}

// olcHead: the first n digits of the code of a point.
func olcHead(at LatLng, n int) string {
	lat := math.Min(math.Max(at[0], -90), 89.9999999) + 90
	lng := math.Mod(math.Mod(at[1]+180, 360)+360, 360)
	var b strings.Builder
	for i := 0; i < n/2; i++ {
		r := olcPairs[i]
		a, c := math.Floor(lat/r), math.Floor(lng/r)
		b.WriteByte(olcDigits[int(a)])
		b.WriteByte(olcDigits[int(c)])
		lat -= a * r
		lng -= c * r
	}
	return b.String()
}

// PlusCode reads a full code, or a short one ("H2V8+V9 Makati") nearest to
// near; a short one only means somewhere within 40 km of near.
func PlusCode(code string, near *LatLng) *LatLng {
	c := strings.ToUpper(code)
	sep := strings.IndexByte(c, '+')
	if sep == 8 {
		return olcDecode(c)
	}
	if sep < 4 || sep > 8 || sep%2 != 0 || near == nil {
		return nil
	}
	pad := 8 - sep
	r := math.Pow(20, float64(2-pad/2))
	half := r / 2
	at := olcDecode(olcHead(*near, pad) + c)
	if at == nil {
		return nil
	}
	lat, lng := at[0], at[1]
	if near[0]+half < lat && lat-r >= -90 {
		lat -= r
	} else if near[0]-half > lat && lat+r <= 90 {
		lat += r
	}
	if near[1]+half < lng {
		lng -= r
	} else if near[1]-half > lng {
		lng += r
	}
	if metresBetween(*near, LatLng{lat, lng}) > 40000 {
		return nil
	}
	return okPoint(lat, lng)
}

// ---- in a pasted text ----

var (
	urlRe = regexp.MustCompile(`(?i)(?:https?://|maps\.app\.goo\.gl|goo\.gl/maps|maps\.google\.|maps\.apple\.com|(?:www\.)?waze\.com)[^\s<>"'，。、）)]*`)
	// a Plus Code: four to eight before the "+" ("H2V8+V9", "7Q63H2V8+V9");
	// two are a floor or a lot ("GF+2F", "88+89"), not a place (review
	// 5b80f72 B27-4)
	plusRe   = regexp.MustCompile(`(?i)[23456789CFGHJMPQRVWX]{4,8}\+[23456789CFGHJMPQRVWX]{2,3}`)
	coordsRe = regexp.MustCompile(`(-?\d{1,2}\.\d{3,})\s*(?:,|，|\s)\s*(-?\d{1,3}\.\d{3,})`)
	urlTail  = regexp.MustCompile(`[.,;:!?]+$`)
	// degrees with N S E W, as Google Maps shows them (31°13'39.7"N
	// 121°28'38.6"E) or as a decimal (31.2277° N, 121.4774° E)
	dmsRe    = regexp.MustCompile(`(?i)` + dmsPart + `[\s,，;；/]*` + dmsPart)
	schemeRe = regexp.MustCompile(`(?i)^https?://`)
)

const dmsPart = `(\d{1,3}(?:\.\d+)?)\s*°\s*(?:(\d{1,2}(?:\.\d+)?)\s*['′’]\s*)?(?:(\d{1,2}(?:\.\d+)?)\s*(?:"|″|”|''|′′)\s*)?([NSEW])\b`

// dmsOf: the point of a dmsRe match
func dmsOf(s string, m []int) *LatLng {
	part := func(k int) (float64, byte) {
		v := 0.0
		for i, div := range []float64{1, 60, 3600} {
			if a := m[2*(k+i)]; a >= 0 {
				f, _ := strconv.ParseFloat(s[a:m[2*(k+i)+1]], 64)
				v += f / div
			}
		}
		h := s[m[2*(k+3)]] | 0x20
		if h == 's' || h == 'w' {
			v = -v
		}
		return v, h
	}
	a, ha := part(1)
	b, hb := part(5)
	if (ha == 'e' || ha == 'w') && (hb == 'n' || hb == 's') {
		a, b, ha, hb = b, a, hb, ha
	}
	if !(ha == 'n' || ha == 's') || !(hb == 'e' || hb == 'w') {
		return nil
	}
	return okPoint(math.Round(a*1e6)/1e6, math.Round(b*1e6)/1e6)
}

func wordByte(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// FindMapLink finds the location in a pasted text, if it has one, and where
// it is (bytes of s); near is the store, short Plus Codes are read near it.
func FindMapLink(s string, near *LatLng) (*MapFind, [2]int) {
	for _, m := range urlRe.FindAllStringIndex(s, -1) {
		a, b := m[0], m[1]
		// a bare host only where a word does not run into it ("xmaps.google.")
		if !strings.HasPrefix(strings.ToLower(s[a:]), "http") && a > 0 && (wordByte(s[a-1]) || s[a-1] == '.') {
			continue
		}
		raw := urlTail.ReplaceAllString(s[a:b], "")
		if r := ReadMapURL(raw); r != nil {
			r.Link = true
			return r, [2]int{a, a + len(raw)}
		}
	}
	for _, m := range dmsRe.FindAllStringSubmatchIndex(s, -1) {
		if at := dmsOf(s, m); at != nil {
			return &MapFind{At: at}, [2]int{m[0], m[1]}
		}
	}
	for _, m := range coordsRe.FindAllStringSubmatchIndex(s, -1) {
		a, b := m[0], m[1]
		// not part of a longer number
		if (a > 0 && (s[a-1] == '.' || (s[a-1] >= '0' && s[a-1] <= '9'))) || (b < len(s) && (s[b] == '.' || (s[b] >= '0' && s[b] <= '9'))) {
			continue
		}
		lat, _ := strconv.ParseFloat(s[m[2]:m[3]], 64)
		lng, _ := strconv.ParseFloat(s[m[4]:m[5]], 64)
		if at := okPoint(lat, lng); at != nil {
			return &MapFind{At: at}, [2]int{a, b}
		}
	}
	for _, m := range plusRe.FindAllStringIndex(s, -1) {
		a, b := m[0], m[1]
		if (a > 0 && (wordByte(s[a-1]) || s[a-1] == '+')) || (b < len(s) && (wordByte(s[b]) || s[b] == '+')) {
			continue
		}
		if at := PlusCode(s[a:b], near); at != nil {
			return &MapFind{At: at, Plus: true}, [2]int{a, b}
		}
	}
	return nil, [2]int{}
}
