package fx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// PublicFrankfurter is the free public Frankfurter (frankfurter.dev): no
// key, no quota; MIT code that can be run as one's own (HL41, Q5).
const PublicFrankfurter = "https://api.frankfurter.dev/v2"

// Frankfurter reads a Frankfurter v2 API: the public one, or one's own at
// another address (kind "url").
type Frankfurter struct {
	Base   string // ".../v2", no slash at the end
	kind   string
	client *http.Client

	mu      sync.Mutex
	fiat    map[string]bool // the codes of type "currency", read once in a while
	fiatAt  time.Time
	fiatTry time.Time // the last time it could not be read
	fiatAll []Currency
}

// NewFrankfurter reads the Frankfurter at base ("" is the public one).
func NewFrankfurter(base string) *Frankfurter {
	kind := "url"
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" || base == PublicFrankfurter {
		base, kind = PublicFrankfurter, "frankfurter"
	}
	return &Frankfurter{Base: base, kind: kind, client: &http.Client{Timeout: 90 * time.Second}}
}

// Kind is frankfurter (the public one) or url (one's own).
func (f *Frankfurter) Kind() string { return f.kind }

// maxBody caps what is read of one answer: a year of every currency is
// about 4 MB.
const maxBody = 32 << 20

type ffRow struct {
	Date  string  `json:"date"`
	Base  string  `json:"base"`
	Quote string  `json:"quote"`
	Rate  float64 `json:"rate"`
}

type ffError struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func (f *Frankfurter) get(ctx context.Context, path string, q url.Values, into any) error {
	u := f.Base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "rates-page/1")
	res, err := f.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(body) > maxBody {
		return errors.New("answer too large")
	}
	if res.StatusCode != http.StatusOK {
		var e ffError
		if json.Unmarshal(body, &e) == nil && e.Message != "" {
			return fmt.Errorf("%s: %d %s", path, res.StatusCode, e.Message)
		}
		return fmt.Errorf("%s: HTTP %d", path, res.StatusCode)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// fiatSet is the codes of type "currency" (not crypto, not metals), read
// again after 12 hours; one that cannot be read again stays in use, tried
// again in ten minutes: the prices themselves may well be there (review
// bea0966 B53-8).
func (f *Frankfurter) fiatSet(ctx context.Context) (map[string]bool, error) {
	f.mu.Lock()
	old := f.fiat
	if old != nil && (time.Since(f.fiatAt) < 12*time.Hour || time.Since(f.fiatTry) < 10*time.Minute) {
		f.mu.Unlock()
		return old, nil
	}
	f.mu.Unlock()
	set, err := f.readFiat(ctx)
	if err != nil && old != nil && ctx.Err() == nil {
		f.mu.Lock()
		f.fiatTry = time.Now()
		f.mu.Unlock()
		return old, nil
	}
	return set, err
}

// readFiat reads the list of currencies.
func (f *Frankfurter) readFiat(ctx context.Context) (map[string]bool, error) {
	var list []struct {
		Code  string `json:"iso_code"`
		Name  string `json:"name"`
		Type  string `json:"type"`
		Start string `json:"start_date"`
	}
	if err := f.get(ctx, "/currencies", nil, &list); err != nil {
		return nil, err
	}
	set := map[string]bool{}
	var all []Currency
	for _, c := range list {
		if c.Type != "currency" || len(c.Code) != 3 {
			continue
		}
		set[strings.ToUpper(c.Code)] = true
		all = append(all, Currency{Code: strings.ToUpper(c.Code), Name: c.Name, Start: c.Start})
	}
	if len(set) == 0 {
		return nil, errors.New("/currencies: no currencies")
	}
	f.mu.Lock()
	f.fiat, f.fiatAt, f.fiatAll = set, time.Now(), all
	f.mu.Unlock()
	return set, nil
}

// Currencies is the moneys the source has, read in the last 12 hours.
func (f *Frankfurter) Currencies(ctx context.Context) ([]Currency, error) {
	f.mu.Lock()
	fresh := f.fiat != nil && time.Since(f.fiatAt) < 12*time.Hour
	f.mu.Unlock()
	if !fresh {
		if _, err := f.readFiat(ctx); err != nil {
			return nil, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Currency(nil), f.fiatAll...), nil
}

// rates reads /rates (or a bank's) with base USD.
func (f *Frankfurter) rates(ctx context.Context, bank string, from, to time.Time, codes []string) ([]Rate, error) {
	fiat, err := f.fiatSet(ctx)
	if err != nil {
		return nil, err
	}
	q := url.Values{"base": {"USD"}, "from": {Day(from)}}
	if !to.IsZero() {
		q.Set("to", Day(to))
	}
	if len(codes) > 0 {
		q.Set("quotes", strings.Join(codes, ","))
	}
	if bank != "" {
		q.Set("providers", bank)
	}
	var rows []ffRow
	if err := f.get(ctx, "/rates", q, &rows); err != nil {
		return nil, err
	}
	out := make([]Rate, 0, len(rows))
	for _, r := range rows {
		code := strings.ToUpper(r.Quote)
		if !strings.EqualFold(r.Base, "USD") || !fiat[code] || code == "USD" {
			continue
		}
		out = append(out, Rate{Day: r.Date, Ccy: code, PerUSD: r.Rate})
	}
	return Clean(out), nil
}

// Recent is every currency's price since from.
func (f *Frankfurter) Recent(ctx context.Context, from time.Time) ([]Rate, error) {
	return f.rates(ctx, "", from, time.Time{}, nil)
}

// Range is the prices from..to of the codes given (all when none).
func (f *Frankfurter) Range(ctx context.Context, from, to time.Time, codes []string) ([]Rate, error) {
	return f.rates(ctx, "", from, to, codes)
}

// Official is one central bank's prices since from.
func (f *Frankfurter) Official(ctx context.Context, bank string, from time.Time, codes []string) ([]Rate, error) {
	if bank == "" {
		return nil, nil
	}
	return f.rates(ctx, bank, from, time.Time{}, codes)
}

// Providers is each bank's price of the money on the day, as Frankfurter
// blended them.
func (f *Frankfurter) Providers(ctx context.Context, day, code string) ([]Provider, error) {
	var rows []struct {
		ffRow
		Providers []struct {
			Key  string  `json:"key"`
			Date string  `json:"date"`
			Rate float64 `json:"rate"`
		} `json:"providers"`
	}
	q := url.Values{"base": {"USD"}, "quotes": {code}, "date": {day}, "expand": {"providers"}}
	if err := f.get(ctx, "/rates", q, &rows); err != nil {
		return nil, err
	}
	var out []Provider
	for _, r := range rows {
		if r.Quote != code {
			continue
		}
		for _, p := range r.Providers {
			if p.Rate > 0 {
				out = append(out, Provider{Key: p.Key, Day: p.Date, PerUSD: p.Rate})
			}
		}
	}
	return out, nil
}
