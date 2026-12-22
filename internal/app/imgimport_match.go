package app

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Importing goods from pictures of a price list: the parts that only compare
// and convert (docs/MENU_IMAGE_IMPORT_DESIGN.md §5 and §11). Nothing here
// reads the database or calls the model, so the same input always gives the
// same answer.

// ImageVariant is one size of a row that prints several prices (小份 180 / 大份 240).
type ImageVariant struct {
	Name      string `json:"name"`
	PriceText string `json:"price_text"`
	Price     *int64 `json:"price"` // minor units; nil when the text is not a price
}

// RowMatch is the item of the store's catalogue a row was compared with.
type RowMatch struct {
	ItemID    int64  `json:"item_id"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	Category  string `json:"category"`
	Price     int64  `json:"price"`
	Published bool   `json:"published"`
	// By says why this item: "name" (same name), "code" (same code, name
	// close) or "near" (name close).
	By string `json:"by"`
	// CodeDiffers: the picture prints a code and the item has another one (or
	// none). CodeFree: no other item of the store uses the printed code, so it
	// can be written onto this item.
	CodeDiffers bool `json:"code_differs"`
	CodeFree    bool `json:"code_free"`
}

// ImageRow is one item read from a picture, what the store's catalogue says
// about it, and what the merchant decided.
type ImageRow struct {
	ID      int     `json:"id"` // stays the same while the import is reviewed
	ImageID int64   `json:"image_id"`
	Images  []int64 `json:"images"` // every picture this row was found on
	// Box is where the row is on the picture: x1, y1, x2, y2 in pixels; all
	// zero when unknown.
	Box         [4]int `json:"box"`
	Code        string `json:"code"`
	Category    string `json:"category"`
	Name        string `json:"name"`
	NameAlt     string `json:"name_alt"` // the same name in the second printed language
	Description string `json:"description"`
	PriceText   string `json:"price_text"` // as printed
	Price       *int64 `json:"price"`      // minor units; nil when missing or unreadable
	// Variants are the sizes of a row with several prices; VariantGroup is
	// what the sizes are called (规格, 份量, Size).
	VariantGroup string         `json:"variant_group"`
	Variants     []ImageVariant `json:"variants"`
	Unsure       []string       `json:"unsure"` // fields the model was not sure of
	// PriceUnchecked: the second text reading did not find this price on the picture.
	PriceUnchecked bool `json:"price_unchecked,omitempty"`
	Manual         bool `json:"manual,omitempty"` // added by hand

	// Worked out from the catalogue each time the rows change.
	Status      string    `json:"status"`  // new, same, price, maybe, fix
	Reasons     []string  `json:"reasons"` // why a row needs fixing
	Match       *RowMatch `json:"match"`
	NewCategory bool      `json:"new_category"`
	Blockers    []string  `json:"blockers"` // what stops the import: need_choice, code_taken
	// Changed: the catalogue moved under this row between the review and the import.
	Changed bool `json:"changed,omitempty"`

	// The merchant's decision: create, update (the matched item's price, and
	// its code when SetCode), skip, or "" for not chosen yet.
	Decision string `json:"decision"`
	SetCode  bool   `json:"set_code"`
	// Chosen: the merchant picked the decision; a default never overrides it.
	Chosen bool `json:"chosen"`
}

// base is the row's price: the one price, or the lowest of its sizes.
func (r *ImageRow) base() *int64 {
	if len(r.Variants) < 2 {
		return r.Price
	}
	var low *int64
	for i := range r.Variants {
		p := r.Variants[i].Price
		if p == nil {
			return nil
		}
		if low == nil || *p < *low {
			low = p
		}
	}
	return low
}

// specs turns the sizes into one required option group: the lowest price is
// the item's price and every size adds its difference to it.
func (r *ImageRow) specs() []OptionGroupInput {
	b := r.base()
	if len(r.Variants) < 2 || b == nil {
		return nil
	}
	g := OptionGroupInput{Name: strings.TrimSpace(r.VariantGroup), MinSelect: 1, MaxSelect: 1}
	if g.Name == "" {
		g.Name = "规格"
	}
	for _, v := range r.Variants {
		g.Options = append(g.Options, OptionInput{Name: strings.TrimSpace(v.Name), PriceDelta: *v.Price - *b})
	}
	return []OptionGroupInput{g}
}

// ---- prices as printed ----

var (
	priceThousandsDot   = regexp.MustCompile(`^\d{1,3}(\.\d{3})+(,\d{1,2})?$`) // 1.200 or 1.200,50
	priceThousandsComma = regexp.MustCompile(`^\d{1,3}(,\d{3})+(\.\d{1,2})?$`) // 1,200 or 1,200.50
	priceDecimalComma   = regexp.MustCompile(`^\d+,\d{1,2}$`)                  // 12,50
	pricePlain          = regexp.MustCompile(`^\d+(\.\d{1,2})?$`)              // 95 or 95.5
)

// imagePriceMax is the largest price a row can carry: ten million of the
// store's currency, the same cap as the spreadsheet import.
const imagePriceMax = 10_000_000 * 100

// parseMenuPrice turns a price as printed on a price list ("₱95", "180P",
// "1,200", "1.200,50", "12K", "+15", "RM 8.90") into minor units. Anything it
// does not understand ("时价", "95/110", "") is refused: a wrong price is
// worse than a missing one. Zero is refused too.
func parseMenuPrice(text string) (int64, bool) {
	s := strings.TrimSpace(toHalfWidth(text))
	s = strings.TrimPrefix(s, "+")
	// "Rs. 95", "Rp. 25.000", "25.000,-": a dot or comma with no digit after
	// it is part of a currency's short name or the ",-" that says no cents,
	// not of the number (review 5b80f72 B11-12). One with a digit after it
	// and none before stays and is refused below: ".50" is half a peso, not
	// 50.00 (review 21f1e0c B09+B10+B11+B12a-2)
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(s), ",-"), ".-"))
	if rs := []rune(s); len(rs) > 0 {
		var keep strings.Builder
		for i, r := range rs {
			if (r == '.' || r == ',') && !(i+1 < len(rs) && unicode.IsDigit(rs[i+1])) {
				keep.WriteRune(' ')
				continue
			}
			keep.WriteRune(r)
		}
		s = strings.TrimSpace(keep.String())
	}
	// A K right after the number is thousands (12K, 12.5k, 25k đ, 12K VND),
	// as price lists in Vietnam and Indonesia write it; a word that starts
	// with K (KRW) is not (review 58fcf7d J11).
	mult := int64(1)
	if thousandsK(s) {
		mult = 1000
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsDigit(r) && r < 128, r == '.', r == ',':
			b.WriteRune(r)
		case r == '-', r == '/', r == '~', r == '+':
			return 0, false // a range, two prices or a negative number
		case unicode.IsSpace(r), unicode.Is(unicode.Sc, r), unicode.IsLetter(r):
			// currency signs and names (₱, P, PHP, RM, 元) and spaces
		default:
			return 0, false
		}
	}
	n := b.String()
	// Digits must be one run: "95 110" is two prices.
	if strings.Count(strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsDigit(r) && r < 128) && r != '.' && r != ','
	}), " "), " ") > 0 {
		return 0, false
	}
	switch {
	case priceThousandsDot.MatchString(n):
		n = strings.ReplaceAll(strings.ReplaceAll(n, ".", ""), ",", ".")
	case priceThousandsComma.MatchString(n):
		n = strings.ReplaceAll(n, ",", "")
	case priceDecimalComma.MatchString(n):
		n = strings.ReplaceAll(n, ",", ".")
	case pricePlain.MatchString(n):
	default:
		return 0, false
	}
	whole, frac, _ := strings.Cut(n, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 12 {
		return 0, false
	}
	w, err1 := strconv.ParseInt(whole, 10, 64)
	f, err2 := strconv.ParseInt(frac, 10, 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	if mult > 1 && w > math.MaxInt64/100/mult {
		return 0, false
	}
	minor := (w*100 + f) * mult
	if minor <= 0 || minor > imagePriceMax {
		return 0, false
	}
	return minor, true
}

// thousandsK tells whether a K follows the last digit of a price, with only
// spaces between, and is a word of its own: "12K", "25k đ", "12 K VND".
func thousandsK(s string) bool {
	last := strings.LastIndexFunc(s, func(r rune) bool { return unicode.IsDigit(r) && r < 128 })
	if last < 0 {
		return false
	}
	rest := []rune(strings.TrimLeft(s[last+1:], " "))
	if len(rest) == 0 || (rest[0] != 'k' && rest[0] != 'K') {
		return false
	}
	return len(rest) == 1 || !unicode.IsLetter(rest[1])
}

// ---- names ----

// toHalfWidth turns full-width letters, digits and punctuation into the
// ordinary ones (Ａ１ → A1, ３０ → 30).
func toHalfWidth(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E:
			return r - 0xFEE0
		case r == 0x3000:
			return ' '
		}
		return r
	}, s)
}

// normName is a name as it is compared: half width, lower case, Traditional
// Chinese as Simplified, and only letters and digits (so spaces, brackets,
// dots and stars do not matter, but what is inside brackets does:
// 青岛（罐装） and 青岛（瓶装） stay two items).
func normName(s string) string {
	s = strings.ToLower(toHalfWidth(s))
	if hasHan(s) {
		if c := convertChinese(s, "zh"); c != "" {
			s = c
		}
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// normCode is an item code as stored: upper case, half width, no spaces.
func normCode(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(toHalfWidth(s)), ""))
}

// nearName says whether two names (already through normName) are close
// enough to be the same item written differently. The rules are fixed so
// that the answer never depends on a model:
//   - one contains the other, the shorter is at least 2 characters and at
//     least half as long as the longer (薯条 / 炸薯条);
//   - both are at least 5 characters and one character apart (黑糖波霸鲜奶 /
//     黑糖波霸牛奶); shorter names differ by one character all the time
//     (黄瓜炒蛋 / 苦瓜炒蛋);
//   - both are at least 5 characters and share three quarters of their
//     neighbouring pairs of characters.
func nearName(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) > len(rb) {
		ra, rb = rb, ra
		a, b = b, a
	}
	if len(ra) >= 2 && len(ra)*2 >= len(rb) && strings.Contains(b, a) {
		return true
	}
	if len(ra) < 5 {
		return false
	}
	if len(rb)-len(ra) <= 1 && editDistance(ra, rb) <= 1 {
		return true
	}
	return pairSimilarity(ra, rb) >= 0.75
}

func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// pairSimilarity is twice the number of shared neighbouring pairs over the
// number of pairs in both names (the Dice coefficient).
func pairSimilarity(a, b []rune) float64 {
	if len(a) < 2 || len(b) < 2 {
		return 0
	}
	pairs := map[[2]rune]int{}
	for i := 0; i+1 < len(a); i++ {
		pairs[[2]rune{a[i], a[i+1]}]++
	}
	shared := 0
	for i := 0; i+1 < len(b); i++ {
		p := [2]rune{b[i], b[i+1]}
		if pairs[p] > 0 {
			pairs[p]--
			shared++
		}
	}
	return 2 * float64(shared) / float64(len(a)-1+len(b)-1)
}

// ---- comparing rows with the catalogue ----

// catItem is one item of the store's catalogue as the comparison sees it.
type catItem struct {
	ID        int64
	Name      string
	NameEn    string
	Code      string
	Category  string
	Price     int64
	Published bool
}

const maxItemCode = 12

// classifyRows works out every row's status, the item it matches and what
// still stops the import. cats are the names of the store's categories. A
// decision the merchant made is kept as long as the row's status still
// allows it; otherwise the row goes back to its default.
func classifyRows(rows []ImageRow, items []catItem, cats map[string]bool) {
	byName := map[string][]int{} // name as compared -> catalogue items
	byCode := map[string]int{}
	for i, it := range items {
		for _, k := range []string{normName(it.Name), normName(it.NameEn)} {
			if k != "" {
				byName[k] = append(byName[k], i)
			}
		}
		if c := normCode(it.Code); c != "" {
			if _, ok := byCode[c]; !ok {
				byCode[c] = i
			}
		}
	}
	keys := make([][]string, len(rows))
	batchNames, batchCodes := map[string][]int{}, map[string][]int{}
	for i := range rows {
		r := &rows[i]
		r.Code = normCode(r.Code)
		r.Name, r.Category = strings.TrimSpace(r.Name), strings.TrimSpace(r.Category)
		r.Status, r.Reasons, r.Match, r.Blockers, r.NewCategory = "", []string{}, nil, []string{}, false
		if r.Images == nil {
			r.Images = []int64{}
		}
		if r.Unsure == nil {
			r.Unsure = []string{}
		}
		if r.Variants == nil {
			r.Variants = []ImageVariant{}
		}
		if k := normName(r.Name); k != "" {
			keys[i] = append(keys[i], k)
			batchNames[k] = append(batchNames[k], i)
		}
		if k := normName(r.NameAlt); k != "" && (len(keys[i]) == 0 || k != keys[i][0]) {
			keys[i] = append(keys[i], k)
		}
		if r.Code != "" {
			batchCodes[r.Code] = append(batchCodes[r.Code], i)
		}
		// What is wrong with the row itself.
		if len(keys[i]) == 0 || r.Name == "" {
			r.Reasons = append(r.Reasons, "name_missing")
		}
		if len([]rune(r.Name)) > 120 {
			r.Reasons = append(r.Reasons, "name_long")
		}
		if r.Category == "" {
			r.Reasons = append(r.Reasons, "category_missing")
		}
		if len([]rune(r.Code)) > maxItemCode {
			r.Reasons = append(r.Reasons, "code_long")
		}
		if r.base() == nil {
			r.Reasons = append(r.Reasons, "price_missing")
		}
		if len(r.Variants) >= 2 {
			seen := map[string]bool{}
			for _, v := range r.Variants {
				n := normName(v.Name)
				if n == "" || seen[n] {
					r.Reasons = append(r.Reasons, "spec_name_missing")
					break
				}
				seen[n] = true
			}
		}
		r.NewCategory = r.Category != "" && !cats[r.Category]
	}
	// Twice in the same import: the same name, or one code on two names.
	for _, idx := range batchNames {
		if len(idx) > 1 {
			for _, i := range idx {
				rows[i].Reasons = append(rows[i].Reasons, "dup_in_batch")
			}
		}
	}
	for _, idx := range batchCodes {
		if len(idx) > 1 {
			for _, i := range idx {
				if !hasString(rows[i].Reasons, "dup_in_batch") {
					rows[i].Reasons = append(rows[i].Reasons, "code_dup_batch")
				}
			}
		}
	}
	// Same name: the surest match. An item one row matched by name is not
	// offered to another row as "close".
	claimed := map[int]bool{}
	matched := make([]int, len(rows))
	for i := range rows {
		matched[i] = -1
		best := -1
		for _, k := range keys[i] {
			for _, ci := range byName[k] {
				if best < 0 || (rows[i].Code != "" && normCode(items[ci].Code) == rows[i].Code && normCode(items[best].Code) != rows[i].Code) {
					best = ci
				}
			}
		}
		if best >= 0 {
			matched[i] = best
			claimed[best] = true
		}
	}
	for i := range rows {
		r := &rows[i]
		by := "name"
		ci := matched[i]
		if ci < 0 && len(keys[i]) > 0 {
			// Same code: the same item if the names are close, a clash if not.
			if c, ok := byCode[r.Code]; ok && r.Code != "" {
				ci, by = c, "code"
				if !rowNear(keys[i], items[c]) {
					by = "clash"
				}
			} else {
				ci, by = nearest(keys[i], items, claimed), "near"
			}
		}
		if ci >= 0 {
			it := items[ci]
			m := &RowMatch{ItemID: it.ID, Name: it.Name, Code: it.Code, Category: it.Category, Price: it.Price,
				Published: it.Published, By: by}
			if r.Code != "" && normCode(it.Code) != r.Code {
				m.CodeDiffers = true
				_, used := byCode[r.Code]
				m.CodeFree = !used
			}
			r.Match = m
			if by == "clash" {
				m.By = "code"
				r.Reasons = append(r.Reasons, "code_conflict")
			}
		}
		base := r.base()
		switch {
		case len(r.Reasons) > 0:
			r.Status = "fix"
		case r.Match == nil:
			r.Status = "new"
		case r.Match.By != "name":
			r.Status = "maybe"
		case *base == r.Match.Price:
			r.Status = "same"
		default:
			r.Status = "price"
		}
		// The decision: keep the merchant's while it is still possible.
		if r.Match == nil || !r.Match.CodeDiffers || !r.Match.CodeFree {
			r.SetCode = false
		}
		ok := false
		switch r.Status {
		case "new":
			ok = r.Decision == "create" || r.Decision == "skip"
		case "same":
			ok = r.Decision == "skip" || (r.Decision == "update" && r.SetCode)
		case "price", "maybe":
			ok = r.Decision == "create" || r.Decision == "update" || r.Decision == "skip"
		}
		if !ok || !r.Chosen {
			r.Chosen = ok && r.Chosen
			if !r.Chosen {
				r.SetCode = false
				switch r.Status {
				case "new":
					r.Decision = "create"
				case "maybe":
					r.Decision = "" // never decided for the merchant
				default:
					r.Decision = "skip"
				}
			}
		}
		if r.Status == "maybe" && r.Decision == "" {
			r.Blockers = append(r.Blockers, "need_choice")
		}
		// After the import no two items of the store may share a code.
		if r.Decision == "create" && r.Code != "" {
			if _, used := byCode[r.Code]; used {
				r.Blockers = append(r.Blockers, "code_taken")
			}
		}
	}
}

// rowNear: one of the row's names is the same as or close to the item's.
func rowNear(keys []string, it catItem) bool {
	for _, k := range keys {
		for _, n := range []string{normName(it.Name), normName(it.NameEn)} {
			if n != "" && (k == n || nearName(k, n)) {
				return true
			}
		}
	}
	return false
}

// nearest is the catalogue item whose name is closest to the row's, among
// those no row matched by name; -1 when none is close.
func nearest(keys []string, items []catItem, claimed map[int]bool) int {
	best, bestScore := -1, 0.0
	for ci, it := range items {
		if claimed[ci] {
			continue
		}
		for _, n := range []string{normName(it.Name), normName(it.NameEn)} {
			for _, k := range keys {
				if n == "" || !nearName(k, n) {
					continue
				}
				// Rank: shared pairs first, then the smaller length gap; the
				// lower item id wins a tie so the answer is stable.
				score := pairSimilarity([]rune(k), []rune(n)) + 1/float64(2+absInt(len([]rune(k))-len([]rune(n))))
				if score > bestScore {
					best, bestScore = ci, score
				}
			}
		}
	}
	return best
}

func hasString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ImportPlan counts what applying the rows as decided would do.
type ImportPlan struct {
	Create        int `json:"create"`
	UpdatePrice   int `json:"update_price"`
	UpdateCode    int `json:"update_code"`
	Skip          int `json:"skip"`
	NewCategories int `json:"new_categories"`
	Blocked       int `json:"blocked"` // rows that stop the import
}

func planRows(rows []ImageRow) ImportPlan {
	var p ImportPlan
	newCats := map[string]bool{}
	for i := range rows {
		r := &rows[i]
		if len(r.Blockers) > 0 {
			p.Blocked++
			continue
		}
		switch r.Decision {
		case "create":
			p.Create++
			if r.NewCategory {
				newCats[r.Category] = true
			}
		case "update":
			changed := false
			if b := r.base(); b != nil && r.Match != nil && *b != r.Match.Price {
				p.UpdatePrice++
				changed = true
			}
			if r.SetCode {
				p.UpdateCode++
				changed = true
			}
			if !changed {
				p.Skip++
			}
		default:
			p.Skip++
		}
	}
	p.NewCategories = len(newCats)
	return p
}

// mergeRows adds freshly read rows to an import. A row that is already there
// with the same name, code and prices (the cover and an inside page both list
// it) is not added twice: the row that is there remembers the second picture.
func mergeRows(have []ImageRow, add []ImageRow) []ImageRow {
	next := 1
	for _, r := range have {
		if r.ID >= next {
			next = r.ID + 1
		}
	}
	sig := func(r *ImageRow) string {
		parts := []string{normName(r.Name), normCode(r.Code)}
		if b := r.base(); b != nil {
			parts = append(parts, strconv.FormatInt(*b, 10))
		} else {
			return "" // a row without a price is never folded into another
		}
		vs := []string{}
		for _, v := range r.Variants {
			if v.Price != nil {
				vs = append(vs, normName(v.Name)+"="+strconv.FormatInt(*v.Price, 10))
			}
		}
		sort.Strings(vs)
		return strings.Join(append(parts, vs...), "\x00")
	}
	seen := map[string]int{}
	for i := range have {
		if s := sig(&have[i]); s != "" && normName(have[i].Name) != "" {
			seen[s] = i
		}
	}
	for _, r := range add {
		if s := sig(&r); s != "" && normName(r.Name) != "" {
			if i, ok := seen[s]; ok {
				if !hasInt64(have[i].Images, r.ImageID) {
					have[i].Images = append(have[i].Images, r.ImageID)
				}
				continue
			}
			seen[s] = len(have)
		}
		r.ID = next
		next++
		have = append(have, r)
	}
	return have
}

func hasInt64(list []int64, v int64) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
