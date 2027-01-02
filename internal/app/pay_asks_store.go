package app

// 让 TA 帮忙付款, the store's and the platform's side (docs/PAY_FOR_ME_DESIGN.md
// §7, §15.2): what the store reads of an order a friend pays or paid, and the
// platform's rules for asking (DF14, DF15) and the countries it is off in.

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// DeskPayAsk is how a friend of the customer pays or paid an order, as the
// store reads it (§7).
type DeskPayAsk struct {
	// Status: waiting (the order waits for somebody to pay it, unseen: DF3),
	// asking (paid at the door unless somebody does: DF4), paying (somebody
	// began to), checking (their transfer waits for the store), paid
	Status string `json:"status"`
	Timing string `json:"timing"` // first, later
	// Payer is who pays or paid it, by their name here, and the phone with
	// its middle hidden: whom the money goes back to (DF12)
	Payer      string `json:"payer,omitempty"`
	PayerPhone string `json:"payer_phone,omitempty"`
	// Amount is what they pay or paid; How: credit or transfer
	Amount int64  `json:"amount"`
	How    string `json:"how,omitempty"`
	// ExpiresAt, until when the order waits; HoldUntil, until when the one
	// paying has it to themselves
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	HoldUntil *time.Time `json:"hold_until,omitempty"`
	PaidAt    *time.Time `json:"paid_at,omitempty"`
	// Claim is the transfer they said they made, while the store looks at
	// it and once it came
	Claim *PayClaim `json:"claim,omitempty"`
	// Closed: the order was closed before the transfer was looked at: what
	// came goes back, all of it (DF-S6)
	Closed bool `json:"closed,omitempty"`
}

// payerName is a friend who pays an order as the store reads them: their name
// here, or their phone with its middle hidden when they have none.
func payerName(nickname, phone string) string {
	if nickname = strings.TrimSpace(nickname); nickname != "" || phone == "" {
		return nickname
	}
	return maskPhone(phone)
}

// deskPayAsks writes on the store's orders how a friend pays or paid them.
// The customer's page never has it.
func deskPayAsks(ctx context.Context, q Querier, orders ...*Order) error {
	byID := map[int64]*Order{}
	ids := []int64{}
	for _, o := range orders {
		if o.Kind == "goods" && (o.ServiceType == "delivery" || o.ServiceType == "pickup") {
			byID[o.ID] = o
			ids = append(ids, o.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// of an order the asking that was paid; else the open one; else one that
	// is over whose transfer the store has not looked at
	return rowsEach(ctx, q, `SELECT DISTINCT ON (p.order_id) p.order_id, p.timing, p.status, COALESCE(p.paid_how, ''), COALESCE(p.paid_amount, 0), p.expires_at,
			CASE WHEN p.hold_until > clock_timestamp() THEN p.hold_until END, p.paid_at, o.total, o.awaiting_payer, o.acceptance_status IN ('rejected','cancelled'),
			COALESCE(w.nickname, ''), COALESCE(w.phone, ''),
			c.id, c.channel_id, c.method, c.amount, c.ref, COALESCE(c.file_id, 0), c.status, c.created_at, c.decided_at
		FROM pay_asks p JOIN orders o ON o.id = p.order_id
		LEFT JOIN LATERAL (SELECT * FROM order_pay_claims c WHERE c.order_id = p.order_id
			AND CASE WHEN p.paid_by IS NULL THEN c.status = 'submitted' ELSE c.id = p.claim_id END ORDER BY c.id DESC LIMIT 1) c ON true
		LEFT JOIN customers w ON w.id = COALESCE(p.paid_by, c.customer_id, CASE WHEN p.status = 'open' AND p.hold_until > clock_timestamp() THEN p.holder_id END)
		WHERE p.order_id = ANY($1) AND (p.paid_by IS NOT NULL OR p.status = 'open' OR c.id IS NOT NULL)
		ORDER BY p.order_id, p.paid_by IS NULL, p.status <> 'open', p.id DESC`, []any{ids}, func(r pgx.Rows) error {
		var id, paid, due int64
		var status, phone string
		var waits bool
		var d DeskPayAsk
		var c struct {
			id, channel, amount, file *int64
			method, ref, status       *string
			at, decided               *time.Time
		}
		if err := r.Scan(&id, &d.Timing, &status, &d.How, &paid, &d.ExpiresAt, &d.HoldUntil, &d.PaidAt, &due, &waits, &d.Closed, &d.Payer, &phone,
			&c.id, &c.channel, &c.method, &c.amount, &c.ref, &c.file, &c.status, &c.at, &c.decided); err != nil {
			return err
		}
		if c.id != nil {
			d.Claim = &PayClaim{ID: *c.id, ChannelID: *c.channel, Method: *c.method, Amount: *c.amount, Ref: *c.ref, FileID: *c.file, Status: *c.status,
				CreatedAt: *c.at, DecidedAt: c.decided}
		}
		d.Amount = due
		switch {
		case d.PaidAt != nil:
			d.Status, d.Amount, d.Closed = "paid", paid, false
		case d.Claim != nil:
			d.Status, d.Amount, d.How = "checking", d.Claim.Amount, "transfer"
		case d.HoldUntil != nil:
			d.Status = "paying"
		case waits:
			d.Status = "waiting"
		default:
			d.Status = "asking"
		}
		if d.Status != "waiting" && !waits {
			d.ExpiresAt = nil
		}
		if d.Payer = payerName(d.Payer, phone); phone != "" {
			d.PayerPhone = maskPhone(phone)
		}
		byID[id].PayAsk = &d
		return nil
	})
}

// DeskOrder is an order as the store opens it: with its customer's failed
// deliveries and how a friend pays it.
func (a *App) DeskOrder(ctx context.Context, orderID int64) (*Order, error) {
	o, err := a.GetOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if err := a.FailRecords(ctx, o); err != nil {
		return nil, err
	}
	return o, deskPayAsks(ctx, a.DB, o)
}

// ---- reporting who asks ----

// ReportPayAsk is one who was asked to pay saying that the asking is a cheat
// or pesters them. It is a report on the person who asks, in the community's
// queue with what they asked for; the platform warns or silences them there,
// and one it silenced asks nobody (payAskMay).
func (a *App) ReportPayAsk(ctx context.Context, code string, customerID int64, in ReportIn) error {
	if in.Note = strings.TrimSpace(in.Note); utf8.RuneCountInString(in.Note) > 300 {
		return ErrValidation("the note is at most 300 characters")
	}
	var store, said, currency string
	var amount int64
	if err := a.DB.QueryRow(ctx, `SELECT p.customer_id, b.name, p.note, COALESCE(p.paid_amount, o.total), o.currency
		FROM pay_asks p JOIN orders o ON o.id = p.order_id JOIN branches b ON b.id = p.branch_id WHERE p.code=$1`, payAskCode(code)).
		Scan(&in.person, &store, &said, &amount, &currency); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	about := "付款申请 · " + store + " · " + fmtMoney(amount, currency)
	if said != "" {
		about += " · 留言：" + said
	}
	if in.Note != "" {
		about += "\n" + in.Note
	}
	in.Kind, in.Note = "person", firstRunes(about, 500)
	return a.Report(ctx, Reporter{CustomerID: customerID}, in)
}

// ---- the platform's rules ----

// PayAskSettings are the platform's rules for asking a friend to pay: how
// often (DF14, DF15), and the countries whose stores do not take it.
type PayAskSettings struct {
	Rules        PayAskRules `json:"rules"`
	CountriesOff []string    `json:"countries_off"`
	// Countries: where it was asked in the last 30 days, and what came of it
	Countries []PayAskCountry `json:"countries"`
}

// PayAskCountry is what a country's customers asked in the last 30 days.
type PayAskCountry struct {
	Country string `json:"country"`
	Asked   int    `json:"asked"`
	// Paid: from a balance, or by a transfer that came
	Credit   int `json:"credit"`
	Transfer int `json:"transfer"`
	Expired  int `json:"expired"`
}

func (r PayAskRules) check() error {
	in := func(n, lo, hi int) bool { return n >= lo && n <= hi }
	switch {
	case !in(r.Open, 1, 20):
		return ErrValidation("open is 1 to 20")
	case !in(r.Day, 1, 50):
		return ErrValidation("day is 1 to 50")
	case !in(r.NewDay, 0, r.Day):
		return ErrValidation("new_day is 0 to day")
	case !in(r.NewDays, 0, 90):
		return ErrValidation("new_days is 0 to 90")
	case !in(r.Expired, 1, 20):
		return ErrValidation("expired is 1 to 20")
	case !in(r.ToOne, 1, 20):
		return ErrValidation("to_one is 1 to 20")
	}
	return nil
}

func readPayAskSettings(ctx context.Context, q Querier) (*PayAskSettings, error) {
	s := PayAskSettings{Rules: defaultPayAskRules(), CountriesOff: []string{}, Countries: []PayAskCountry{}}
	var raw []byte
	err := q.QueryRow(ctx, `SELECT rules, countries_off FROM pay_ask_settings`).Scan(&raw, &s.CountriesOff)
	if isNoRows(err) {
		return &s, nil
	} else if err != nil {
		return nil, err
	}
	return &s, json.Unmarshal(raw, &s.Rules) // saved numbers over the defaults
}

// PayAskSettingsOf is the platform's page of it.
func (a *App) PayAskSettingsOf(ctx context.Context) (*PayAskSettings, error) {
	s, err := readPayAskSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	return s, rowsEach(ctx, a.DB, `SELECT b.country_code, count(*)::int, count(*) FILTER (WHERE p.paid_how = 'credit')::int,
			count(*) FILTER (WHERE p.paid_how = 'transfer')::int, count(*) FILTER (WHERE p.status = 'expired')::int
		FROM pay_asks p JOIN branches b ON b.id = p.branch_id
		WHERE p.created_at > now() - interval '30 days' AND b.country_code <> '' GROUP BY 1 ORDER BY 2 DESC, 1`, nil, func(r pgx.Rows) error {
		var c PayAskCountry
		if err := r.Scan(&c.Country, &c.Asked, &c.Credit, &c.Transfer, &c.Expired); err != nil {
			return err
		}
		s.Countries = append(s.Countries, c)
		return nil
	})
}

// SavePayAskSettings keeps the platform's rules. What is asked already goes
// on as it is, as with a store that turns it off (GJ7).
func (a *App) SavePayAskSettings(ctx context.Context, actor AdminActor, in PayAskSettings) (*PayAskSettings, error) {
	if err := in.Rules.check(); err != nil {
		return nil, err
	}
	off := []string{}
	for _, c := range in.CountriesOff {
		if !countryRe.MatchString(c) {
			return nil, ErrValidation("countries_off are two-letter codes")
		}
		off = append(off, c)
	}
	slices.Sort(off)
	off = slices.Compact(off)
	rules, err := json.Marshal(in.Rules)
	if err != nil {
		return nil, err
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO pay_ask_settings (id, rules, countries_off, updated_at, updated_by) VALUES (true, $1, $2, now(), $3)
			ON CONFLICT (id) DO UPDATE SET rules=$1, countries_off=$2, updated_at=now(), updated_by=$3`, rules, off, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "pay_ask.settings", "pay_ask_settings", 0, map[string]any{"rules": in.Rules, "countries_off": off})
	}); err != nil {
		return nil, err
	}
	return a.PayAskSettingsOf(ctx)
}
