package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The stores' homes (docs/HOMES_DESIGN.md §11, FY51–FY58): a real estate
// agent that opened a store only to list homes (service_modes ['homes'],
// FY55), a developer, a building's manager, or any store with a home to
// let (a restaurant's rooms for its staff, a shop handed over). A store
// lists in the name of one of its brands, each home with the member of
// staff who handles it, whose name and license show on it; homes not built
// yet (期房, with their license to sell), shops, offices and warehouses are
// the stores' only. People ask in the home's conversation (deal_threads
// kind house, branch_id the store's side), and the store answers in its
// back office. Still no money (§17.7).

// houseStore is a store as listing homes sees it.
type houseStore struct {
	ID        int64
	Name      string
	Country   string
	CreatedAt time.Time
	// Standing: not deleted, its merchant neither deleted nor suspended
	Standing  bool
	OffUntil  *time.Time
	HomesOnly bool
	// listed: homes it put out before (its first ones wait, FY31)
	listed int
	// the brand and the member of staff of the home being written
	brand   *Brand
	agentID int64
}

func (s *houseStore) off() bool { return s.OffUntil != nil && s.OffUntil.After(time.Now()) }

func loadHouseStore(ctx context.Context, q Querier, branchID int64) (*houseStore, error) {
	s := &houseStore{ID: branchID}
	err := q.QueryRow(ctx, `SELECT b.name, coalesce(upper(b.country_code), ''), b.created_at, b.house_off_until,
			(b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active'), 'homes' = ANY (b.service_modes),
			(SELECT count(*) FROM house_listings h WHERE h.branch_id = b.id AND h.published_at IS NOT NULL)
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`, branchID).
		Scan(&s.Name, &s.Country, &s.CreatedAt, &s.OffUntil, &s.Standing, &s.HomesOnly, &s.listed)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return s, err
}

var (
	errHouseStoreStanding = Err(http.StatusForbidden, "STORE_SUSPENDED", "the store is suspended: it lists no homes")
	errHouseStoreCountry  = Err(http.StatusUnprocessableEntity, "HOUSE_STORE_COUNTRY", "a store lists homes in its own country")
	errHouseAgent         = Err(http.StatusUnprocessableEntity, "HOUSE_AGENT", "the one who handles it works at the store")
)

func errHouseStoreOff(until time.Time) *Error {
	e := Err(http.StatusForbidden, "HOUSE_STORE_OFF", "the platform stopped this store listing homes")
	if until.Year() < 9000 {
		e.Details = map[string]any{"until": until}
	} else {
		e.Details = map[string]any{"forever": true}
	}
	return e
}

// houseStoreCountsSQL: a store's homes up (or waiting, or folded), and listed today.
const houseStoreCountsSQL = `SELECT count(*) FILTER (WHERE status IN ('pending', 'published', 'folded') AND phase IN ('open', 'talking')),
	count(*) FILTER (WHERE created_at > now() - interval '1 day') FROM house_listings WHERE branch_id=$1`

// houseStoreOK is the store standing and the platform letting it list now.
func houseStoreOK(st *houseStore) error {
	switch {
	case !st.Standing:
		return errHouseStoreStanding
	case st.off():
		return errHouseStoreOff(*st.OffUntil)
	}
	return nil
}

// mayStoreListHouse checks a store may list (or change) a home now: it
// stands, the platform did not stop it, the country is open and its own,
// the brand is one of its, who handles the home works there, the numbers
// the country asks for are there (FY56, FY58), and the counts.
func (a *App) mayStoreListHouse(ctx context.Context, tx pgx.Tx, r HouseRules, cr CommunityRules, by houseBy, in *HouseIn, isNew bool) (*houseStore, *plazaInfo, *HouseCountry, error) {
	if cr.Paused {
		return nil, nil, nil, errCommunityPaused
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house_store:' || $1::bigint::text))`, by.BranchID); err != nil {
		return nil, nil, nil, err
	}
	st, err := loadHouseStore(ctx, tx, by.BranchID)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := houseStoreOK(st); err != nil {
		return nil, nil, nil, err
	}
	place, err := a.housePlace(ctx, tx, LatLng{in.Lat, in.Lng})
	if err != nil {
		return nil, nil, nil, err
	}
	c, err := houseCountry(ctx, tx, place.Country)
	if err != nil {
		return nil, nil, nil, err
	}
	switch {
	case c.Mode == "off":
		return nil, nil, nil, errHouseOff
	case c.Mode == "view":
		return nil, nil, nil, errHouseView
	case st.Country != "" && place.Country != st.Country:
		return nil, nil, nil, errHouseStoreCountry
	case place.State() == "readonly":
		return nil, nil, nil, errPlazaReadonly(place.Name)
	}
	br, err := loadBrand(ctx, tx, by.BranchID, in.BrandID)
	if err == ErrNotFound || err == nil && br.Status != "active" {
		return nil, nil, nil, Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
	}
	if err != nil {
		return nil, nil, nil, err
	}
	st.brand = br
	if in.AgentID == 0 {
		in.AgentID = by.UserID
	}
	ok, err := houseStaffOf(ctx, tx, by.BranchID, in.AgentID)
	if err != nil {
		return nil, nil, nil, err
	}
	if !ok {
		return nil, nil, nil, errHouseAgent
	}
	st.agentID = in.AgentID
	// an agent's numbers, where the country asks for them (FY56)
	if c.AgentNoRequired && in.Role == "agent" {
		var store, own bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_licenses WHERE brand_id=$1), EXISTS (SELECT 1 FROM house_licenses WHERE user_id=$2)`,
			br.ID, in.AgentID).Scan(&store, &own); err != nil {
			return nil, nil, nil, err
		}
		if !store {
			return nil, nil, nil, ErrD(http.StatusUnprocessableEntity, "HOUSE_AGENT_NO", "put the store's license number first",
				map[string]any{"name": c.AgentNoName, "brand_id": br.ID})
		}
		if !own && c.StaffNoName != "" {
			return nil, nil, nil, ErrD(http.StatusUnprocessableEntity, "HOUSE_STAFF_NO", "put the license number of who handles it first",
				map[string]any{"name": c.StaffNoName, "user_id": in.AgentID})
		}
	}
	// a home not built yet, its license to sell (FY58)
	if in.Kind == "presale" && c.PresaleNoRequired && in.LicenseNo == "" {
		return nil, nil, nil, ErrD(http.StatusUnprocessableEntity, "HOUSE_PRESALE_NO", "put the license to sell of a home not built yet",
			map[string]any{"name": c.PresaleNoName})
	}
	if isNew {
		if err := storeHouseRoom(ctx, tx, r, by.BranchID); err != nil {
			return nil, nil, nil, err
		}
	}
	return st, place, c, nil
}

// storeHouseRoom: the store may put up one more today.
func storeHouseRoom(ctx context.Context, tx pgx.Tx, r HouseRules, branchID int64) error {
	var live, today int
	if err := tx.QueryRow(ctx, houseStoreCountsSQL, branchID).Scan(&live, &today); err != nil {
		return err
	}
	if live >= r.StoreLive {
		return ErrD(http.StatusConflict, "HOUSE_TOO_MANY", "the store has as many homes up as it may", map[string]any{"max": r.StoreLive})
	}
	if today >= r.StoreDay {
		return errDailyLimit("homes", r.StoreDay)
	}
	return nil
}

// mayStoreRenew: one run out comes back as a new one would.
func (a *App) mayStoreRenew(ctx context.Context, tx pgx.Tx, r HouseRules, cr CommunityRules, by houseBy, at LatLng) error {
	if cr.Paused {
		return errCommunityPaused
	}
	st, err := loadHouseStore(ctx, tx, by.BranchID)
	if err != nil {
		return err
	}
	if err := houseStoreOK(st); err != nil {
		return err
	}
	place, err := a.housePlace(ctx, tx, at)
	if err != nil {
		return err
	}
	c, err := houseCountry(ctx, tx, place.Country)
	if err != nil {
		return err
	}
	if c.Mode != "open" {
		return errHouseView
	}
	// two back up at the same moment count each other, as two listed do
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house_store:' || $1::bigint::text))`, by.BranchID); err != nil {
		return err
	}
	var live, today int
	if err := tx.QueryRow(ctx, houseStoreCountsSQL, by.BranchID).Scan(&live, &today); err != nil {
		return err
	}
	if live >= r.StoreLive {
		return ErrD(http.StatusConflict, "HOUSE_TOO_MANY", "the store has as many homes up as it may", map[string]any{"max": r.StoreLive})
	}
	return nil
}

// houseStaffOf says the user works at the store (and is not switched off).
func houseStaffOf(ctx context.Context, q Querier, branchID, userID int64) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND r.user_id=$2 AND u.active AND u.deleted_at IS NULL)`, branchID, userID).Scan(&ok)
	return ok, err
}

// storeHousePhotos checks the pictures are the store's own uploads.
func storeHousePhotos(ctx context.Context, q Querier, branchID int64, in []PostPhoto) ([]PostPhoto, []string, error) {
	out := []PostPhoto{}
	var tokens []string
	for _, p := range in {
		m := postImageRe.FindStringSubmatch(p.URL)
		if m == nil {
			return nil, nil, ErrValidation("a picture is not one uploaded here")
		}
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_images WHERE token=$1 AND branch_id=$2)
			OR EXISTS (SELECT 1 FROM uploads WHERE token=$1 AND branch_id=$2 AND kind='image' AND state IN ('ready', 'trashed'))`,
			m[1], branchID).Scan(&ok); err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, ErrValidation("a picture is not one uploaded here")
		}
		if slices.Contains(tokens, m[1]) {
			continue
		}
		tokens = append(tokens, m[1])
		out = append(out, PostPhoto{URL: p.URL, W: max(p.W, 0), H: max(p.H, 0)})
	}
	return out, tokens, nil
}

// storeHouseVideosIn checks the videos of a store's home: the store's own,
// on their way or made; a new one only when the store may send videos now.
func storeHouseVideosIn(ctx context.Context, tx pgx.Tx, branchID, id int64, in []HouseVideo, was []byte) ([]HouseVideo, error) {
	var had []HouseVideo
	_ = json.Unmarshal(was, &had)
	out := []HouseVideo{}
	for _, v := range in {
		var state, token string
		err := tx.QueryRow(ctx, `SELECT state, token FROM videos WHERE id=$1 AND branch_id=$2 AND actor_type='staff' AND use='post' FOR SHARE`,
			v.ID, branchID).Scan(&state, &token)
		if isNoRows(err) {
			return nil, ErrValidation("a video of the home is not one uploaded here")
		}
		if err != nil {
			return nil, err
		}
		if state == "failed" {
			return nil, Err(http.StatusConflict, "VIDEO_FAILED", "the video did not come out, pick another")
		}
		if !slices.ContainsFunc(had, func(h HouseVideo) bool { return h.ID == v.ID }) {
			why, until, err := storeVideoWhy(ctx, tx, branchID)
			if err != nil {
				return nil, err
			}
			if why != "" {
				return nil, errVideoWhy(why, until)
			}
			if err := videoTakenDown(ctx, tx, 0, branchID, PostMedia{T: "video", URL: videoPath + token}); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// ---- the form ----

// HouseAgentRow is a member of staff who may handle a home, with their number (FY54, FY56).
type HouseAgentRow struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	No   string `json:"no,omitempty"`
}

// HouseBrandRow is a brand a store lists in the name of, with its number.
type HouseBrandRow struct {
	ID   int64    `json:"id"`
	Face PostFace `json:"face"`
	No   string   `json:"no,omitempty"`
}

// StoreHouseForm is what a store's form needs: the person's form (the
// country, the lists, the numbers) and the store's brands and people.
type StoreHouseForm struct {
	HouseForm
	Brands  []HouseBrandRow `json:"brands"`
	Agents  []HouseAgentRow `json:"agents"`
	Me      int64           `json:"me"`
	Renders int             `json:"renders_max"`
	// what the country calls the numbers and whether they are a must (FY56, FY58)
	AgentNoName       string `json:"agent_no_name"`
	StaffNoName       string `json:"staff_no_name"`
	AgentNoRequired   bool   `json:"agent_no_required"`
	AgentCheckURL     string `json:"agent_check_url"`
	PresaleNoName     string `json:"presale_no_name"`
	PresaleNoRequired bool   `json:"presale_no_required"`
	PresaleCheckURL   string `json:"presale_check_url"`
	HomesOnly         bool   `json:"homes_only"`
}

// StoreHouseFormOf answers the form for a store and the one writing.
func (a *App) StoreHouseFormOf(ctx context.Context, branchID, userID int64) (*StoreHouseForm, error) {
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	st, err := loadHouseStore(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	cc := st.Country
	if cc == "" {
		cc = "PH"
	}
	c, err := houseCountry(ctx, a.DB, cc)
	if err != nil {
		return nil, err
	}
	out := &StoreHouseForm{HouseForm: HouseForm{Country: c.Code, Mode: c.Mode, Currency: c.Currency, AreaUnit: c.AreaUnit, AdvanceMax: c.AdvanceMax,
		DepositMax: c.DepositMax, RentLine: c.RentLine, LineAdvance: c.LineAdvance, LineDeposit: c.LineDeposit, SaleNote: c.SaleNote,
		Items: HouseItems, Amenities: HouseAmenities, PhotosMin: r.PhotosMin, PhotosMax: r.PhotosMax, PlansMax: r.PlansMax, VideosMax: r.VideosMax,
		Need: []string{}, LiveMax: r.StoreLive, DayMax: r.StoreDay, Held: st.listed < r.StoreNewHeld},
		Brands: []HouseBrandRow{}, Agents: []HouseAgentRow{}, Me: userID, Renders: houseRendersMax,
		AgentNoName: c.AgentNoName, StaffNoName: c.StaffNoName, AgentNoRequired: c.AgentNoRequired, AgentCheckURL: c.AgentCheckURL,
		PresaleNoName: c.PresaleNoName, PresaleNoRequired: c.PresaleNoRequired, PresaleCheckURL: c.PresaleCheckURL, HomesOnly: st.HomesOnly}
	if !st.Standing || st.off() {
		out.Need = append(out.Need, "stopped")
		out.Stopped = st.OffUntil
	}
	if err := a.DB.QueryRow(ctx, houseStoreCountsSQL, branchID).Scan(&out.Live, &out.Today); err != nil {
		return nil, err
	}
	if out.Brands, err = houseBrandRows(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Agents, err = houseAgentRows(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

func houseBrandRows(ctx context.Context, q Querier, branchID int64) ([]HouseBrandRow, error) {
	rows, err := q.Query(ctx, `SELECT br.id, coalesce(l.number, '') FROM brands br LEFT JOIN house_licenses l ON l.brand_id = br.id
		WHERE br.branch_id=$1 AND br.status='active' ORDER BY br.is_main DESC, br.sort, br.id`, branchID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (HouseBrandRow, error) {
		var b HouseBrandRow
		return b, r.Scan(&b.ID, &b.No)
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(list))
	for _, b := range list {
		ids = append(ids, b.ID)
	}
	faces, err := brandFaces(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Face = faces[list[i].ID]
	}
	if list == nil {
		list = []HouseBrandRow{}
	}
	return list, nil
}

func houseAgentRows(ctx context.Context, q Querier, branchID int64) ([]HouseAgentRow, error) {
	rows, err := q.Query(ctx, `SELECT u.id, coalesce(nullif(u.display_name, ''), u.username), r.role, coalesce(l.number, '')
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id LEFT JOIN house_licenses l ON l.user_id = u.id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL AND r.role <> 'rider'
		ORDER BY r.role = 'owner' DESC, u.id`, branchID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (HouseAgentRow, error) {
		var x HouseAgentRow
		return x, r.Scan(&x.ID, &x.Name, &x.Role, &x.No)
	})
	if list == nil {
		list = []HouseAgentRow{}
	}
	return list, err
}

// ---- the writes ----

// CreateStoreHouse lists a store's home, or holds it for the platform.
func (a *App) CreateStoreHouse(ctx context.Context, branchID, userID int64, in HouseIn, idemKey string) (*SavedHouse, error) {
	return a.writeHouse(ctx, houseBy{BranchID: branchID, UserID: userID}, "", in, idemKey)
}

// EditStoreHouse changes a store's home; it is checked again.
func (a *App) EditStoreHouse(ctx context.Context, branchID, userID int64, code string, in HouseIn) (*SavedHouse, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	return a.writeHouse(ctx, houseBy{BranchID: branchID, UserID: userID}, code, in, "")
}

// StoreHouseOf is a store's home as its form fills in again.
func (a *App) StoreHouseOf(ctx context.Context, branchID int64, code string) (*HouseIn, error) {
	return a.houseInOf(ctx, houseBy{BranchID: branchID}, code)
}

// SetStoreHousePhase moves a store's home (有人在谈, 已租出, 下架, 续期).
func (a *App) SetStoreHousePhase(ctx context.Context, branchID, userID int64, code string, in HousePhaseIn) error {
	return a.setHousePhase(ctx, houseBy{BranchID: branchID, UserID: userID}, code, in)
}

// DeleteStoreHouse deletes a store's home.
func (a *App) DeleteStoreHouse(ctx context.Context, branchID, userID int64, code string) error {
	return a.deleteHouse(ctx, houseBy{BranchID: branchID, UserID: userID}, code)
}

// HouseBulkIn is a few of a store's homes renewed or taken off at once (FY53).
type HouseBulkIn struct {
	Codes  []string `json:"codes"`
	Action string   `json:"action"` // renew, off
}

// HouseBulkOut says which went and why the others did not.
type HouseBulkOut struct {
	Done   []string          `json:"done"`
	Failed map[string]string `json:"failed"`
}

// BulkStoreHouses renews or takes off a store's homes, one at a time: one
// that cannot (too early to renew, ended) says why and the rest go on.
func (a *App) BulkStoreHouses(ctx context.Context, branchID, userID int64, in HouseBulkIn) (*HouseBulkOut, error) {
	if in.Action != "renew" && in.Action != "off" {
		return nil, ErrValidation("renew or off")
	}
	if len(in.Codes) == 0 || len(in.Codes) > 100 {
		return nil, ErrValidation("1 to 100 homes at a time")
	}
	out := &HouseBulkOut{Done: []string{}, Failed: map[string]string{}}
	for _, code := range dedupe(in.Codes) {
		err := a.setHousePhase(ctx, houseBy{BranchID: branchID, UserID: userID}, code, HousePhaseIn{Phase: in.Action})
		if err == nil {
			out.Done = append(out.Done, code)
			continue
		}
		var e *Error
		if !errors.As(err, &e) {
			return nil, err
		}
		out.Failed[code] = e.Code
	}
	return out, nil
}

// ---- the store's list (FY53) ----

// StoreHouseQuery is what the store's list asks for.
type StoreHouseQuery struct {
	// Tab: live (在租在售), talking (有人在谈), done (已租出已卖), pending
	// (审核中), ended (已过期和下架), all
	Tab     string
	AgentID int64
	Q       string
	Offset  int
}

// StoreHouse is a home in the store's list: the card, how it stands, who
// handles it, its week, its conversations not read, and what it lacks.
type StoreHouse struct {
	*HouseCard
	Status    string    `json:"status"`
	Flags     []string  `json:"flags"`
	ExpiresAt time.Time `json:"expires_at"`
	AgentID   int64     `json:"agent_id"`
	AgentName string    `json:"agent_name"`
	// Check: where its papers are (homes_verify.go): draft, pending, ok, refused
	Check string `json:"check,omitempty"`
	// Week: the last 7 days' views, keeps, conversations and numbers looked at
	Week   HouseStats `json:"week"`
	Unread int        `json:"unread"`
	// Missing: what a reader asks for that is not there (FY53): video,
	// assoc (no word on the association dues), photos (under eight), move_in, plans
	Missing []string `json:"missing"`
	// PostID: its post in the feed, once sent there (FY29)
	PostID int64 `json:"post_id,omitempty"`
}

// HouseStats are how many looked, kept, asked and saw the number (FY57).
type HouseStats struct {
	Views   int `json:"views"`
	Favs    int `json:"favs"`
	Chats   int `json:"chats"`
	Reveals int `json:"reveals"`
}

// StoreHouseList is a page of the store's homes, with the count of each tab.
type StoreHouseList struct {
	Homes []*StoreHouse    `json:"homes"`
	More  bool             `json:"more"`
	Tabs  map[string]int   `json:"tabs"`
	Agent []HouseAgentRow  `json:"agents"`
	Brand []HouseBrandRow  `json:"brands"`
	Rules StoreHouseLimits `json:"limits"`
}

// StoreHouseLimits are the store's counts against the platform's numbers.
type StoreHouseLimits struct {
	Live    int `json:"live"`
	LiveMax int `json:"live_max"`
	Today   int `json:"today"`
	DayMax  int `json:"today_max"`
}

// houseTabSQL says which homes a tab of the store's list holds.
var houseTabSQL = map[string]string{
	"live":    `h.status IN ('published', 'folded') AND h.phase = 'open' AND h.expires_at > now()`,
	"talking": `h.status IN ('published', 'folded') AND h.phase = 'talking' AND h.expires_at > now()`,
	"done":    `h.status <> 'removed' AND h.phase = 'done'`,
	"pending": `h.status = 'pending'`,
	"ended":   `(h.status = 'removed' OR h.phase IN ('off', 'expired') OR h.phase IN ('open', 'talking') AND h.expires_at <= now())`,
	"all":     `true`,
}

const storeHousePage = 50

// StoreHouses lists a store's homes (FY53).
func (a *App) StoreHouses(ctx context.Context, branchID int64, q StoreHouseQuery) (*StoreHouseList, error) {
	if q.Offset < 0 || q.Offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	tab := houseTabSQL[q.Tab]
	if tab == "" {
		q.Tab, tab = "live", houseTabSQL["live"]
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &StoreHouseList{Homes: []*StoreHouse{}, Tabs: map[string]int{}, Rules: StoreHouseLimits{LiveMax: r.StoreLive, DayMax: r.StoreDay}}
	// the counts of the tabs
	var counts []string
	keys := []string{"live", "talking", "done", "pending", "ended", "all"}
	for _, k := range keys {
		counts = append(counts, `count(*) FILTER (WHERE `+houseTabSQL[k]+`)`)
	}
	vals := make([]int, len(keys))
	dest := make([]any, len(keys))
	for i := range vals {
		dest[i] = &vals[i]
	}
	if err := a.DB.QueryRow(ctx, `SELECT `+strings.Join(counts, ", ")+` FROM house_listings h WHERE h.branch_id=$1 AND h.status <> 'deleted'`, branchID).
		Scan(dest...); err != nil {
		return nil, err
	}
	for i, k := range keys {
		out.Tabs[k] = vals[i]
	}
	if err := a.DB.QueryRow(ctx, houseStoreCountsSQL, branchID).Scan(&out.Rules.Live, &out.Rules.Today); err != nil {
		return nil, err
	}
	args := []any{branchID}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := ` AND ` + tab
	if q.AgentID != 0 {
		where += ` AND h.agent_user_id = ` + arg(q.AgentID)
	}
	if s := strings.TrimSpace(q.Q); s != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
		p := arg(like)
		where += ` AND (h.title ILIKE ` + p + ` OR h.building ILIKE ` + p + ` OR h.area ILIKE ` + p + ` OR h.street ILIKE ` + p + ` OR h.code = upper(` + arg(s) + `))`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+`, h.status, h.flags, h.expires_at, coalesce(h.agent_user_id, 0),
			coalesce(nullif(u.display_name, ''), u.username, ''),
			(SELECT count(*) FROM house_views v WHERE v.house_id = h.id AND v.at > now() - interval '7 days'),
			(SELECT count(*) FROM house_favs f WHERE f.house_id = h.id AND f.created_at > now() - interval '7 days'),
			(SELECT count(*) FROM deal_threads t WHERE t.house_id = h.id AND t.opened_at > now() - interval '7 days'),
			(SELECT count(DISTINCT x.customer_id) FROM house_reveals x WHERE x.house_id = h.id AND x.at > now() - interval '7 days'),
			(SELECT coalesce(sum(t.other_unread), 0) FROM deal_threads t WHERE t.house_id = h.id),
			jsonb_array_length(h.photos || h.renders), jsonb_array_length(h.videos), h.fees->'assoc'->>'how', h.move_in IS NULL AND h.deal = 'rent',
			coalesce((SELECT p.id FROM posts p WHERE p.house_id = h.id AND p.status <> 'deleted'), 0), coalesce((SELECT c.status FROM house_checks c WHERE c.house_id = h.id ORDER BY c.id DESC LIMIT 1), '')
		FROM house_listings h LEFT JOIN users u ON u.id = h.agent_user_id
		WHERE h.branch_id=$1 AND h.status <> 'deleted'`+where+` ORDER BY h.id DESC LIMIT `+arg(storeHousePage+1)+` OFFSET `+arg(q.Offset), args...)
	if err != nil {
		return nil, err
	}
	var cards []*HouseCard
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*StoreHouse, error) {
		s := &StoreHouse{Missing: []string{}}
		var photos, videos int
		var assoc *string
		var noMove bool
		c, err := scanHouseCardWith(row, &s.Status, &s.Flags, &s.ExpiresAt, &s.AgentID, &s.AgentName, &s.Week.Views, &s.Week.Favs, &s.Week.Chats,
			&s.Week.Reveals, &s.Unread, &photos, &videos, &assoc, &noMove, &s.PostID, &s.Check)
		if err != nil {
			return nil, err
		}
		s.HouseCard = c
		if c.Phase != "done" && c.Phase != "off" && !s.ExpiresAt.After(time.Now()) {
			c.Phase = "expired"
		}
		if videos == 0 {
			s.Missing = append(s.Missing, "video")
		}
		if photos < 8 {
			s.Missing = append(s.Missing, "photos")
		}
		if c.Deal != "biz" && (assoc == nil || *assoc == "") {
			s.Missing = append(s.Missing, "assoc")
		}
		if noMove {
			s.Missing = append(s.Missing, "move_in")
		}
		if !c.Plans {
			s.Missing = append(s.Missing, "plans")
		}
		if s.Flags == nil {
			s.Flags = []string{}
		}
		cards = append(cards, c)
		return s, nil
	})
	if err != nil {
		return nil, err
	}
	if len(list) > storeHousePage {
		list, out.More = list[:storeHousePage], true
		cards = cards[:storeHousePage]
	}
	if list != nil {
		out.Homes = list
	}
	if err := dressHouses(ctx, a.DB, 0, cards); err != nil {
		return nil, err
	}
	if out.Agent, err = houseAgentRows(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Brand, err = houseBrandRows(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- the store's numbers (FY57) ----

// StoreHouseStatsOut are a store's homes' last days: in all, by who
// handles them and by home (the most looked at first).
type StoreHouseStatsOut struct {
	Days    int               `json:"days"`
	Total   HouseStats        `json:"total"`
	ByAgent []HouseAgentStats `json:"by_agent"`
	ByHome  []HouseHomeStats  `json:"by_home"`
}

// HouseAgentStats are one member of staff's homes' numbers.
type HouseAgentStats struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Homes int    `json:"homes"`
	HouseStats
}

// HouseHomeStats are one home's numbers.
type HouseHomeStats struct {
	Code  string `json:"code"`
	Title string `json:"title"`
	Agent string `json:"agent"`
	// Status and Phase: one that ended or was taken down has nothing to edit
	Status string `json:"status"`
	Phase  string `json:"phase"`
	HouseStats
}

// StoreHouseStats reads the numbers of the last 7 or 30 days (FY57).
func (a *App) StoreHouseStats(ctx context.Context, branchID int64, days int) (*StoreHouseStatsOut, error) {
	if days != 30 {
		days = 7
	}
	rows, err := a.DB.Query(ctx, `SELECT h.code, h.title, coalesce(h.agent_user_id, 0), coalesce(nullif(u.display_name, ''), u.username, ''),
			(SELECT count(*) FROM house_views v WHERE v.house_id = h.id AND v.at > now() - make_interval(days => $2)),
			(SELECT count(*) FROM house_favs f WHERE f.house_id = h.id AND f.created_at > now() - make_interval(days => $2)),
			(SELECT count(*) FROM deal_threads t WHERE t.house_id = h.id AND t.opened_at > now() - make_interval(days => $2)),
			(SELECT count(DISTINCT x.customer_id) FROM house_reveals x WHERE x.house_id = h.id AND x.at > now() - make_interval(days => $2)),
			h.status, CASE WHEN h.phase IN ('open', 'talking') AND h.expires_at <= now() THEN 'expired' ELSE h.phase END
		FROM house_listings h LEFT JOIN users u ON u.id = h.agent_user_id
		WHERE h.branch_id=$1 AND h.status <> 'deleted' AND (h.phase IN ('open', 'talking') OR coalesce(h.gone_at, h.done_at, h.updated_at) > now() - make_interval(days => $2))`,
		branchID, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &StoreHouseStatsOut{Days: days, ByAgent: []HouseAgentStats{}, ByHome: []HouseHomeStats{}}
	agents := map[int64]*HouseAgentStats{}
	var order []int64
	for rows.Next() {
		var h HouseHomeStats
		var agent int64
		if err := rows.Scan(&h.Code, &h.Title, &agent, &h.Agent, &h.Views, &h.Favs, &h.Chats, &h.Reveals, &h.Status, &h.Phase); err != nil {
			return nil, err
		}
		out.ByHome = append(out.ByHome, h)
		add := func(s *HouseStats) {
			s.Views += h.Views
			s.Favs += h.Favs
			s.Chats += h.Chats
			s.Reveals += h.Reveals
		}
		add(&out.Total)
		x := agents[agent]
		if x == nil {
			x = &HouseAgentStats{ID: agent, Name: h.Agent}
			agents[agent] = x
			order = append(order, agent)
		}
		x.Homes++
		add(&x.HouseStats)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range order {
		out.ByAgent = append(out.ByAgent, *agents[id])
	}
	slices.SortStableFunc(out.ByAgent, func(x, y HouseAgentStats) int { return y.Chats - x.Chats })
	slices.SortStableFunc(out.ByHome, func(x, y HouseHomeStats) int { return y.Views - x.Views })
	if len(out.ByHome) > 100 {
		out.ByHome = out.ByHome[:100]
	}
	return out, nil
}

// ---- the numbers of the licenses (FY56) ----

// StoreHouseLicenses are the store's brands' and people's numbers, and
// what the country calls them.
type StoreHouseLicenses struct {
	Brands      []HouseBrandRow `json:"brands"`
	Agents      []HouseAgentRow `json:"agents"`
	AgentNoName string          `json:"agent_no_name"`
	StaffNoName string          `json:"staff_no_name"`
	Required    bool            `json:"required"`
	CheckURL    string          `json:"check_url"`
}

// StoreHouseLicensesOf reads them.
func (a *App) StoreHouseLicensesOf(ctx context.Context, branchID int64) (*StoreHouseLicenses, error) {
	st, err := loadHouseStore(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	c, err := houseCountry(ctx, a.DB, st.Country)
	if err != nil {
		return nil, err
	}
	out := &StoreHouseLicenses{AgentNoName: c.AgentNoName, StaffNoName: c.StaffNoName, Required: c.AgentNoRequired, CheckURL: c.AgentCheckURL}
	if out.Brands, err = houseBrandRows(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Agents, err = houseAgentRows(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

// HouseLicenseIn sets a brand's number (BrandID) or a member of staff's
// (UserID); an empty number takes it away.
type HouseLicenseIn struct {
	BrandID int64  `json:"brand_id"`
	UserID  int64  `json:"user_id"`
	Number  string `json:"number"`
}

// SetStoreHouseLicense keeps a number of the store's: a changed one is no
// longer the one the platform checked.
func (a *App) SetStoreHouseLicense(ctx context.Context, branchID, by int64, in HouseLicenseIn) error {
	in.Number = strings.ToUpper(strings.Join(strings.Fields(in.Number), " "))
	if utf8.RuneCountInString(in.Number) > 40 {
		return ErrValidation("a number is 40 characters at most")
	}
	if (in.BrandID == 0) == (in.UserID == 0) {
		return ErrValidation("a brand's number or a person's")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		col, id := "brand_id", in.BrandID
		if in.BrandID != 0 {
			if _, err := loadBrand(ctx, tx, branchID, in.BrandID); err == ErrNotFound {
				return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
			} else if err != nil {
				return err
			}
		} else {
			col, id = "user_id", in.UserID
			ok, err := houseStaffOf(ctx, tx, branchID, in.UserID)
			if err != nil {
				return err
			}
			if !ok {
				return errHouseAgent
			}
		}
		if in.Number == "" {
			_, err := tx.Exec(ctx, `DELETE FROM house_licenses WHERE `+col+`=$1`, id)
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO house_licenses (`+col+`, number, updated_by) VALUES ($1, $2, nullif($3, 0))
			ON CONFLICT (`+col+`) WHERE `+col+` IS NOT NULL DO UPDATE SET number=EXCLUDED.number, updated_at=now(), updated_by=EXCLUDED.updated_by,
				checked_at = CASE WHEN house_licenses.number = EXCLUDED.number THEN house_licenses.checked_at END,
				checked_by = CASE WHEN house_licenses.number = EXCLUDED.number THEN house_licenses.checked_by END`, id, in.Number, by)
		return err
	})
}

// ---- the store's conversations of homes (线索, FY54) ----

// StoreHouseTalk is a conversation in the store's list: the home, who
// asks, the last line, what the store did not read.
type StoreHouseTalk struct {
	ID         int64     `json:"id"`
	House      HousePin  `json:"house"`
	Agent      string    `json:"agent"`
	Customer   PostFace  `json:"customer"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"` // me, them, system
	LastAt     time.Time `json:"last_at"`
	Unread     int       `json:"unread"`
	Marked     bool      `json:"marked"`
	Open       bool      `json:"open"`
	Blocked    bool      `json:"blocked"`
	customerID int64
}

// StoreHouseTalks lists the store's conversations of homes, newest first;
// those closed more than 30 days ago are left out. code: one home's only;
// agentID: the homes one member of staff handles.
func (a *App) StoreHouseTalks(ctx context.Context, branchID int64, code string, agentID int64) ([]*StoreHouseTalk, error) {
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.customer_id, t.last_text, t.last_sender, t.last_at, t.other_unread, t.other_marked_at IS NOT NULL,
			t.closes_at IS NULL OR t.closes_at > now(), t.other_blocked_at IS NOT NULL, coalesce(nullif(u.display_name, ''), u.username, ''),
			`+housePinCols+`, t.last_sealed
		FROM deal_threads t JOIN house_listings h ON h.id = t.house_id LEFT JOIN users u ON u.id = h.agent_user_id
		WHERE t.kind='house' AND t.branch_id=$1 AND ($2 = '' OR h.code = $2) AND ($3::bigint = 0 OR h.agent_user_id = $3)
			AND (t.closes_at IS NULL OR t.closes_at > now() - interval '30 days')
		ORDER BY t.last_at DESC LIMIT 300`, branchID, code, agentID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*StoreHouseTalk, error) {
		x := &StoreHouseTalk{}
		var photos, sealed []byte
		var status string
		var current bool
		pin := &x.House
		err := r.Scan(&x.ID, &x.customerID, &x.LastText, &x.LastSender, &x.LastAt, &x.Unread, &x.Marked, &x.Open, &x.Blocked, &x.Agent,
			&pin.Code, &pin.Deal, &pin.BizDeal, &pin.Kind, &pin.Title, &pin.Price, &pin.Currency, &pin.Phase, &photos, &status, &current, &sealed)
		if err != nil {
			return nil, err
		}
		x.LastText = a.lastWords(ctx, "deal_threads", x.ID, x.LastText, sealed)
		pin.fill(photos, status, current)
		x.LastSender = map[string]string{"customer": "them", "other": "me", "system": "system"}[x.LastSender]
		return x, nil
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(list))
	for _, x := range list {
		ids = append(ids, x.customerID)
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		x.Customer = faces[x.customerID]
	}
	if list == nil {
		list = []*StoreHouseTalk{}
	}
	return list, nil
}

// StoreHouseThread is a conversation of the store's homes, for its side.
func (a *App) StoreHouseThread(ctx context.Context, branchID, threadID int64) (int64, error) {
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deal_threads WHERE id=$1 AND branch_id=$2 AND kind='house')`, threadID, branchID).
		Scan(&ok); err != nil {
		return 0, err
	}
	if !ok {
		return 0, errDealNotFound
	}
	return threadID, nil
}

// StoreHouseTalkView is a conversation of a store's home, for the store.
type StoreHouseTalkView struct {
	*DealView
	House    HousePin `json:"house"`
	Customer PostFace `json:"customer"`
	Agent    string   `json:"agent"`
}

// StoreHouseTalkOf reads one, up to 200 messages before an id; opening it
// takes away the store's "标为未读".
func (a *App) StoreHouseTalkOf(ctx context.Context, branchID, userID, threadID, before int64) (*StoreHouseTalkView, error) {
	if _, err := a.StoreHouseThread(ctx, branchID, threadID); err != nil {
		return nil, err
	}
	p := DealParty{BranchID: branchID, UserID: userID}
	t, err := loadDealThread(ctx, a.DB, threadID, false)
	if err != nil {
		return nil, err
	}
	v, err := a.dealView(ctx, p, t, before)
	if err != nil {
		return nil, err
	}
	out := &StoreHouseTalkView{DealView: v}
	if err := scanHousePin(a.DB.QueryRow(ctx, `SELECT `+housePinCols+` FROM house_listings h JOIN deal_threads t ON t.house_id = h.id WHERE t.id=$1`, threadID),
		&out.House); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(nullif(u.display_name, ''), u.username, '') FROM deal_threads t JOIN house_listings h ON h.id = t.house_id
		LEFT JOIN users u ON u.id = h.agent_user_id WHERE t.id=$1`, threadID).Scan(&out.Agent); err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, []int64{t.CustomerID})
	if err != nil {
		return nil, err
	}
	out.Customer = faces[t.CustomerID]
	if before == 0 {
		if _, err := a.DB.Exec(ctx, `UPDATE deal_threads SET other_marked_at=NULL, other_marked_by=NULL WHERE id=$1 AND other_marked_at IS NOT NULL`,
			threadID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ReadAllStoreHouseTalks is "全部标为已读" on the store's conversations of homes.
func (a *App) ReadAllStoreHouseTalks(ctx context.Context, branchID, by int64) (int, error) {
	return a.readAllStoreDeals(ctx, branchID, by, "house")
}

// StoreHouseBadge is the number on the menu's "房源": conversations with
// something not read, and homes that end in three days or wait (FY53).
type StoreHouseBadgeOut struct {
	Unread  int `json:"unread"`
	Ending  int `json:"ending"`
	Pending int `json:"pending"`
}

// StoreHouseBadge counts them.
func (a *App) StoreHouseBadge(ctx context.Context, branchID int64) (*StoreHouseBadgeOut, error) {
	out := &StoreHouseBadgeOut{}
	err := a.DB.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM deal_threads t WHERE t.branch_id=$1 AND t.kind='house' AND (t.other_unread > 0 OR t.other_marked_at IS NOT NULL)
				AND (t.closes_at IS NULL OR t.closes_at > now())),
			count(*) FILTER (WHERE h.status = 'published' AND h.phase IN ('open', 'talking') AND h.expires_at > now() AND h.expires_at <= now() + interval '3 days'),
			count(*) FILTER (WHERE h.status = 'pending')
		FROM house_listings h WHERE h.branch_id=$1`, branchID).Scan(&out.Unread, &out.Ending, &out.Pending)
	return out, err
}

// ---- the platform stopping a store (FY68) ----

// HouseOffStore stops a store listing homes for 1, 7 or 30 days, or for
// ever (-1), from its page in the platform: its homes up are taken off,
// ordering goes on (FY68).
func (a *App) HouseOffStore(ctx context.Context, actor AdminActor, branchID int64, in MuteIn) error {
	if in.Days == 0 || !slices.Contains(muteDays, in.Days) {
		return ErrValidation("stop for 1, 7 or 30 days, or for ever")
	}
	if in.Rule < 1 || in.Rule > 6 {
		return ErrValidation("say which rule it breaks")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := a.houseOffStore(ctx, tx, actor, branchID, in.Days, in.Rule, strings.TrimSpace(in.Note), 0)
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "homes.store_off", "branch", branchID, map[string]any{"days": in.Days, "rule": in.Rule, "homes": n})
	})
}

// houseOffStore is 停用房源 of a store (FY68), from its page or from a
// decision on one of its homes or messages: the store is told which rule,
// till when and how to appeal. Says how many homes it took off.
func (a *App) houseOffStore(ctx context.Context, tx pgx.Tx, actor AdminActor, branchID int64, days, rule int, note string, caseID int64) (int, error) {
	if days == 0 {
		return 0, nil
	}
	var until time.Time
	err := tx.QueryRow(ctx, `UPDATE branches SET house_off_until = CASE WHEN $2 < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
			ELSE greatest(coalesce(house_off_until, now()), now() + make_interval(days => $2)) END
		WHERE id=$1 AND deleted_at IS NULL RETURNING house_off_until`, branchID, days).Scan(&until)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `UPDATE house_listings SET phase='off', ended_at=now(), updated_at=now() WHERE branch_id=$1 AND phase IN ('open', 'talking')
		AND status NOT IN ('removed', 'deleted') RETURNING id`, branchID)
	if err != nil {
		return 0, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := a.endHouseDeals(ctx, tx, rules, id, "off"); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO moderation_actions (case_id, kind, branch_id, rule, until, days, removed, note, by_admin)
		VALUES (nullif($1,0),'house_off',$2,$3,$4,$5,$6,$7,nullif($8,0))`, caseID, branchID, rule, until, days, len(ids), cutText(note, 1000), actor.ID); err != nil {
		return 0, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	how := fmt.Sprintf("%d 天内", days)
	if days < 0 {
		how = "以后"
	}
	return len(ids), enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: branchID,
		Text: fmt.Sprintf("你的门店%s不能发房源（社区规范第 %d 条），在架的 %d 套已下架，点单照常。觉得处理错了，可以在 %d 天内到“房源”里点“申诉”。",
			how, rule, len(ids), cr.AppealDays)})
}

// HouseOnStore lets the store list homes again; what was taken off stays off.
func (a *App) HouseOnStore(ctx context.Context, actor AdminActor, branchID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET house_off_until=NULL WHERE id=$1 AND house_off_until > now()`, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// the store's 房源 page stops saying it is stopped
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE branch_id=$1 AND kind='house_off'
			AND lifted_at IS NULL AND (until IS NULL OR until > now())`, branchID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "homes.store_on", "branch", branchID, nil)
	})
}

// ---- a brand's page ----

// BrandHousesOut are the homes a brand has out, on its page (FY56): the
// store of a real estate agent shows them in place of goods.
type BrandHousesOut struct {
	Homes []*HouseCard `json:"homes"`
	More  bool         `json:"more"`
	Total int          `json:"total"`
	// StoreNo: the brand's license number, where it gave one
	StoreNo *HouseLicense `json:"store_no,omitempty"`
	// Seen: its visits of 90 days and what they said (FY40)
	Seen *HouseBrandSeen `json:"seen,omitempty"`
}

// BrandHouses lists the homes of a brand that are out, wherever they are,
// newest first, rented and sold lately after the rest.
func (a *App) BrandHouses(ctx context.Context, brandID, viewer int64, offset int) (*BrandHousesOut, error) {
	if offset < 0 || offset > 3000 {
		return nil, ErrValidation("offset out of range")
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &BrandHousesOut{Homes: []*HouseCard{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM house_listings h WHERE h.brand_id = $3 AND `+houseLiveSQL, viewer, r.DoneDays, brandID).
		Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+` FROM house_listings h WHERE h.brand_id = $3 AND `+houseLiveSQL+`
		ORDER BY h.phase = 'done', coalesce(h.first_published_at, h.created_at) DESC, h.id DESC LIMIT $4 OFFSET $5`,
		viewer, r.DoneDays, brandID, housePageSize+1, offset)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanHouseCard)
	if err != nil {
		return nil, err
	}
	if len(list) > housePageSize {
		list, out.More = list[:housePageSize], true
	}
	out.Homes = list
	if err := dressHouses(ctx, a.DB, viewer, list); err != nil {
		return nil, err
	}
	if out.Seen, err = houseBrandSeen(ctx, a.DB, brandID); err != nil {
		return nil, err
	}
	var country, number string
	var checked *time.Time
	err = a.DB.QueryRow(ctx, `SELECT upper(b.country_code), coalesce(l.number, ''), l.checked_at FROM brands br JOIN branches b ON b.id = br.branch_id
		LEFT JOIN house_licenses l ON l.brand_id = br.id WHERE br.id = $1 AND br.status = 'active'`, brandID).Scan(&country, &number, &checked)
	if isNoRows(err) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	if number != "" {
		c, err := houseCountry(ctx, a.DB, country)
		if err != nil {
			return nil, err
		}
		if checked != nil && time.Since(*checked) > 365*24*time.Hour {
			checked = nil
		}
		out.StoreNo = &HouseLicense{Name: c.AgentNoName, Number: number, Checked: checked, URL: c.AgentCheckURL}
	}
	return out, nil
}
