package app

// Where an order the store takes is going, when staff do not know the
// address (docs/MANUAL_ADDRESS_DESIGN.md): the location the customer sent
// the store in its chat (§6, Q6), and a short Google Maps link the customer
// pasted, opened on the server once (§6, Q5). Links of every other kind,
// coordinates and Plus Codes are read with the pasted message (map_links.go,
// docs/ADDRESS_PASTE_DESIGN.md).

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/phone"
	"github.com/brianabc121/waimai/internal/safeurl"
)

// chatLocationFresh is how long a location sent in the chat is offered at
// the order desk: the customer sent it for the order being taken now.
const chatLocationFresh = 24 * time.Hour

// DeskZones is the store's active delivery areas with their outlines, for
// staff to see on the order desk's map; the caller checked who is asking.
func (a *App) DeskZones(ctx context.Context, branchID int64) ([]Zone, error) {
	return loadZones(ctx, a.DB, branchID, true)
}

// DeskLocation is a location the customer sent the store, and when.
type DeskLocation struct {
	ChatLocation
	At time.Time `json:"at"`
}

// DeskChatLocation is the last location the customer with this phone number
// sent this store in its chat within a day; nil when there is none (or it
// was cleared, or its key is gone).
func (a *App) DeskChatLocation(ctx context.Context, branchID int64, raw string) (*DeskLocation, error) {
	cc, err := storeCountry(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	// the number as staff typed it (0966 802 9171), as the account keeps it
	ph := phone.Normalize(raw, cc)
	if ph == "" {
		return nil, nil
	}
	var id int64
	var sealed []byte
	var at time.Time
	err = a.DB.QueryRow(ctx, `SELECT l.id, l.sealed, l.created_at FROM chat_locations l JOIN customers c ON c.id = l.customer_id
		WHERE l.branch_id=$1 AND c.phone=$2 AND l.cleared_at IS NULL AND l.sealed IS NOT NULL
			AND l.created_at > now() - make_interval(secs => $3)
		ORDER BY l.created_at DESC LIMIT 1`, branchID, ph, chatLocationFresh.Seconds()).Scan(&id, &sealed, &at)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l ChatLocation
	if json.Unmarshal([]byte(a.openedOr(ctx, msgWhat("chat_locations", id), sealed)), &l) != nil || !validLatLng(LatLng{l.Lat, l.Lng}) {
		return nil, nil
	}
	return &DeskLocation{ChatLocation: l, At: at}, nil
}

// PhoneIsCustomer says whether a customer signs in with this number. An
// order the store places with it goes into that account's "My orders"
// (PlaceStaffOrder links it by phone, and a later sign-in takes the ones
// placed before), so the order desk asks staff to check the number they
// typed (brian 2026-12-16). Only yes or no: nothing of the account.
func (a *App) PhoneIsCustomer(ctx context.Context, branchID int64, raw string) (bool, error) {
	cc, err := storeCountry(ctx, a.DB, branchID)
	if err != nil {
		return false, err
	}
	p := phone.Normalize(raw, cc)
	if p == "" {
		return false, nil
	}
	var ok bool
	err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE phone=$1)`, p).Scan(&ok)
	return ok, err
}

// ---- short map links ----

const (
	// mapLinkHops is how many redirects a short link may take; mapLinkWait how long all of them.
	mapLinkHops = 3
	mapLinkWait = 3 * time.Second
)

var errMapLink = Err(http.StatusUnprocessableEntity, "MAP_LINK", "this link could not be opened")

// mapLinkTransport is how short links are opened: only to public addresses
// (safeurl.DialGuard). Tests put their own in its place.
var mapLinkTransport http.RoundTripper = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: mapLinkWait, Control: safeurl.DialGuard}).DialContext,
	TLSHandshakeTimeout:   mapLinkWait,
	ResponseHeaderTimeout: mapLinkWait,
	MaxIdleConns:          4,
	IdleConnTimeout:       30 * time.Second,
}

// shortMapLink: a link that only says where Google Maps' own link is.
func shortMapLink(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	return h == "maps.app.goo.gl" || (h == "goo.gl" && strings.HasPrefix(u.Path, "/maps"))
}

// googleHost: google.com, www.google.com.ph, maps.google.co.uk and the like.
func googleHost(h string) bool {
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	parts := strings.Split(h, ".")
	for i, p := range parts {
		if p != "google" || i == len(parts)-1 {
			continue
		}
		// what follows "google" is a country's domain: com, ph, com.ph, co.uk
		rest := parts[i+1:]
		if len(rest) > 2 {
			return false
		}
		for _, r := range rest {
			if len(r) < 2 || len(r) > 3 || strings.Trim(r, "abcdefghijklmnopqrstuvwxyz") != "" {
				return false
			}
		}
		return true
	}
	return false
}

// ExpandMapLink opens a short Google Maps link (maps.app.goo.gl/…,
// goo.gl/maps/…) and says the link it stands for, which the page reads the
// point from. Nothing but those two and Google's own pages is followed.
func (a *App) ExpandMapLink(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || !shortMapLink(u) {
		return "", ErrValidation("only a short Google Maps link is opened")
	}
	u.Scheme = "https"
	ctx, cancel := context.WithTimeout(ctx, mapLinkWait)
	defer cancel()
	client := &http.Client{Transport: mapLinkTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for hop := 0; hop < mapLinkHops; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return "", errMapLink
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; map-link)")
		res, err := client.Do(req)
		if err != nil {
			return "", errMapLink
		}
		res.Body.Close()
		if res.StatusCode < 300 || res.StatusCode >= 400 {
			return "", errMapLink
		}
		next, err := u.Parse(res.Header.Get("Location"))
		if err != nil || next.Scheme != "https" || next.User != nil {
			return "", errMapLink
		}
		// Google asks for consent first in some countries: the map is what it continues to
		if googleHost(next.Hostname()) && strings.HasPrefix(strings.ToLower(next.Hostname()), "consent.") {
			if c, err := url.Parse(next.Query().Get("continue")); err == nil && c.Scheme == "https" && googleHost(c.Hostname()) {
				next = c
			}
		}
		switch {
		case googleHost(next.Hostname()) && !strings.HasPrefix(strings.ToLower(next.Hostname()), "consent."):
			return next.String(), nil
		case shortMapLink(next):
			u = next
		default:
			return "", errMapLink
		}
	}
	return "", errMapLink
}
