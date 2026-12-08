package app

import (
	"context"
	"strings"
	"unicode"

	"github.com/brianabc121/waimai/internal/addrtext"
	"golang.org/x/text/unicode/norm"
)

// The pasted message read for a customer and for the order desk
// (docs/ADDRESS_PASTE_DESIGN.md step 6, sections 5 and 7): what the rules
// found (address_parse.go), with the places of the address book it may be.
// No Google: the page asks Google only when the person goes on to search.

// PasteAsk is what the page sends: the text, the store (a customer's page:
// its slug, else where the map is and the country the page dials in), and
// the parts the person said the kind of.
type PasteAsk struct {
	Text    string       `json:"text"`
	Slug    string       `json:"slug"`
	Lat     *float64     `json:"lat"`
	Lng     *float64     `json:"lng"`
	Country string       `json:"country"`
	Kinds   []PasteForce `json:"kinds"`
	// the order desk
	BrandID int64 `json:"brand_id"`
	// the second batch (address_parse_model.go): the paste's number from the
	// first reading, the parts the model said the kind of then, and Model to
	// ask the model now (the first reading said More)
	ParseID int64        `json:"parse_id"`
	Said    []PasteForce `json:"said"`
	Model   bool         `json:"model"`
}

// pastePlaces: how many places of the book are offered
const pastePlaces = 5

func (ask *PasteAsk) clean() error {
	if strings.TrimSpace(ask.Text) == "" {
		return ErrValidation("paste the message first")
	}
	// only the first pasteMax letters are read; a page never sends more than a few
	if len(ask.Text) > 16*pasteMax {
		ask.Text = string([]rune(ask.Text[:16*pasteMax])[:pasteMax+1])
	}
	if len(ask.Kinds) > 40 {
		ask.Kinds = ask.Kinds[:40]
	}
	ask.Country = strings.ToUpper(strings.TrimSpace(ask.Country))
	if _, ok := dialCodes[ask.Country]; !ok {
		ask.Country = ""
	}
	return nil
}

// ParsePaste reads a message a customer pasted on the new-address page.
// Their own addresses are offered first (标“你存过”, Q5), then the book's
// public places near the store or the map.
func (a *App) ParsePaste(ctx context.Context, customerID int64, ask PasteAsk) (*PasteResult, error) {
	if err := ask.clean(); err != nil {
		return nil, err
	}
	in := pasteIn{Text: ask.Text, Country: ask.Country, Force: ask.Kinds}
	var near *LatLng
	if ask.Lat != nil && ask.Lng != nil && validLatLng(LatLng{*ask.Lat, *ask.Lng}) {
		near = &LatLng{*ask.Lat, *ask.Lng}
	}
	slug, branchID := "", int64(0)
	if ask.Slug != "" {
		b, err := branchBySlug(ctx, a.DB, ask.Slug)
		if err != nil {
			return nil, err
		}
		slug, branchID = b.Slug, b.ID
		in.Country, in.Places = b.CountryCode, []string{b.City, b.Province, b.District}
		if b.Lat != nil && b.Lng != nil {
			near = &LatLng{*b.Lat, *b.Lng}
		}
	}
	in.Near = near
	mine, err := a.ListAddresses(ctx, customerID, "")
	if err != nil {
		return nil, err
	}
	for _, m := range mine {
		if m.ContactName != "" {
			in.Known = append(in.Known, m.ContactName)
		}
	}
	who := pasteWho{Source: "customer", CustomerID: customerID, BranchID: branchID}
	r, run, err := a.readPaste(ctx, who, ask, in)
	if err != nil {
		return nil, err
	}
	a.pastePoint(ctx, r)
	if err := a.customerPlaces(ctx, r, mine, slug, near); err != nil {
		return nil, err
	}
	a.notePaste(ctx, run, r)
	return r, nil
}

// customerPlaces offers the places of the address pasted: the customer's
// own first (Q5), then the book's public ones near the store or the map.
func (a *App) customerPlaces(ctx context.Context, r *PasteResult, mine []Address, slug string, near *LatLng) error {
	addr := fv0(r.Fields.Address)
	if addr == "" {
		return nil
	}
	unit := fv0(r.Fields.Unit)
	// the places of their own addresses are not offered again as the book's
	seen := map[string]bool{}
	for _, m := range mine {
		if len(r.Places) < 2 && sameAddress(addr, unit, m.PlaceName, m.PlaceAddress, m.Unit) && m.Lat != nil {
			if k := letters(m.PlaceName); k != "" {
				seen[k] = true
			}
			lat, lng := *m.Lat, *m.Lng
			line := m.PlaceName
			if line == "" {
				line = m.PlaceAddress
			}
			r.Places = append(r.Places, AddressHint{Line: line, Unit: m.Unit, Note: m.Note, Lat: &lat, Lng: &lng, PlaceName: m.PlaceName,
				PlaceID: m.PlaceID, Kind: "mine", Mine: true, AddressID: m.ID, Best: len(r.Places) == 0})
		}
	}
	book, err := a.publicAddresses(ctx, bookQuery(addr), slug, near)
	if err != nil {
		return err
	}
	for _, h := range book {
		if len(r.Places) >= pastePlaces {
			break
		}
		if seen[letters(h.PlaceName)] {
			continue
		}
		h.Best = len(r.Places) == 0 && sameAddress(addr, "", h.PlaceName, h.Line, "")
		r.Places = append(r.Places, h)
	}
	return nil
}

// DeskParsePaste reads what staff pasted into the order desk's address box.
// The number may be a member of the brand: their name is the member's, and
// an address of theirs the same as the one pasted is chosen with its pin
// (Q6).
func (a *App) DeskParsePaste(ctx context.Context, branchID, userID int64, ask PasteAsk) (*PasteResult, error) {
	if err := ask.clean(); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	brandID, err := memberBrand(ctx, a.DB, branchID, ask.BrandID)
	if err != nil {
		return nil, err
	}
	in := pasteIn{Text: ask.Text, Country: b.CountryCode, Places: []string{b.City, b.Province, b.District}, Force: ask.Kinds}
	if b.Lat != nil && b.Lng != nil {
		in.Near = &LatLng{*b.Lat, *b.Lng}
	}
	r, run, err := a.readPaste(ctx, pasteWho{Source: "desk", BranchID: branchID, UserID: userID}, ask, in)
	if err != nil {
		return nil, err
	}
	if err := a.deskPlaces(ctx, r, branchID, brandID); err != nil {
		return nil, err
	}
	a.notePaste(ctx, run, r)
	return r, nil
}

// deskPlaces: the member the number is, and the places of the address
// pasted: the member's own that is the one pasted first and chosen (Q6),
// then the store's book.
func (a *App) deskPlaces(ctx context.Context, r *PasteResult, branchID, brandID int64) error {
	phone := fv0(r.Fields.Phone)
	var m *Member
	var err error
	if strings.HasPrefix(phone, "+") {
		if m, err = a.memberByPhone(ctx, brandID, phone); err != nil {
			return err
		}
		// the member's name is theirs; a name pasted with the number again is the same one
		if m != nil && m.Name != "" && (r.Fields.Name == nil || r.Fields.Name.By != "you") {
			n, title := splitTitle(m.Name)
			f := &PasteField{V: n, Title: title, At: [][2]int{}, Sure: true, By: "member"}
			if r.Fields.Name != nil {
				f.At = r.Fields.Name.At
			}
			r.Fields.Name = f
		}
		if m != nil {
			r.Member = &PasteMember{No: m.No, Name: m.Name}
		}
	}
	a.pastePoint(ctx, r)
	addr := fv0(r.Fields.Address)
	if addr == "" {
		return nil
	}
	unit := fv0(r.Fields.Unit)
	var hints []AddressHint
	// the number's own address that is the one pasted, first and chosen
	if phone != "" {
		own, err := a.deskAddresses(ctx, branchID, brandID, "", phone)
		if err != nil {
			return err
		}
		for _, h := range own {
			if h.Kind == "mine" && h.Lat != nil && sameAddress(addr, unit, h.PlaceName, h.Line, h.Unit) {
				h.Best = true
				hints = append(hints, h)
				if r.Member != nil {
					r.Member.Saved = true
				}
				break
			}
		}
	}
	more, err := a.deskAddresses(ctx, branchID, brandID, bookQuery(addr), phone)
	if err != nil {
		return err
	}
	for _, h := range more {
		if len(hints) >= pastePlaces {
			break
		}
		if len(hints) > 0 && h.Line == hints[0].Line && h.Unit == hints[0].Unit {
			continue
		}
		if len(hints) == 0 {
			h.Best = h.Lat != nil && sameAddress(addr, unit, h.PlaceName, h.Line, h.Unit)
		}
		hints = append(hints, h)
	}
	r.Places = append(r.Places, hints...)
	return nil
}

// pastePoint opens a short map link pasted (ExpandMapLink), for its point.
func (a *App) pastePoint(ctx context.Context, r *PasteResult) {
	pt := r.Fields.Point
	if pt == nil || pt.Short == "" {
		return
	}
	u, err := a.ExpandMapLink(ctx, pt.Short)
	if err != nil {
		pt.Failed = true
		return
	}
	g := ReadMapURL(u)
	if g == nil || g.At == nil {
		pt.Failed = g == nil
		if g != nil {
			pt.Name = g.Name
		}
		return
	}
	lat, lng := g.At[0], g.At[1]
	pt.Lat, pt.Lng, pt.Name = &lat, &lng, g.Name
}

func (a *App) memberByPhone(ctx context.Context, brandID int64, phone string) (*Member, error) {
	dial, local := splitDial(phone)
	if dial == "" || len(local) < 6 {
		return nil, nil
	}
	m, err := scanMember(a.DB.QueryRow(ctx, `SELECT `+memberCols+` FROM store_members
		WHERE brand_id=$1 AND `+liveMember+` AND regexp_replace(phone, '[^0-9]', '', 'g') LIKE '%' || $2
		ORDER BY updated_at DESC LIMIT 1`, brandID, local))
	// a number that is no member's (scanMember says ErrNotFound)
	if isNoRows(err) || err == ErrNotFound {
		return nil, nil
	}
	return m, err
}

func fv0(f *PasteField) string {
	if f == nil {
		return ""
	}
	return f.V
}

// bookQuery: the address as the book is searched for it (at most 100 letters)
func bookQuery(addr string) string {
	if r := []rune(addr); len(r) > 100 {
		return string(r[:100])
	}
	return addr
}

// letters: the letters and digits of s, in small letters ("５" is 5), to
// compare two ways of writing one address
func letters(s string) string {
	var b strings.Builder
	for _, c := range norm.NFKC.String(strings.ToLower(s)) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsMark(c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// sameAddress: the address pasted (and its unit) is a saved one: its place's
// name or its street is in what was pasted, or what was pasted is in them,
// in the same building, and the unit is the same where both have one.
func sameAddress(addr, unit, name, street, savedUnit string) bool {
	a := letters(addr)
	if a == "" {
		return false
	}
	ok := false
	for _, s := range []string{letters(name), letters(street)} {
		if len([]rune(s)) >= 4 && (strings.Contains(a, s) || strings.Contains(s, a)) {
			ok = true
		}
	}
	if !ok {
		return false
	}
	bp, bs := addrtext.BuildingIn(addr), addrtext.BuildingIn(name+" "+street)
	if bp != nil && bs != nil && addrtext.BuildingKey(bp.S) != addrtext.BuildingKey(bs.S) {
		return false
	}
	if u, s := letters(unit), letters(savedUnit); u != "" && s != "" && u != s {
		return false
	}
	return true
}
