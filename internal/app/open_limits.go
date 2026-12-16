package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The open API's limits (docs/OPEN_API_DESIGN.md §8.2): what each key and
// each merchant may call, by layer. The platform changes the defaults, or
// one merchant's or one key's, on 开放平台 → 额度规则 (Q17), without a
// release.

// OpenLimit is one layer: Rate a second (heavy: a minute; quarter: in 15
// minutes; merchant_daily: a day; concurrent: at once) and the bucket.
type OpenLimit struct {
	Rate  int `json:"rate"`
	Burst int `json:"burst"`
}

// OpenLimits are the layers of a key.
type OpenLimits struct {
	Read          OpenLimit `json:"read"`
	Write         OpenLimit `json:"write"`
	Heavy         OpenLimit `json:"heavy"`
	Quarter       OpenLimit `json:"quarter"`
	Concurrent    OpenLimit `json:"concurrent"`
	Merchant      OpenLimit `json:"merchant"`
	MerchantHeavy OpenLimit `json:"merchant_heavy"`
	MerchantDaily OpenLimit `json:"merchant_daily"`
}

// OpenLimitLayers are the layers in the order the rules page shows them.
var OpenLimitLayers = []string{"read", "write", "heavy", "quarter", "concurrent", "merchant", "merchant_heavy", "merchant_daily"}

// DefaultOpenLimits are the design's numbers (§8.2).
var DefaultOpenLimits = OpenLimits{
	Read:          OpenLimit{10, 20},
	Write:         OpenLimit{3, 10},
	Heavy:         OpenLimit{6, 6},
	Quarter:       OpenLimit{5000, 0},
	Concurrent:    OpenLimit{5, 0},
	Merchant:      OpenLimit{20, 40},
	MerchantHeavy: OpenLimit{10, 10},
	MerchantDaily: OpenLimit{100000, 0},
}

func (l *OpenLimits) layer(name string) *OpenLimit {
	switch name {
	case "read":
		return &l.Read
	case "write":
		return &l.Write
	case "heavy":
		return &l.Heavy
	case "quarter":
		return &l.Quarter
	case "concurrent":
		return &l.Concurrent
	case "merchant":
		return &l.Merchant
	case "merchant_heavy":
		return &l.MerchantHeavy
	case "merchant_daily":
		return &l.MerchantDaily
	}
	return nil
}

// Halved is a test key's: half of every layer, at least one (§8.2); a
// layer of 0 (no limit: the 15 minutes and the merchant's day) stays 0
// (review a8647ba A-9).
func (l OpenLimits) Halved() OpenLimits {
	for _, n := range OpenLimitLayers {
		p := l.layer(n)
		if p.Rate == 0 {
			continue
		}
		p.Rate = max(1, p.Rate/2)
		if p.Burst > 0 {
			p.Burst = max(1, p.Burst/2)
		}
	}
	return l
}

// PartnerLimits are a delivery platform's (§7.9, §8.2): its pushed orders
// have their own bucket, a second, and each store's a minute, apart from
// everything else it calls; the 15 minutes count everything but pushes, so
// an order is never turned away for a busy catalog.
type PartnerLimits struct {
	Push       OpenLimit `json:"push"`
	PushStore  OpenLimit `json:"push_store"`
	Calls      OpenLimit `json:"calls"`
	Quarter    OpenLimit `json:"quarter"`
	Concurrent OpenLimit `json:"concurrent"`
	// Catalog is each store's catalog reads a minute (batch 5下).
	Catalog OpenLimit `json:"catalog"`
}

// PartnerLimitLayers are a partner's layers; push, push_store, calls and
// catalog are also the defaults' (quarter and concurrent there are a key's).
var PartnerLimitLayers = []string{"push", "push_store", "calls", "quarter", "concurrent", "catalog"}

// partnerOnlyLayers are the layers only partners have.
var partnerOnlyLayers = []string{"push", "push_store", "calls", "catalog"}

// DefaultPartnerLimits are the design's numbers (§8.2).
var DefaultPartnerLimits = PartnerLimits{
	Push:       OpenLimit{30, 60},
	PushStore:  OpenLimit{30, 30},
	Calls:      OpenLimit{20, 40},
	Quarter:    OpenLimit{20000, 0},
	Concurrent: OpenLimit{20, 0},
	Catalog:    OpenLimit{1, 1},
}

func (l *PartnerLimits) layer(name string) *OpenLimit {
	switch name {
	case "push":
		return &l.Push
	case "push_store":
		return &l.PushStore
	case "calls":
		return &l.Calls
	case "quarter":
		return &l.Quarter
	case "concurrent":
		return &l.Concurrent
	case "catalog":
		return &l.Catalog
	}
	return nil
}

// Halved is a test partner's: half of every layer, at least one; 0 (no
// limit: the 15 minutes) stays 0.
func (l PartnerLimits) Halved() PartnerLimits {
	for _, n := range PartnerLimitLayers {
		p := l.layer(n)
		if p.Rate == 0 {
			continue
		}
		p.Rate = max(1, p.Rate/2)
		if p.Burst > 0 {
			p.Burst = max(1, p.Burst/2)
		}
	}
	return l
}

// OpenLimitRule is one line of the rules page.
type OpenLimitRule struct {
	Scope     string    `json:"scope"`
	ScopeID   int64     `json:"scope_id"`
	Layer     string    `json:"layer"`
	Rate      int       `json:"rate"`
	Burst     int       `json:"burst"`
	Note      string    `json:"note"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
	// Name is the merchant's or the key's, for the page.
	Name string `json:"name"`
}

// OpenLimitTable is every rule, read at once.
type OpenLimitTable struct {
	Defaults        OpenLimits
	PartnerDefaults PartnerLimits
	merchant        map[int64]map[string]OpenLimit
	key             map[int64]map[string]OpenLimit
	partner         map[int64]map[string]OpenLimit
}

// For is what a key of a merchant may do: the key's own rules over the
// merchant's over the defaults.
func (t *OpenLimitTable) For(keyID, merchantID int64) OpenLimits {
	out := t.Defaults
	for _, m := range []map[string]OpenLimit{t.merchant[merchantID], t.key[keyID]} {
		for n, v := range m {
			if p := out.layer(n); p != nil {
				*p = v
			}
		}
	}
	return out
}

// PartnerDefaultsOr is the partners' defaults, the design's until a table
// with them was read.
func (t *OpenLimitTable) PartnerDefaultsOr() PartnerLimits {
	if t.PartnerDefaults == (PartnerLimits{}) {
		return DefaultPartnerLimits
	}
	return t.PartnerDefaults
}

// ForPartner is what a partner may do: its own rules over the defaults.
func (t *OpenLimitTable) ForPartner(partnerID int64) PartnerLimits {
	out := t.PartnerDefaultsOr()
	for n, v := range t.partner[partnerID] {
		if p := out.layer(n); p != nil {
			*p = v
		}
	}
	return out
}

// OpenLimitRules reads every rule.
func (a *App) OpenLimitRules(ctx context.Context) ([]OpenLimitRule, error) {
	rows, err := a.DB.Query(ctx, `SELECT r.scope, r.scope_id, r.layer, r.rate, r.burst, r.note,
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = r.updated_by), ''), r.updated_at,
		CASE r.scope WHEN 'merchant' THEN COALESCE((SELECT m.name FROM merchants m WHERE m.id = r.scope_id), '')
			WHEN 'key' THEN COALESCE((SELECT m.name || ' · ' || k.name FROM api_keys k JOIN merchants m ON m.id = k.merchant_id
				WHERE k.id = r.scope_id), '')
			WHEN 'partner' THEN COALESCE((SELECT p.name FROM open_partners p WHERE p.id = r.scope_id), '')
			ELSE '' END
		FROM api_limit_rules r ORDER BY r.scope, r.scope_id, r.layer`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpenLimitRule{}
	for rows.Next() {
		var r OpenLimitRule
		if err := rows.Scan(&r.Scope, &r.ScopeID, &r.Layer, &r.Rate, &r.Burst, &r.Note, &r.UpdatedBy, &r.UpdatedAt, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// OpenLimitTable reads the rules into a table.
func (a *App) OpenLimitTable(ctx context.Context) (*OpenLimitTable, error) {
	rules, err := a.OpenLimitRules(ctx)
	if err != nil {
		return nil, err
	}
	t := &OpenLimitTable{Defaults: DefaultOpenLimits, PartnerDefaults: DefaultPartnerLimits, merchant: map[int64]map[string]OpenLimit{},
		key: map[int64]map[string]OpenLimit{}, partner: map[int64]map[string]OpenLimit{}}
	for _, r := range rules {
		v := OpenLimit{r.Rate, r.Burst}
		switch r.Scope {
		case "default":
			if slices.Contains(partnerOnlyLayers, r.Layer) {
				*t.PartnerDefaults.layer(r.Layer) = v
			} else if p := t.Defaults.layer(r.Layer); p != nil {
				*p = v
			}
		case "partner":
			if t.partner[r.ScopeID] == nil {
				t.partner[r.ScopeID] = map[string]OpenLimit{}
			}
			t.partner[r.ScopeID][r.Layer] = v
		case "merchant":
			if t.merchant[r.ScopeID] == nil {
				t.merchant[r.ScopeID] = map[string]OpenLimit{}
			}
			t.merchant[r.ScopeID][r.Layer] = v
		case "key":
			if t.key[r.ScopeID] == nil {
				t.key[r.ScopeID] = map[string]OpenLimit{}
			}
			t.key[r.ScopeID][r.Layer] = v
		}
	}
	return t, nil
}

// SaveOpenLimitRule sets one layer of the defaults, a merchant or a key;
// removed, the layer goes back to what is above it. The platform's log keeps
// who changed what (an actor of 0 is a test or a tool).
func (a *App) SaveOpenLimitRule(ctx context.Context, actor AdminActor, r OpenLimitRule, remove bool) error {
	layers := OpenLimitLayers
	switch r.Scope {
	case "default":
		layers = append(slices.Clone(OpenLimitLayers), partnerOnlyLayers...)
	case "partner":
		layers = PartnerLimitLayers
	case "merchant", "key":
	default:
		return ErrValidation("unknown scope or layer")
	}
	if !slices.Contains(layers, r.Layer) {
		return ErrValidation("unknown scope or layer")
	}
	if r.Scope == "default" {
		r.ScopeID = 0
	} else {
		var ok bool
		q := `SELECT EXISTS (SELECT 1 FROM merchants WHERE id=$1)`
		switch r.Scope {
		case "key":
			q = `SELECT EXISTS (SELECT 1 FROM api_keys WHERE id=$1)`
		case "partner":
			q = `SELECT EXISTS (SELECT 1 FROM open_partners WHERE id=$1)`
		}
		if err := a.DB.QueryRow(ctx, q, r.ScopeID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
	}
	logged := func(tx pgx.Tx, action string) error {
		if actor.ID == 0 {
			return nil
		}
		return adminAudit(ctx, tx, actor, action, "api_limit_rule", r.ScopeID,
			map[string]any{"scope": r.Scope, "layer": r.Layer, "rate": r.Rate, "burst": r.Burst, "note": r.Note})
	}
	if remove {
		return a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM api_limit_rules WHERE scope=$1 AND scope_id=$2 AND layer=$3`, r.Scope, r.ScopeID,
				r.Layer); err != nil {
				return err
			}
			return logged(tx, "open_limit.removed")
		})
	}
	r.Note = strings.TrimSpace(r.Note)
	if utf8.RuneCountInString(r.Note) > 200 {
		return ErrValidation("the note is at most 200 characters")
	}
	if r.Rate < 0 || r.Burst < 0 || r.Rate > 1_000_000_000 || r.Burst > 1_000_000 {
		return Err(http.StatusUnprocessableEntity, "VALIDATION", "the numbers are out of range")
	}
	switch r.Layer {
	case "concurrent":
		// 0 at a time would be one at a time: say so (review a8647ba A-9);
		// the 15 minutes and the merchant's day take 0 for no limit
		if r.Rate < 1 {
			return Err(http.StatusUnprocessableEntity, "VALIDATION", "at least one at a time; pause the key to stop it")
		}
		r.Burst = 0
	case "read", "write", "heavy", "merchant", "merchant_heavy", "push", "push_store", "calls", "catalog":
		// a key to be stopped is paused, not given a rate of nothing
		if r.Rate < 1 {
			return Err(http.StatusUnprocessableEntity, "VALIDATION", "at least one call; pause the key to stop it")
		}
		// a bucket smaller than one call a time would refuse everything
		if r.Burst < 1 {
			r.Burst = max(1, r.Rate)
		}
	default:
		r.Burst = 0
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO api_limit_rules (scope, scope_id, layer, rate, burst, note, updated_by, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7::bigint, 0),now()) ON CONFLICT (scope, scope_id, layer) DO UPDATE SET rate=excluded.rate,
			burst=excluded.burst, note=excluded.note, updated_by=excluded.updated_by, updated_at=now()`,
			r.Scope, r.ScopeID, r.Layer, r.Rate, r.Burst, r.Note, actor.ID); err != nil {
			return err
		}
		return logged(tx, "open_limit.saved")
	})
}
