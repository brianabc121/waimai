package app

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// The assistant of a parcel store (集运, docs/PARCEL_DESIGN.md §8, §18)
// looks up the store's lines, what may not be sent and how long parcels are
// kept, so that it answers "can I send a battery", "how many days to the
// Philippines" from what the store's page says, never from a guess.

// assistParcelFacts is what the store's facts say of its parcels.
type assistParcelFacts struct {
	Lines []assistParcelLine `json:"lines"`
	// NotSent are what no line takes (the platform's table for the store's
	// country and the store's own); OnlySomeLines what only the lines that
	// take that kind of goods carry.
	NotSent       []string `json:"not_sent"`
	OnlySomeLines []string `json:"only_on_lines_taking_it"`
	Storage       string   `json:"storage"`
	ReturnFee     string   `json:"return_to_seller_fee,omitempty"`
	ClaimDays     int      `json:"claim_within_days"`
}

// assistParcelLine is one line on sale.
type assistParcelLine struct {
	Name    string   `json:"name"`
	Mode    string   `json:"mode"`
	Days    string   `json:"days_promised"`
	Real    string   `json:"days_last_90_days,omitempty"`
	Takes   []string `json:"goods_taken"`
	Prices  []string `json:"example_prices"`
	NeedsID bool     `json:"needs_receiver_id,omitempty"`
	TaxIn   bool     `json:"tax_included,omitempty"`
	Next    string   `json:"next_departure,omitempty"`
}

// assistParcelFactsOf reads a parcel store's facts; nil for a store that
// takes no parcels.
func (a *App) assistParcelFactsOf(ctx context.Context, b *Branch) (*assistParcelFacts, error) {
	if !b.SellsParcel() {
		return nil, nil
	}
	s, err := parcelSettings(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	lines, err := linesOf(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, err
	}
	if err := customerLines(ctx, a.DB, b.ID, lines, time.Now()); err != nil {
		return nil, err
	}
	rules, err := parcelRuleSet(ctx, a.DB, b.CountryCode, b.ID)
	if err != nil {
		return nil, err
	}
	money := func(v int64) string { return offerMoney(v, b.Currency) }
	f := &assistParcelFacts{Lines: []assistParcelLine{}, NotSent: []string{}, OnlySomeLines: []string{}, ClaimDays: s.ClaimDays}
	for _, l := range lines {
		x := assistParcelLine{Name: l.Name, Mode: l.Mode, Days: fmt.Sprintf("%d–%d", l.DaysMin, l.DaysMax), Takes: l.Goods,
			Prices: []string{}, NeedsID: l.NeedsID, TaxIn: l.TaxIncluded}
		if st := l.Stats; st != nil && st.Median != nil && st.OnTime != nil {
			x.Real = fmt.Sprintf("median %s days, on time %d%% (%d shipments)", strconv.FormatFloat(*st.Median, 'f', -1, 64),
				*st.OnTime, st.Count)
		}
		for _, r := range l.Refs {
			if r.G > 0 {
				x.Prices = append(x.Prices, fmt.Sprintf("%s kg: %s", strconv.FormatFloat(float64(r.G)/1000, 'f', -1, 64), money(r.Total)))
			} else {
				x.Prices = append(x.Prices, fmt.Sprintf("%s m³: %s", strconv.FormatFloat(float64(r.CC)/1e6, 'f', -1, 64), money(r.Total)))
			}
		}
		if l.Next != nil {
			x.Next = l.Next.On
		}
		f.Lines = append(f.Lines, x)
	}
	for _, r := range append(rules.Ban, rules.Store...) {
		f.NotSent = append(f.NotSent, ruleWords(r))
	}
	for _, r := range rules.Limit {
		f.OnlySomeLines = append(f.OnlySomeLines, ruleWords(r)+" ["+r.Goods+"]")
	}
	f.Storage = fmt.Sprintf("free %d days, then %s a parcel a day, kept at most %d days", s.FreeDays, money(s.PerDay), s.MaxDays)
	if s.ReturnFee > 0 {
		f.ReturnFee = money(s.ReturnFee) + " a parcel"
	}
	return f, nil
}

func ruleWords(r ParcelRuleItem) string {
	w := r.Name
	if r.NameEn != "" {
		w += " / " + r.NameEn
	}
	if r.Note != "" {
		w += " (" + r.Note + ")"
	}
	return w
}

// parcelAmounts are the amounts a parcel store's facts name: the assistant
// may say them.
func (f *assistParcelFacts) amounts() []string {
	out := []string{f.Storage, f.ReturnFee}
	for _, l := range f.Lines {
		out = append(out, l.Prices...)
	}
	return out
}
