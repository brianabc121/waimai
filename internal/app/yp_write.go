package app

// Listing and changing entries of the directory (docs/YELLOW_PAGES_DESIGN.md
// §7): who may list what (HY17, HY18), what an entry holds (HY19), the same
// shop listed before (HY20), the numbers checked (HY21, HY22), what is
// looked at first (HY23), what is never listed (HY24, HY50, HY51) and how
// many (HY25).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
)

const (
	ypNameMin    = 2
	ypNameMax    = 40
	ypTaglineMax = 30
	ypIntroMax   = 1000
	ypPriceMax   = 100
	ypAddressMax = 200
	ypWebsiteMax = 200
	ypPhotosMax  = 9
	ypPhonesMax  = 2
	ypLangsMax   = 6
	ypExtraMax   = 2
	// a number checked by our code is fresh for an entry for a day (HY21)
	ypCheckFresh = 24 * time.Hour
	// the same shop: a name this like another within ypSameMetres (HY20)
	ypSameName   = 0.45
	ypSameMetres = 100
	// an entry changed within so many days of being listed (or claimed)
	// is looked at again when its name or numbers change (HY23, HY43)
	ypEarlyDays = 30
	// a name changed to one this unlike the old is a new business (HY27)
	ypNameKept = 0.5
)

// ypVisitKms are the reaches of one who goes to people (HY2); 0 is the
// whole circle of the city.
var ypVisitKms = []int{0, 5, 10, 20, 50}

// ypMessengers are the accounts an entry gives (HY12): numbers for the
// first two, names for the others.
var ypMessengers = []string{"whatsapp", "viber", "wechat", "line", "telegram"}

var ypHandleRe = regexp.MustCompile(`^[A-Za-z0-9_.@-]{2,40}$`)

// YpHours are when an entry is open (HY11): every week (Days, Monday first,
// each day up to three spans "08:00"–"20:00", a span past midnight closing
// earlier than it opens), round the clock, by appointment, or not said.
type YpHours struct {
	Mode string        `json:"mode"`
	Days [][][2]string `json:"days,omitempty"`
}

var (
	ypHourModes = []string{"week", "24h", "ask", "none"}
	ypTimeRe    = regexp.MustCompile(`^(?:[01]\d|2[0-3]):[0-5]\d$`)
)

func ypMinutes(s string) int {
	if s == "24:00" {
		return 24 * 60
	}
	var h, m int
	fmt.Sscanf(s, "%d:%d", &h, &m)
	return h*60 + m
}

func (h *YpHours) clean() error {
	if h.Mode == "" {
		h.Mode = "none"
	}
	if !slices.Contains(ypHourModes, h.Mode) {
		return ErrValidation("hours are week, 24h, ask or none")
	}
	if h.Mode != "week" {
		h.Days = nil
		return nil
	}
	if len(h.Days) != 7 {
		return ErrValidation("the hours of a week are seven days")
	}
	any := false
	for i, d := range h.Days {
		if len(d) > 3 {
			return ErrValidation("three spans a day at most")
		}
		for _, s := range d {
			if !ypTimeRe.MatchString(s[0]) || !(ypTimeRe.MatchString(s[1]) || s[1] == "24:00") || s[0] == s[1] {
				return ErrValidation("a span is two times, 08:00 to 20:00")
			}
			any = true
		}
		h.Days[i] = ypSpansApart(d)
	}
	if !any {
		return ErrValidation("say at least one day's hours, or choose another way")
	}
	return nil
}

// ypSpansApart are a day's spans, those that run into one another as one: the same one twice was listed twice (review 1184f67 F26a-13). One
// that closes before it opens goes past midnight.
func ypSpansApart(d [][2]string) [][2]string {
	if len(d) < 2 {
		return d
	}
	const day = 24 * 60
	type span struct{ from, to int }
	l := make([]span, len(d))
	for i, s := range d {
		l[i] = span{ypMinutes(s[0]), ypMinutes(s[1])}
		if l[i].to <= l[i].from {
			l[i].to += day
		}
	}
	slices.SortFunc(l, func(a, b span) int { return a.from - b.from })
	out := l[:1]
	for _, s := range l[1:] {
		if last := &out[len(out)-1]; s.from < last.to {
			last.to = max(last.to, s.to)
		} else {
			out = append(out, s)
		}
	}
	if len(out) == len(l) {
		return d
	}
	res := make([][2]string, len(out))
	for i, s := range out {
		to := s.to
		switch {
		case to-s.from >= day:
			return [][2]string{{"00:00", "24:00"}}
		case to > day:
			to -= day
		}
		res[i] = [2]string{fmt.Sprintf("%02d:%02d", s.from/60, s.from%60), fmt.Sprintf("%02d:%02d", to/60, to%60)}
	}
	return res
}

// openAt says whether it is open at t (in its own clock), and whether that is known.
func (h YpHours) openAt(t time.Time) (open, known bool) {
	switch h.Mode {
	case "24h":
		return true, true
	case "week":
	default:
		return false, false
	}
	if len(h.Days) != 7 {
		return false, false
	}
	now := t.Hour()*60 + t.Minute()
	day := (int(t.Weekday()) + 6) % 7
	for _, s := range h.Days[day] {
		o, c := ypMinutes(s[0]), ypMinutes(s[1])
		if c > o && now >= o && now < c || c < o && now >= o {
			return true, true
		}
	}
	// a span of the day before that goes past midnight
	for _, s := range h.Days[(day+6)%7] {
		if o, c := ypMinutes(s[0]), ypMinutes(s[1]); c < o && now < c {
			return true, true
		}
	}
	return false, true
}

// YpIn is what one listing an entry fills in (HY19).
type YpIn struct {
	// Kind: business, person, org; Own: 登我自己的 (false: 推荐一家, HY18)
	Kind string `json:"kind"`
	Own  bool   `json:"own"`
	// Category: a second-level category's slug; Extra up to two more
	Category string   `json:"category"`
	Extra    []string `json:"extra"`
	Name     string   `json:"name"`
	Tagline  string   `json:"tagline"`
	Intro    string   `json:"intro"`
	// Photos as uploaded for a post (SavePostPhoto), up to nine
	Photos []PostPhoto `json:"photos"`
	// Phones: one or two numbers; PhonesShown false keeps them back, only
	// 站内咨询 (a person's choice, HY12)
	Phones      []string          `json:"phones"`
	PhonesShown *bool             `json:"phones_shown"`
	Messengers  map[string]string `json:"messengers"`
	Website     string            `json:"website"`
	// PlaceMode: shop (Address and At), visit (VisitKm round At, 0 the
	// whole circle), online; At for those two is where the one who goes
	// starts from, or their address, never shown (§15)
	PlaceMode string  `json:"place_mode"`
	Address   string  `json:"address"`
	At        *LatLng `json:"at"`
	VisitKm   int     `json:"visit_km"`
	// Plaza: the city the page is looking at, when no point is known
	Plaza     int64    `json:"plaza"`
	Hours     YpHours  `json:"hours"`
	RestUntil string   `json:"rest_until"`
	Langs     []string `json:"langs"`
	PriceNote string   `json:"price_note"`
	// NotSame: "不是，继续登" after the same shop was found (HY20);
	// NotesOK: the notes were read (登记须知, HY54)
	NotSame bool   `json:"not_same"`
	NotesOK bool   `json:"notes_ok"`
	Lang    string `json:"lang"`
	// ToFeed: 同时发到动态 (HY26), only as it is listed; it is the day's post
	ToFeed bool `json:"to_feed"`
	// noPhoneOK: one the platform's key puts in may have no number (YY64)
	noPhoneOK bool
	// catHeld: any of its categories is looked at first (HY23), as ypCats
	// read them
	catHeld bool
	// was: the name it has, looked: claimed and checked by the platform (reserved)
	was    string
	looked bool
}

func (in *YpIn) clean() error {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.Tagline = strings.Join(strings.Fields(in.Tagline), " ")
	in.Intro = strings.TrimSpace(in.Intro)
	in.PriceNote = strings.TrimSpace(in.PriceNote)
	in.Address = strings.TrimSpace(in.Address)
	in.Website = strings.TrimSpace(in.Website)
	in.Category = strings.TrimSpace(in.Category)
	n := utf8.RuneCountInString
	switch {
	case !slices.Contains(ypKinds, in.Kind):
		return ErrValidation("business, person or org")
	case n(in.Name) < ypNameMin || n(in.Name) > ypNameMax:
		return ErrValidation(fmt.Sprintf("a name is %d–%d characters", ypNameMin, ypNameMax))
	case n(in.Tagline) > ypTaglineMax:
		return ErrValidation(fmt.Sprintf("the line is %d characters at most", ypTaglineMax))
	case n(in.Intro) > ypIntroMax:
		return ErrValidation(fmt.Sprintf("the intro is %d characters at most", ypIntroMax))
	case n(in.PriceNote) > ypPriceMax:
		return ErrValidation(fmt.Sprintf("the price note is %d characters at most", ypPriceMax))
	case n(in.Address) > ypAddressMax:
		return ErrValidation("the address is too long")
	case len(in.Photos) > ypPhotosMax:
		return ErrValidation(fmt.Sprintf("%d pictures at most", ypPhotosMax))
	case len(in.Extra) > ypExtraMax:
		return ErrValidation(fmt.Sprintf("%d more categories at most", ypExtraMax))
	case !slices.Contains([]string{"shop", "visit", "online"}, in.PlaceMode):
		return ErrValidation("shop, visit or online")
	}
	// HY18: one's own services are listed by themselves alone; someone
	// else's is a shop or an association
	if in.Kind == "person" && !in.Own {
		return Err(http.StatusUnprocessableEntity, "YP_PERSON_OWN", "a person's services are listed by that person")
	}
	if in.PlaceMode == "shop" {
		if in.At == nil || !validLatLng(*in.At) || in.Address == "" {
			return ErrValidation("a shop has its address and its place on the map")
		}
	} else if in.At != nil && !validLatLng(*in.At) {
		in.At = nil
	}
	if in.PlaceMode != "visit" {
		in.VisitKm = 0
	} else if !slices.Contains(ypVisitKms, in.VisitKm) {
		return ErrValidation("5, 10, 20 or 50 km, or the whole city")
	}
	if in.PlaceMode != "shop" {
		// a home is never on the map (§15)
		in.Address = ""
	}
	var phones []string
	for _, p := range in.Phones {
		if p = strings.TrimSpace(p); p != "" {
			phones = append(phones, p)
		}
	}
	if len(phones) == 0 && !in.noPhoneOK || len(phones) > ypPhonesMax {
		return ErrValidation(fmt.Sprintf("one or %d phone numbers", ypPhonesMax))
	}
	in.Phones = phones
	if in.PhonesShown != nil && !*in.PhonesShown && in.Kind != "person" {
		return ErrValidation("only a person keeps the numbers back")
	}
	if in.Website != "" && in.Kind == "person" {
		return ErrValidation("a website is a business's or an institution's")
	}
	if err := ypWebsiteOK(in.Website); err != nil {
		return err
	}
	m, err := ypCleanMessengers(in.Messengers)
	if err != nil {
		return err
	}
	in.Messengers = m
	if err := in.Hours.clean(); err != nil {
		return err
	}
	if in.RestUntil != "" {
		d, err := time.Parse("2006-01-02", in.RestUntil)
		if err != nil || d.Before(time.Now().AddDate(0, 0, -1)) || d.After(time.Now().AddDate(1, 0, 0)) {
			return ErrValidation("closed until a day within a year")
		}
	}
	langs, err := ypCleanLangs(in.Langs)
	if err != nil {
		return err
	}
	in.Langs = langs
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	return nil
}

// ypWebsiteOK: an entry's website is an address on the web (HY12), or none.
func ypWebsiteOK(w string) error {
	if w == "" {
		return nil
	}
	u, err := url.Parse(w)
	// https://a-bank.com@evil.example goes to evil.example (review bea0966 B52a-14)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || !strings.Contains(u.Hostname(), ".") ||
		len(w) > ypWebsiteMax {
		return ErrValidation("a website is an address that starts with https://")
	}
	return nil
}

// ypCleanMessengers keeps the accounts given (HY12): the numbers of
// WhatsApp and Viber, the others' handles.
func ypCleanMessengers(in map[string]string) (map[string]string, error) {
	m := map[string]string{}
	for k, v := range in {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if !slices.Contains(ypMessengers, k) {
			return nil, ErrValidation("whatsapp, viber, wechat, line or telegram")
		}
		if k != "whatsapp" && k != "viber" && !ypHandleRe.MatchString(strings.TrimPrefix(v, "@")) {
			return nil, ErrValidation("an account is 2–40 letters, digits, dots, dashes and underscores")
		}
		m[k] = v
	}
	return m, nil
}

// ypCleanLangs keeps the languages spoken there, once each.
func ypCleanLangs(in []string) ([]string, error) {
	langs := []string{}
	for _, l := range in {
		if slices.Contains(HireLangs, l) && !slices.Contains(langs, l) {
			langs = append(langs, l)
		}
	}
	if len(langs) > ypLangsMax {
		return nil, ErrValidation(fmt.Sprintf("%d languages at most", ypLangsMax))
	}
	return langs, nil
}

// text is what an entry says, read against the word lists.
func (in *YpIn) text() string {
	return strings.Join([]string{in.Name, in.Tagline, in.PriceNote, in.Intro}, "\n")
}

// ypPostBody is an entry's post's words: what the platform reads (§12).
func ypPostBody(name, tagline, price, intro string) string {
	head := name
	if tagline != "" {
		head += " · " + tagline
	}
	parts := []string{head}
	for _, s := range []string{price, intro} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}

// ypCats reads an entry's categories and says whether one listing it may:
// banned ones never, the platform's own only by the platform (HY24, HY51),
// a kind the category does not take not there.
func ypCats(ctx context.Context, q Querier, in *YpIn) (*YpCategory, []int64, error) {
	cat, err := ypCategoryBySlug(ctx, q, in.Category)
	if err != nil {
		return nil, nil, err
	}
	if err := ypCatOK(cat, in.Kind); err != nil {
		return nil, nil, err
	}
	in.catHeld = cat.Mode == "held"
	extra := []int64{}
	for _, s := range in.Extra {
		if s == in.Category {
			continue
		}
		c, err := ypCategoryBySlug(ctx, q, s)
		if err != nil {
			return nil, nil, err
		}
		if err := ypCatOK(c, in.Kind); err != nil {
			return nil, nil, err
		}
		// it is listed there as well: looked at first as in its own (review
		// bea0966 B52a-6)
		in.catHeld = in.catHeld || c.Mode == "held"
		if !slices.Contains(extra, c.ID) {
			extra = append(extra, c.ID)
		}
	}
	return cat, extra, nil
}

func ypCatOK(c *YpCategory, kind string) error {
	switch {
	case c.Mode == "banned":
		return ErrD(http.StatusUnprocessableEntity, "YP_CATEGORY_BANNED", "this kind cannot be listed in the directory", map[string]any{"category": c.Slug})
	case c.Mode == "platform":
		return ErrD(http.StatusForbidden, "YP_PLATFORM_ONLY", "only the platform lists these", map[string]any{"category": c.Slug})
	case !slices.Contains(c.Kinds, kind):
		return ErrD(http.StatusUnprocessableEntity, "YP_KIND_CATEGORY", "this category does not take this kind", map[string]any{"category": c.Slug, "kinds": c.Kinds})
	}
	return nil
}

// reserved is the word of the name only the platform gives (HY51), "" for
// none. The name an entry has may stay: a word reserved since stopped its
// keeper from changing its hours (review bea0966 B52a-22); one claimed that
// the platform checked may keep that word in another name.
func (in *YpIn) reserved(yr YpRules) string {
	if in.Name == in.was {
		return ""
	}
	words := yr.ReservedWords
	if in.looked {
		had := newYpText(in.was)
		words = slices.DeleteFunc(slices.Clone(words), had.has)
	}
	return ypWordsHit(in.Name, words)
}

// ypChecks reads what an entry says against the lists: a name only the
// platform gives (HY51), what is never listed (HY50), a link outside its
// field (HY52), the community's words; held says why it is looked at
// first, "" when it is not. The address and the website are read too: what
// is never said is refused there as well, a word of ours or an account in
// an address (which may stand beside a casino) is looked at first.
func (a *App) ypChecks(ctx context.Context, yr YpRules, in *YpIn, cat *YpCategory) (*TextCheck, string, error) {
	if w := in.reserved(yr); w != "" {
		return nil, "", ErrD(http.StatusForbidden, "YP_RESERVED_NAME", "only the platform lists a name with this word", map[string]any{"word": w})
	}
	text := in.text()
	if w := ypWordsHit(text, yr.BannedWords); w != "" {
		return nil, "", ErrD(http.StatusUnprocessableEntity, "YP_BANNED", "this cannot be listed in the directory", map[string]any{"word": w})
	}
	// a home to rent or sell goes to 房屋 (HY50); an agency's entry says it rents and sells
	if cat == nil || cat.Slug != "real-estate" {
		if w := ypWordsHit(text, yr.HomesWords); w != "" {
			return nil, "", ErrD(http.StatusUnprocessableEntity, "YP_GO_HOMES", "a home to rent or sell is listed in Homes", map[string]any{"word": w, "to": "/homes/new"})
		}
	}
	if m := postLinkRe.FindString(halfWidth(text + "\n" + in.Address)); m != "" {
		return nil, "", ErrD(http.StatusUnprocessableEntity, "YP_LINK", "a link goes in the website's field", map[string]any{"found": m})
	}
	where := strings.TrimSpace(in.Address + "\n" + in.Website)
	chk, err := a.checkText(ctx, text+"\n"+where, true)
	if err != nil {
		return nil, "", err
	}
	if chk.Block {
		return nil, "", errBlocked(chk.BlockRule)
	}
	held := ""
	switch {
	case in.catHeld:
		held = "category"
	case ypWordsHit(text, yr.HeldWords) != "", ypWordsHit(where, yr.BannedWords) != "", ypWordsHit(where, yr.HeldWords) != "",
		contactIn(in.Address, true) != "":
		held = "words"
	case chk.Held || chk.Rude:
		// no "send it anyway" on this page: looked at first, as a home and a
		// second-hand thing are (review bea0966 B52a-15)
		held = "words"
	}
	return chk, held, nil
}

// ypWhere is where an entry is.
type ypWhere struct {
	at      LatLng
	area    string
	plazaID int64
	country string
}

// ypPlace reads where an entry is: the shop's point, or where the one who
// goes to people or works online starts from (their position, their
// address, the store of their last order, the city they look at).
func (a *App) ypPlace(ctx context.Context, q Querier, rules CommunityRules, customerID int64, in *YpIn) (*ypWhere, error) {
	var at *LatLng
	if in.At != nil {
		at = in.At
	} else {
		pt, _, err := customerPoint(ctx, q, customerID, nil)
		if err != nil {
			return nil, err
		}
		at = pt
	}
	if at == nil {
		p, err := circleOf(ctx, q, in.Plaza)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return nil, errPlazaUnknown
		}
		at = p.Center
	}
	pl, area, err := a.plazaAt(ctx, q, rules, *at)
	if err != nil {
		return nil, err
	}
	if pl == nil {
		return nil, errPlazaUnknown
	}
	if area == "" {
		area = pl.Name
	}
	return &ypWhere{at: *at, area: clipRunes(area, 80), plazaID: pl.ID, country: pl.Country}, nil
}

// ypPhone is one number of an entry and when it took our code (nil: not checked).
type ypPhone struct {
	N  string     `json:"n"`
	OK *time.Time `json:"ok"`
}

// ypNumbers checks an entry's numbers (HY20–HY22): kept as E.164 for its
// country (a person's numbers take a text); never the account number of
// another customer (a person's number is listed by that person, HY22); on
// no more than PhoneMax entries; checked by our code when its keeper took
// one on it (their own account's number is checked already). A person's
// numbers must all be checked. was: the entry's numbers before a change.
func (a *App) ypNumbers(ctx context.Context, q Querier, yr YpRules, customerID, selfID int64, raw []string, country, kind string, own bool, was []ypPhone) ([]ypPhone, error) {
	use := phone.Business
	if kind == "person" {
		use = phone.SMS
	}
	var mine string
	if err := q.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, customerID).Scan(&mine); err != nil {
		return nil, err
	}
	out := []ypPhone{}
	for _, r := range raw {
		n, err := phoneOf(r, country, use)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out, func(p ypPhone) bool { return p.N == n }) {
			continue
		}
		if n != mine {
			had := slices.ContainsFunc(was, func(p ypPhone) bool { return p.N == n })
			if !had {
				// asked over and over, the answer below says whose number has an
				// account here (review bea0966 B52a-23)
				var tried int
				if err := q.QueryRow(ctx, `SELECT count(*) FROM yp_tries WHERE customer_id=$1 AND kind='number' AND at > now() - interval '1 day'`,
					customerID).Scan(&tried); err != nil {
					return nil, err
				}
				if tried >= ypNumberTries {
					return nil, Err(http.StatusTooManyRequests, "YP_NUMBER_TRIES", "too many numbers of other people today; try again tomorrow")
				}
			}
			var someone bool
			if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE phone=$1 AND id <> $2)`, n, customerID).Scan(&someone); err != nil {
				return nil, err
			}
			if someone {
				return nil, ErrD(http.StatusUnprocessableEntity, "YP_PERSONAL_NUMBER", "this looks like a person's number: they list it themselves",
					map[string]any{"phone": n})
			}
		}
		// the stores' own entries are the platform's, kept from their shops: a
		// chain's stores may share one number (docs/YELLOW_PAGES_DESIGN.md §22.3)
		var on int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM yp_entries WHERE $1 = ANY(phone_keys) AND status <> 'deleted' AND id <> $2 AND branch_id IS NULL`,
			n, selfID).Scan(&on); err != nil {
			return nil, err
		}
		if on >= yr.PhoneMax {
			return nil, ErrD(http.StatusConflict, "YP_PHONE_FULL", fmt.Sprintf("this number is on %d entries already", yr.PhoneMax),
				map[string]any{"phone": n, "max": yr.PhoneMax})
		}
		p := ypPhone{N: n}
		if own {
			if n == mine {
				now := time.Now().UTC()
				p.OK = &now
			} else {
				var at time.Time
				err := q.QueryRow(ctx, `SELECT checked_at FROM yp_phone_checks WHERE customer_id=$1 AND phone=$2 AND checked_at > now() - $3::interval`,
					customerID, n, fmt.Sprintf("%d seconds", int(ypCheckFresh.Seconds()))).Scan(&at)
				switch {
				case err == nil:
					p.OK = &at
				case !isNoRows(err):
					return nil, err
				}
			}
			if p.OK == nil {
				for _, w := range was {
					if w.N == n && w.OK != nil {
						p.OK = w.OK
					}
				}
			}
		}
		if kind == "person" && p.OK == nil {
			return nil, ErrD(http.StatusUnprocessableEntity, "YP_PHONE_UNCHECKED", "check this number with the code we text it",
				map[string]any{"phone": n})
		}
		out = append(out, p)
	}
	return out, nil
}

// ypNumberTries: so many times a day a number is refused as someone's own
// (YP_PERSONAL_NUMBER) before no other number is answered for (B52a-23)
const ypNumberTries = 5

// ypTried counts a number refused as another customer's own: kept outside
// the refused transaction.
func (a *App) ypTried(ctx context.Context, customerID int64, err error) error {
	var e *Error
	if errors.As(err, &e) && e.Code == "YP_PERSONAL_NUMBER" {
		if _, xerr := a.DB.Exec(ctx, `INSERT INTO yp_tries (customer_id, kind) VALUES ($1, 'number')`, customerID); xerr != nil {
			return xerr
		}
	}
	return err
}

// ypMessengersOf keeps an entry's accounts, the numbers as E.164.
func ypMessengersOf(m map[string]string, country string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range m {
		if k == "whatsapp" || k == "viber" {
			n, err := phoneOf(v, country, phone.WhatsApp)
			if err != nil {
				return nil, err
			}
			out[k] = n
			continue
		}
		out[k] = strings.TrimPrefix(v, "@")
	}
	return out, nil
}

func phoneKeys(ps []ypPhone) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.N
	}
	return out
}

// ---- the same shop listed before (HY20) ----

// YpSame is an entry that may be the same as one being listed.
type YpSame struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Area    string `json:"area"`
	Claimed bool   `json:"claimed"`
	// Mine: the one asking keeps it, or listed it; Why: phone, name
	Mine bool   `json:"mine,omitempty"`
	Why  string `json:"why"`
	// Hidden: one that is not out (looked at, folded, taken down): said to be
	// there, not which
	Hidden bool `json:"hidden,omitempty"`
	// Deleted: one they took down themselves within ypSameDeletedDays (HY55)
	Deleted bool `json:"deleted,omitempty"`
}

// ypSameDeletedDays: an entry its keeper deleted is the same shop still for
// so long (HY55): deleted and listed again the next day, what people said
// of it and its yellow bar were gone (review bea0966 B52a-25).
const ypSameDeletedDays = 30

// YpSameIn is what the page asks about once a name and a number are in.
type YpSameIn struct {
	Name    string   `json:"name"`
	Phones  []string `json:"phones"`
	At      *LatLng  `json:"at"`
	Country string   `json:"country"`
	// Except: the entry being changed
	Except string `json:"except"`
}

// ypSame is what may be the same shop. To a customer (0: the platform, who
// reads them all) never a person's services: whose a private number is, is
// not told (HY8); one that is not out is said to be there, no more (review
// bea0966 B52a-7). Their own they deleted these days are among them (HY55);
// one they recommended is theirs until somebody claims it: then whether it
// was deleted is the other's to know (review 1184f67 B51a-9).
func ypSame(ctx context.Context, q Querier, customerID int64, name string, phones []string, at *LatLng, except int64) ([]YpSame, error) {
	args := []any{name, phones, except, customerID}
	theirs := `(e.customer_id = $4 OR e.customer_id IS NULL AND e.added_by = $4)`
	near := `$1::text IS NULL`
	if at != nil && validLatLng(*at) {
		arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
		near = `e.place_mode = 'shop' AND similarity(lower(e.name), lower($1)) >= ` + arg(ypSameName) +
			` AND ` + circleSQL("e.lat", "e.lng", *at, ypSameMetres/1000.0, arg)
	}
	rows, err := q.Query(ctx, `SELECT e.code, e.name, e.kind, e.area,
			e.claimed_at IS NOT NULL OR (e.customer_id IS NOT NULL AND e.added_by IS NULL) OR e.branch_id IS NOT NULL,
			coalesce(`+theirs+`, false), CASE WHEN e.phone_keys && $2::text[] THEN 'phone' ELSE 'name' END,
			e.status <> 'live' OR coalesce(p.status, '') <> 'published' OR EXISTS (SELECT 1 FROM yp_countries y WHERE y.country_code = e.country_code AND y.mode = 'off'),
			e.status = 'deleted'
		FROM yp_entries e LEFT JOIN posts p ON p.id = e.post_id
		WHERE (e.status <> 'deleted' OR e.merged_into IS NULL AND e.updated_at > now() - interval '`+strconv.Itoa(ypSameDeletedDays)+` days'
			AND `+theirs+`) AND e.id <> $3 AND (e.phone_keys && $2::text[] OR (`+near+`))
			AND ($4 = 0 OR e.kind <> 'person' OR e.customer_id = $4)
		ORDER BY e.phone_keys && $2::text[] DESC, e.id LIMIT 5`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (YpSame, error) {
		var s YpSame
		err := r.Scan(&s.Code, &s.Name, &s.Kind, &s.Area, &s.Claimed, &s.Mine, &s.Why, &s.Hidden, &s.Deleted)
		if s.Hidden = s.Hidden && !s.Mine && customerID != 0; s.Hidden {
			s = YpSame{Why: s.Why, Hidden: true}
		}
		return s, err
	})
}

// YpSameOf answers "这家可能已经登过了" while the page is filled in.
func (a *App) YpSameOf(ctx context.Context, customerID int64, in YpSameIn) ([]YpSame, error) {
	name := strings.Join(strings.Fields(in.Name), " ")
	var phones []string
	// an entry's two numbers, not a list of them
	for _, p := range in.Phones[:min(len(in.Phones), ypPhonesMax)] {
		if n, err := phoneOf(p, in.Country, phone.Business); err == nil {
			phones = append(phones, n)
		}
	}
	var except int64
	if in.Except != "" {
		if err := a.DB.QueryRow(ctx, `SELECT id FROM yp_entries WHERE code=$1`, in.Except).Scan(&except); err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	if utf8.RuneCountInString(name) < ypNameMin && len(phones) == 0 {
		return []YpSame{}, nil
	}
	if phones == nil {
		phones = []string{}
	}
	return ypSame(ctx, a.DB, customerID, name, phones, in.At, except)
}

// errYpBlocked: the platform stopped them in the directory until then (HY53).
func errYpBlocked(until *time.Time) *Error {
	return ErrD(http.StatusForbidden, "YP_BLOCKED", "you cannot list in the directory for now", map[string]any{"until": until})
}

func errYpSame(list []YpSame) *Error {
	return ErrD(http.StatusConflict, "YP_SAME", "this may be listed already", map[string]any{"entries": list})
}

// ---- who may list, and how many (HY17, HY25) ----

// YpQuota is what the page that lists an entry shows first.
type YpQuota struct {
	// Why one cannot list now: "", gate, muted, off, paused, closed, blocked, limit
	Why          string     `json:"why,omitempty"`
	Gate         []string   `json:"gate,omitempty"`
	BlockedUntil *time.Time `json:"blocked_until,omitempty"`
	// Own entries now and at most; Adds (推荐一家) today and in all
	Own       int  `json:"own"`
	Max       int  `json:"max"`
	Newbie    bool `json:"newbie"`
	AddsToday int  `json:"adds_today"`
	AddsDay   int  `json:"adds_day"`
	Adds      int  `json:"adds"`
	AddsMax   int  `json:"adds_max"`
	Today     int  `json:"today"`
	NewDay    int  `json:"new_day"`
	// PhoneMax entries one number is on (HY20)
	PhoneMax  int  `json:"phone_max"`
	NeedNotes bool `json:"need_notes"`
	// Mode of the directory in the country: open, view, off
	Mode string `json:"mode"`
	// Country of the point asked about
	Country string `json:"country,omitempty"`
}

func ypNewbie(r YpRules, w *writerState) bool {
	return !w.hasOrder && time.Since(w.joined) < time.Duration(r.NewbieDays)*24*time.Hour
}

func (a *App) ypQuota(ctx context.Context, q Querier, customerID int64, country string) (*YpQuota, *writerState, YpRules, error) {
	yr, err := a.ypRules(ctx, q)
	if err != nil {
		return nil, nil, yr, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, nil, yr, err
	}
	w, err := a.writer(ctx, q, customerID)
	if err != nil {
		return nil, nil, yr, err
	}
	out := &YpQuota{AddsDay: yr.AddsDay, AddsMax: yr.AddsMax, NewDay: yr.NewDay, PhoneMax: yr.PhoneMax}
	if !w.ageOK || w.ageMin < yr.AgeMin {
		out.Gate = append(out.Gate, "age")
	}
	if !w.rulesOK {
		out.Gate = append(out.Gate, "rules")
	}
	var notes bool
	var blocked *time.Time
	if err := q.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM yp_entries WHERE customer_id=$1 AND status <> 'deleted'),
			(SELECT count(*) FROM yp_entries WHERE added_by=$1 AND customer_id IS NULL AND created_at > now() - interval '1 day'),
			(SELECT count(*) FROM yp_entries WHERE added_by=$1 AND customer_id IS NULL AND status <> 'deleted'),
			(SELECT count(*) FROM yp_entries WHERE (customer_id=$1 OR added_by=$1) AND created_at > now() - interval '1 day'),
			p.yp_ok_at IS NOT NULL, p.yp_blocked_until
		FROM community_profiles p WHERE p.customer_id=$1`, customerID).
		Scan(&out.Own, &out.AddsToday, &out.Adds, &out.Today, &notes, &blocked); err != nil {
		return nil, nil, yr, err
	}
	out.NeedNotes = !notes
	out.Newbie = ypNewbie(yr, w)
	out.Max = yr.MaxOwn
	if out.Newbie {
		out.Max = min(yr.NewbieOwn, yr.MaxOwn)
	}
	out.Mode = "open"
	if country != "" {
		if out.Mode, err = ypMode(ctx, q, country); err != nil {
			return nil, nil, yr, err
		}
	}
	switch {
	case w.off:
		out.Why = "off"
	case rules.Paused:
		out.Why = "paused"
	case len(out.Gate) > 0:
		out.Why = "gate"
	case w.muted != nil:
		out.Why = "muted"
	case out.Mode != "open":
		out.Why = "closed"
	case blocked != nil && blocked.After(time.Now()):
		out.Why, out.BlockedUntil = "blocked", blocked
	}
	return out, w, yr, nil
}

// YpQuotaOf answers what the customer may list, in a country when it is
// known; or in the country of a point, which the answer names: an entry put
// there is of it (ypPlace).
func (a *App) YpQuotaOf(ctx context.Context, customerID int64, country string, at *LatLng) (*YpQuota, error) {
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	if at != nil {
		if err := a.syncPlazas(ctx); err != nil {
			return nil, err
		}
		rules, err := a.communityRules(ctx)
		if err != nil {
			return nil, err
		}
		pl, _, err := a.plazaAt(ctx, a.DB, rules, *at)
		if err != nil {
			return nil, err
		}
		if pl == nil {
			return nil, errPlazaUnknown
		}
		country = pl.Country
	}
	out, _, _, err := a.ypQuota(ctx, a.DB, customerID, strings.ToUpper(strings.TrimSpace(country)))
	if err == nil && at != nil {
		out.Country = country
	}
	return out, err
}

// SavedYp is an entry just listed or changed: Status review while the
// platform looks at it, live once out; folded or removed one changed while
// it is.
type SavedYp struct {
	ID     int64  `json:"id"`
	Code   string `json:"code"`
	Status string `json:"status"`
	PostID int64  `json:"post_id"`
	// Feed: where its post went in the plaza's feed (HY26): in, held (the
	// platform looks first), full (the store's post of the day is out
	// already), out (not in the plaza now); none when not sent
	Feed string `json:"feed,omitempty"`
}

// CreateYp lists an entry: the customer's own, or someone else's shop.
func (a *App) CreateYp(ctx context.Context, customerID int64, in YpIn, idemKey string) (*SavedYp, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cat, extra, err := ypCats(ctx, a.DB, &in)
	if err != nil {
		return nil, err
	}
	chk, held, err := a.ypChecks(ctx, yr, &in, cat)
	if err != nil {
		return nil, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &SavedYp{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("yp:%d", customerID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, "yp", 0)
		if err != nil {
			return err
		}
		where, err := a.ypPlace(ctx, tx, rules, customerID, &in)
		if err != nil {
			return err
		}
		quota, _, _, err := a.ypQuota(ctx, tx, customerID, where.country)
		if err != nil {
			return err
		}
		switch quota.Why {
		case "gate":
			return errGate(quota.Gate...)
		case "closed":
			return errYpOff
		case "blocked":
			return errYpBlocked(quota.BlockedUntil)
		case "off":
			return errCommunityOff
		case "paused":
			return errCommunityPaused
		case "muted":
			return errMuted(*w.muted)
		}
		if quota.Today >= yr.NewDay {
			return errDailyLimit("yp", yr.NewDay)
		}
		if in.Own && quota.Own >= quota.Max {
			return ErrD(http.StatusConflict, "YP_LIMIT", fmt.Sprintf("%d entries of your own at once", quota.Max),
				map[string]any{"max": quota.Max, "newbie": quota.Newbie})
		}
		if !in.Own && (quota.AddsToday >= yr.AddsDay || quota.Adds >= yr.AddsMax) {
			return ErrD(http.StatusConflict, "YP_ADDS_LIMIT", "you have recommended enough shops for now",
				map[string]any{"day": yr.AddsDay, "max": yr.AddsMax})
		}
		if quota.NeedNotes {
			if !in.NotesOK {
				return Err(http.StatusUnprocessableEntity, "YP_NOTES", "read the notes first")
			}
			if _, err := tx.Exec(ctx, `UPDATE community_profiles SET yp_ok_at=now() WHERE customer_id=$1`, customerID); err != nil {
				return err
			}
		}
		phones, err := a.ypNumbers(ctx, tx, yr, customerID, 0, in.Phones, where.country, in.Kind, in.Own, nil)
		if err != nil {
			return err
		}
		msgs, err := ypMessengersOf(in.Messengers, where.country)
		if err != nil {
			return err
		}
		at := &where.at
		if in.PlaceMode != "shop" {
			at = nil
		}
		same, err := ypSame(ctx, tx, customerID, in.Name, phoneKeys(phones), at, 0)
		if err != nil {
			return err
		}
		if len(same) > 0 && !in.NotSame {
			return errYpSame(same)
		}
		// one deleted and listed again: the platform looks at it first (HY55)
		relisted := slices.ContainsFunc(same, func(s YpSame) bool { return s.Deleted })
		// to the feed too: a post of the day, in a city customers see (HY26);
		// a strict city's waits for the platform (held), the entry out meanwhile
		feed := ""
		if in.ToFeed {
			strict, err := a.ypFeedOK(ctx, tx, rules, w, customerID, where.plazaID)
			if err != nil {
				return err
			}
			feed = "in"
			if strict {
				feed = "held"
			}
		}
		if held == "" && (quota.Newbie || relisted || w.level(rules) == "limited") {
			held = "prereview"
		}
		media, _, err := readPhotos(ctx, tx, customerID, in.Photos)
		if err != nil {
			return err
		}
		code, err := newYpCode(ctx, tx)
		if err != nil {
			return err
		}
		photos, _ := json.Marshal(media)
		phonesJSON, _ := json.Marshal(phones)
		msgJSON, _ := json.Marshal(msgs)
		hours, _ := json.Marshal(in.Hours)
		shown := in.PhonesShown == nil || *in.PhonesShown
		var keeper, adder any
		if in.Own {
			keeper = customerID
		} else {
			adder = customerID
		}
		var visit any
		if in.PlaceMode == "visit" && in.VisitKm > 0 {
			visit = in.VisitKm
		}
		tz := TimezoneOf(where.country, where.at[0], where.at[1])
		if err := tx.QueryRow(ctx, `INSERT INTO yp_entries (code, kind, customer_id, added_by, category_id, extra_cats, name, tagline, intro,
				photos, phones, phone_keys, phones_shown, messengers, website, place_mode, address, lat, lng, visit_km, area, plaza_id,
				country_code, tz, hours, rest_until, langs, price_note)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,nullif($26,'')::date,$27,$28)
			RETURNING id`,
			code, in.Kind, keeper, adder, cat.ID, extra, in.Name, in.Tagline, in.Intro,
			photos, phonesJSON, phoneKeys(phones), shown, msgJSON, in.Website, in.PlaceMode, in.Address, where.at[0], where.at[1], visit,
			where.area, where.plazaID, where.country, tz, hours, in.RestUntil, in.Langs, in.PriceNote).Scan(&out.ID); err != nil {
			return err
		}
		out.Code = code
		status := "published"
		switch {
		case held != "":
			status = "pending"
		case a.aiReviewOn(rules):
			status = "checking"
		}
		// its post: where it is (one who goes to people only near), in the feed when they said
		pt := where.at
		if in.PlaceMode != "shop" {
			pt[0], pt[1] = a.blurPoint(fmt.Sprintf("yp:%d", out.ID), pt[0], pt[1])
		}
		out.Feed = feed
		media2, _ := json.Marshal(media)
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, customer_id, body, lang, media, status, held, plaza_id, plaza, topic,
				tag_items, same_key, lat, lng, area, cards, yp_id)
			VALUES ('customer',$1,$2,$3,$4,$5,$6,nullif($7,0),$13,'yp','[]','',$8,$9,left($10, 80),$11,$12) RETURNING id`,
			customerID, ypPostBody(in.Name, in.Tagline, in.PriceNote, in.Intro), in.Lang, media2, status, held != "", where.plazaID,
			pt[0], pt[1], where.area, cardsBody([]CardRef{{K: "yp", ID: out.ID, N: code}}), out.ID, feed).Scan(&out.PostID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET post_id=$2 WHERE id=$1`, out.ID, out.PostID); err != nil {
			return err
		}
		if err := a.afterCustomerPost(ctx, tx, rules, out.PostID, customerID, status, held, chk); err != nil {
			return err
		}
		if feed == "held" {
			if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: out.PostID, CustomerID: customerID, Source: "plaza", Priority: 2}); err != nil {
				return err
			}
		}
		out.Status = "live"
		if status == "pending" {
			out.Status = "review"
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, a.ypTried(ctx, customerID, err)
	}
	return out, nil
}

// ypRow is an entry as its own functions read it.
type ypRow struct {
	ID          int64
	Code        string
	Kind        string
	CustomerID  int64
	BranchID    int64
	BrandID     int64
	AddedBy     int64
	ByAdmin     int64
	Auto        bool
	ClaimedAt   *time.Time
	CategoryID  int64
	ExtraCats   []int64
	Name        string
	Tagline     string
	Intro       string
	Photos      []PostMedia
	Phones      []ypPhone
	PhonesShown bool
	Messengers  map[string]string
	Website     string
	PlaceMode   string
	Address     string
	Lat, Lng    float64
	VisitKm     *int
	Area        string
	PlazaID     int64
	Country     string
	TZ          string
	Hours       YpHours
	RestUntil   *time.Time
	Langs       []string
	PriceNote   string
	Status      string
	FoldWhy     string
	Verified    bool
	ConfirmedAt time.Time
	PostID      int64
	Reveals     int
	Views       int
	ChangedAt   *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// a store's (HY45): its logo and cover, its brand's page, paused,
	// only hiring, only listing homes; one made one with another (HY41)
	Logo        string
	Cover       string
	StoreSlug   string
	StorePaused bool
	StoreHire   bool
	StoreHomes  bool
	MergedInto  int64
	// the yellow bar and why (HY33), last asked whether it is still there
	// (HY35), its numbers hidden for a complaint (HY34)
	FlagUntil  *time.Time
	FlagReason string
	AskedAt    *time.Time
	HeldAt     *time.Time
	// its post: its state, its recommendations and comments; in the
	// plaza's feed ('' never sent, in, held, out: HY26) and the customer
	// whose post it is (0 a store's or the platform's)
	PostStatus string
	Likes      int
	Comments   int
	PostPlaza  string
	PostBy     int64
	// OpsSrc: put in by the platform's key, where it is from (YY63)
	OpsSrc *OpsSrc
}

const ypCols = `e.id, e.code, e.kind, coalesce(e.customer_id, 0), coalesce(e.branch_id, 0), coalesce(e.brand_id, 0), coalesce(e.added_by, 0),
	coalesce(e.by_admin, 0), e.auto, e.claimed_at, e.category_id, e.extra_cats, e.name, e.tagline, e.intro, e.photos, e.phones, e.phones_shown,
	e.messengers, e.website, e.place_mode, e.address, e.lat, e.lng, e.visit_km, e.area, coalesce(e.plaza_id, 0), e.country_code, e.tz, e.hours,
	e.rest_until, e.langs, e.price_note, e.status, e.fold_why, e.verified, e.confirmed_at, coalesce(e.post_id, 0), e.reveals, e.views,
	e.changed_at, e.created_at, e.updated_at, e.logo, e.cover, e.store_slug, e.store_paused, e.store_hire, e.store_homes, coalesce(e.merged_into, 0),
	e.flag_until, e.flag_reason, e.asked_at, e.held_at, coalesce(p.status, 'deleted'), ` + ypLikesSQL + `, coalesce(p.comments, 0),
	coalesce(p.plaza, ''), coalesce(p.customer_id, 0), e.ops_src`

const ypFrom = ` FROM yp_entries e LEFT JOIN posts p ON p.id = e.post_id`

func scanYp(r pgx.CollectableRow) (*ypRow, error) { return scanYpWith(r) }

// scanYpWith reads ypCols and, after them, more.
func scanYpWith(r pgx.CollectableRow, more ...any) (*ypRow, error) {
	e := &ypRow{}
	var photos, phones, msgs, hours, opsSrc []byte
	if err := r.Scan(append([]any{&e.ID, &e.Code, &e.Kind, &e.CustomerID, &e.BranchID, &e.BrandID, &e.AddedBy, &e.ByAdmin, &e.Auto, &e.ClaimedAt,
		&e.CategoryID, &e.ExtraCats, &e.Name, &e.Tagline, &e.Intro, &photos, &phones, &e.PhonesShown, &msgs, &e.Website, &e.PlaceMode,
		&e.Address, &e.Lat, &e.Lng, &e.VisitKm, &e.Area, &e.PlazaID, &e.Country, &e.TZ, &hours, &e.RestUntil, &e.Langs, &e.PriceNote,
		&e.Status, &e.FoldWhy, &e.Verified, &e.ConfirmedAt, &e.PostID, &e.Reveals, &e.Views, &e.ChangedAt, &e.CreatedAt, &e.UpdatedAt,
		&e.Logo, &e.Cover, &e.StoreSlug, &e.StorePaused, &e.StoreHire, &e.StoreHomes, &e.MergedInto,
		&e.FlagUntil, &e.FlagReason, &e.AskedAt, &e.HeldAt, &e.PostStatus, &e.Likes, &e.Comments,
		&e.PostPlaza, &e.PostBy, &opsSrc}, more...)...); err != nil {
		return nil, err
	}
	if len(opsSrc) > 0 {
		e.OpsSrc = &OpsSrc{}
		_ = json.Unmarshal(opsSrc, e.OpsSrc)
	}
	_ = json.Unmarshal(photos, &e.Photos)
	_ = json.Unmarshal(phones, &e.Phones)
	_ = json.Unmarshal(msgs, &e.Messengers)
	_ = json.Unmarshal(hours, &e.Hours)
	if e.Photos == nil {
		e.Photos = []PostMedia{}
	}
	if e.Messengers == nil {
		e.Messengers = map[string]string{}
	}
	return e, nil
}

func loadYp(ctx context.Context, q Querier, where string, arg any, lock bool) (*ypRow, error) {
	sql := `SELECT ` + ypCols + ypFrom + ` WHERE ` + where
	if lock {
		sql += ` FOR UPDATE OF e`
	}
	rows, err := q.Query(ctx, sql, arg)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanYp)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errYpNotFound
	}
	return list[0], nil
}

// keeps says the customer keeps the entry, or listed it for someone else
// while it is not claimed (they may change it then, HY42).
func (e *ypRow) keeps(customerID int64) bool {
	if customerID == 0 {
		return false
	}
	return e.CustomerID == customerID || e.CustomerID == 0 && e.BranchID == 0 && e.ByAdmin == 0 && e.AddedBy == customerID
}

// own: the entry is kept by the one it is of (登我自己的, claimed, a store's).
func (e *ypRow) own() bool {
	return e.CustomerID != 0 && e.AddedBy == 0 || e.ClaimedAt != nil || e.BranchID != 0 || e.ByAdmin != 0
}

// myYp is an entry the customer keeps, locked for a change.
func myYp(ctx context.Context, tx pgx.Tx, customerID int64, code string) (*ypRow, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	e, err := loadYp(ctx, tx, `e.code = $1`, code, true)
	if err != nil {
		return nil, err
	}
	if !e.keeps(customerID) || e.Status == "deleted" {
		return nil, errYpNotFound
	}
	return e, nil
}

// EditYp changes an entry (HY27): checked again as a new one is; a big
// change of the name of one many recommended, and a change of its name,
// numbers or website early on, is looked at first. One folded or taken down
// stays so. Changing it never moves it up (HY38).
func (a *App) EditYp(ctx context.Context, customerID int64, code string, in YpIn) (*SavedYp, error) {
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &SavedYp{Code: code}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := myYp(ctx, tx, customerID, code)
		if err != nil {
			return err
		}
		// what it is stays: its kind, and whose
		in.Kind, in.Own = e.Kind, e.own()
		if err := in.clean(); err != nil {
			return err
		}
		if in.At == nil {
			// not said: where it was, not where they are now (review bea0966
			// B52a-16: a word changed moved it to the city of their new address)
			in.At = &LatLng{e.Lat, e.Lng}
		}
		in.was, in.looked = e.Name, e.ClaimedAt != nil && e.Verified
		cat, extra, err := ypCats(ctx, tx, &in)
		if err != nil {
			return err
		}
		chk, held, err := a.ypChecks(ctx, yr, &in, cat)
		if err != nil {
			return err
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, "yp", 0)
		if err != nil {
			return err
		}
		if w.muted != nil {
			return errMuted(*w.muted)
		}
		var blocked *time.Time
		if err := tx.QueryRow(ctx, `SELECT yp_blocked_until FROM community_profiles WHERE customer_id=$1`, customerID).Scan(&blocked); err != nil {
			return err
		}
		if blocked != nil && blocked.After(time.Now()) {
			return errYpBlocked(blocked)
		}
		where, err := a.ypPlace(ctx, tx, rules, customerID, &in)
		if err != nil {
			return err
		}
		phones, err := a.ypNumbers(ctx, tx, yr, customerID, e.ID, in.Phones, where.country, e.Kind, in.Own, e.Phones)
		if err != nil {
			return err
		}
		msgs, err := ypMessengersOf(in.Messengers, where.country)
		if err != nil {
			return err
		}
		numbersMoved := !slices.Equal(phoneKeys(phones), phoneKeys(e.Phones))
		nameMoved := in.Name != e.Name
		if (nameMoved || numbersMoved) && !in.NotSame {
			at := &where.at
			if in.PlaceMode != "shop" {
				at = nil
			}
			same, err := ypSame(ctx, tx, customerID, in.Name, phoneKeys(phones), at, e.ID)
			if err != nil {
				return err
			}
			if len(same) > 0 {
				return errYpSame(same)
			}
		}
		if held == "" && nameMoved && e.Likes >= yr.HeldRecs {
			var alike float64
			if err := tx.QueryRow(ctx, `SELECT similarity(lower($1), lower($2))`, in.Name, e.Name).Scan(&alike); err != nil {
				return err
			}
			if alike < ypNameKept {
				held = "renamed"
			}
		}
		early := e.CreatedAt
		if e.ClaimedAt != nil {
			early = *e.ClaimedAt
		}
		siteMoved := in.Website != "" && in.Website != e.Website
		if held == "" && (nameMoved || numbersMoved || siteMoved) && time.Since(early) < ypEarlyDays*24*time.Hour {
			held = "early"
		}
		if held == "" && e.PostStatus == "pending" {
			held = "prereview"
		}
		// folded after reports, or taken down, it stays so (as a post does): a
		// word changed put it back among those waiting, as if it were new
		// (review bea0966 B52a-9); its way back is the appeal (HY53)
		stays := ""
		if st := e.state(); st == "removed" || e.PostStatus == "folded" {
			held, stays = "", st
		}
		// the pictures it has are the one's who listed it, when it was claimed
		// (review bea0966 B52a-11)
		media, err := readPhotosOr(ctx, tx, customerID, in.Photos, e.Photos)
		if err != nil {
			return err
		}
		photos, _ := json.Marshal(media)
		phonesJSON, _ := json.Marshal(phones)
		msgJSON, _ := json.Marshal(msgs)
		hours, _ := json.Marshal(in.Hours)
		// not said: as it was, never shown for that (review bea0966 B52a-10)
		shown := e.PhonesShown
		if in.PhonesShown != nil {
			shown = *in.PhonesShown
		}
		var visit any
		if in.PlaceMode == "visit" && in.VisitKm > 0 {
			visit = in.VisitKm
		}
		tz := TimezoneOf(where.country, where.at[0], where.at[1])
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET category_id=$2, extra_cats=$3, name=$4, tagline=$5, intro=$6, photos=$7, phones=$8,
				phone_keys=$9, phones_shown=$10, messengers=$11, website=$12, place_mode=$13, address=$14, lat=$15, lng=$16, visit_km=$17,
				area=$18, plaza_id=$19, country_code=$20, tz=$21, hours=$22, rest_until=nullif($23,'')::date, langs=$24, price_note=$25,
				changed_at = CASE WHEN $26 THEN now() ELSE changed_at END, updated_at=now()
			WHERE id=$1`,
			e.ID, cat.ID, extra, in.Name, in.Tagline, in.Intro, photos, phonesJSON, phoneKeys(phones), shown, msgJSON, in.Website, in.PlaceMode,
			in.Address, where.at[0], where.at[1], visit, where.area, where.plazaID, where.country, tz, hours, in.RestUntil, in.Langs, in.PriceNote,
			nameMoved || numbersMoved); err != nil {
			return err
		}
		out.ID, out.PostID, out.Status = e.ID, e.PostID, "live"
		if e.PostID == 0 {
			// taken down so long ago that its post is no longer kept
			out.Status = stays
			return nil
		}
		next := "published"
		switch {
		case stays != "":
			next = e.PostStatus
		case held != "":
			next = "pending"
		case a.aiReviewOn(rules):
			next = "checking"
		}
		pt := where.at
		if in.PlaceMode != "shop" {
			pt[0], pt[1] = a.blurPoint(fmt.Sprintf("yp:%d", e.ID), pt[0], pt[1])
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, media=$3, status=$4, held=$5, plaza_id=nullif($6,0), lat=$7, lng=$8, area=left($9, 80),
				tr='{}', edited_at=now(), lang = CASE WHEN $10 = '' THEN lang ELSE $10 END WHERE id=$1`,
			e.PostID, ypPostBody(in.Name, in.Tagline, in.PriceNote, in.Intro), photos, next, held != "", where.plazaID, pt[0], pt[1],
			where.area, in.Lang); err != nil {
			return err
		}
		if stays != "" {
			out.Status = stays
			return nil
		}
		if next == "pending" {
			out.Status = "review"
		}
		return a.afterCustomerPost(ctx, tx, rules, e.PostID, customerID, next, held, chk)
	})
	if err != nil {
		return nil, a.ypTried(ctx, customerID, err)
	}
	return out, nil
}

// PauseYp takes an entry off the list for a while (暂停), or puts it back.
func (a *App) PauseYp(ctx context.Context, customerID int64, code string, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := myYp(ctx, tx, customerID, code)
		if err != nil {
			return err
		}
		switch {
		case on && e.Status == "live":
			_, err = tx.Exec(ctx, `UPDATE yp_entries SET status='paused', updated_at=now() WHERE id=$1`, e.ID)
		case !on && e.Status == "paused":
			_, err = tx.Exec(ctx, `UPDATE yp_entries SET status='live', updated_at=now() WHERE id=$1`, e.ID)
		case !on && e.Status == "folded" && (e.FoldWhy == "stale" || e.FoldWhy == "flags" || e.FoldWhy == "unkept"):
			// folded for want of an answer: back once its keeper says it is still
			// there (HY36), as 还在营业 does: a code again where that takes one, its
			// yellow bar down (it folded it again ten minutes later; review
			// bea0966 B52b-5)
			err = ypStillThere(ctx, tx, customerID, e)
		}
		return err
	})
}

// DeleteYp takes an entry down for good, its post with it.
func (a *App) DeleteYp(ctx context.Context, customerID int64, code string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := myYp(ctx, tx, customerID, code)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET status='deleted', fold_why='', updated_at=now() WHERE id=$1`, e.ID); err != nil {
			return err
		}
		if e.PostID == 0 {
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE posts SET status='deleted', gone_at=now() WHERE id=$1 AND status NOT IN ('deleted', 'removed')`, e.PostID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return a.contentGone(ctx, tx, "post", e.PostID, "登记人已删除")
	})
}

// ---- the numbers checked by our code (HY21) ----

// YpPhoneCode texts a code to a number the customer puts on an entry: a
// mobile number; CodesDay a day for the number, beside the limits of every
// code. One stopped in the directory (HY53) has none to list.
func (a *App) YpPhoneCode(ctx context.Context, customerID int64, raw, country, ip string) (string, error) {
	n, err := phoneOf(raw, strings.ToUpper(strings.TrimSpace(country)), phone.SMS)
	if err != nil {
		return "", err
	}
	var until *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT yp_blocked_until FROM community_profiles WHERE customer_id=$1)`, customerID).Scan(&until); err != nil {
		return "", err
	}
	if until != nil && until.After(time.Now()) {
		return "", errYpBlocked(until)
	}
	return a.ypSendCode(ctx, customerID, n, ip)
}

// YpPhoneCheck takes the code texted to a number: it is checked for the
// customer's entries for a day (HY21).
func (a *App) YpPhoneCheck(ctx context.Context, customerID int64, raw, country, code string) (string, error) {
	n, err := phoneOf(raw, strings.ToUpper(strings.TrimSpace(country)), phone.SMS)
	if err != nil {
		return "", err
	}
	var result error
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		ok, err := a.useCode(ctx, tx, n, code, CodeYpPhone)
		if err != nil || !ok {
			result = errBadCode
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO yp_phone_checks (customer_id, phone) VALUES ($1, $2)
			ON CONFLICT (customer_id, phone) DO UPDATE SET checked_at = now()`, customerID, n)
		return err
	})
	if err != nil {
		return "", err
	}
	if result != nil {
		return "", result
	}
	return n, nil
}

// ---- its talk (HY31) ----

// FoldYpComment folds a comment under an entry its keeper keeps, or shows
// it again: a keeper never takes one down (as a store under its posts).
func (a *App) FoldYpComment(ctx context.Context, customerID, commentID int64, on bool) error {
	tag, err := a.DB.Exec(ctx, `UPDATE post_comments c SET store_folded_at = CASE WHEN $3 THEN coalesce(c.store_folded_at, now()) END
		FROM posts p JOIN yp_entries e ON e.id = p.yp_id
		WHERE c.id=$1 AND p.id = c.post_id AND (e.customer_id = $2 OR e.customer_id IS NULL AND e.branch_id IS NULL AND e.added_by = $2)
			AND c.customer_id IS DISTINCT FROM $2 AND c.status IN ('published', 'folded')`, commentID, customerID, on)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
	}
	return nil
}
