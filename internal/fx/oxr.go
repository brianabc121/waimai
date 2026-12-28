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
	"time"
)

// OXR reads Open Exchange Rates (openexchangerates.org), the paid source
// the platform may switch to (Q5): its latest prices only. The history,
// the central banks' own prices and the list of currencies still come from
// a Frankfurter: one's key pays per request, and five years of days is
// thousands of them.
type OXR struct {
	AppID  string
	Base   string // "https://openexchangerates.org/api" unless a test says
	client *http.Client
}

// NewOXR reads Open Exchange Rates with the app id.
func NewOXR(appID string) *OXR {
	return &OXR{AppID: strings.TrimSpace(appID), Base: "https://openexchangerates.org/api",
		client: &http.Client{Timeout: 30 * time.Second}}
}

// Kind is oxr.
func (o *OXR) Kind() string { return "oxr" }

// Recent is the latest prices, on the day (UTC) of their time stamp;
// ErrNoTrading when that is a Saturday or a Sunday. from is not used: one
// request an hour, about 720 a month.
func (o *OXR) Recent(ctx context.Context, _ time.Time) ([]Rate, error) {
	if o.AppID == "" {
		return nil, errors.New("open exchange rates: no app id (FX_OXR_APP_ID)")
	}
	q := url.Values{"app_id": {o.AppID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(o.Base, "/")+"/latest.json?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := o.client.Do(req)
	if err != nil {
		// the address carries the key: say only what failed
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, fmt.Errorf("open exchange rates: %v", ue.Err)
		}
		return nil, errors.New("open exchange rates: request failed")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var v struct {
		Timestamp   int64              `json:"timestamp"`
		Base        string             `json:"base"`
		Rates       map[string]float64 `json:"rates"`
		Error       bool               `json:"error"`
		Description string             `json:"description"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("open exchange rates: HTTP %d", res.StatusCode)
	}
	if res.StatusCode != http.StatusOK || v.Error {
		return nil, fmt.Errorf("open exchange rates: HTTP %d %s", res.StatusCode, v.Description)
	}
	if !strings.EqualFold(v.Base, "USD") || v.Timestamp == 0 {
		return nil, errors.New("open exchange rates: not in US dollars")
	}
	day := Day(time.Unix(v.Timestamp, 0).UTC())
	if Weekend(day) {
		return nil, ErrNoTrading
	}
	out := make([]Rate, 0, len(v.Rates))
	for code, r := range v.Rates {
		if code == "USD" {
			continue
		}
		out = append(out, Rate{Day: day, Ccy: code, PerUSD: r})
	}
	return Clean(out), nil
}
