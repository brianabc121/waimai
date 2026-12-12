package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's top-up offers beyond the sample (B-S43 in
// balance_check_test.go; docs/CHAIN_DESIGN.md §24.18, rule W52): the stores'
// own offers stop when the wallets go together and cannot start again; who
// may set the head office's; they are on at every store; "first top-up
// only" counts at every store; a top-up waiting by an offer of the other
// wallet is called off and cannot be paid; the check catches a top-up in the
// wrong wallet.
func TestHQStored(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	w := newWalletChain(t)
	c, boss := w.chain, w.boss
	makati, bgc, ortigas := w.makati, w.bgc, w.ortigas
	owner := w.owner

	// D topped up at Makati by Makati's own offer; W waits at Makati's counter
	custD, _ := customer(t)
	w.topup(t, makati, custD, app.TopupInput{TierID: w.tiers[makati][20000]})
	custW, _ := customer(t)
	waiting, err := a.CreateTopup(ctx, w.slugOf(t, makati), custW, app.TopupInput{TierID: w.tiers[makati][20000]})
	noErr(t, err)

	// while each store keeps its own wallet the head office sets no offers
	p, err := a.HQStoredOf(ctx, boss)
	noErr(t, err)
	if len(p.Currencies) != 1 || p.Currencies[0].Mode != "store" || p.Currencies[0].Stores != 3 || !p.Currencies[0].Enabled ||
		len(p.Currencies[0].Campaigns) != 0 {
		t.Fatalf("the head office's offers page, each store its own wallet: %+v", p)
	}
	in := app.StoredCampaignInput{Name: "总部充1000送100", Tiers: []app.StoredTierInput{{Pay: 100000, Bonus: 10000},
		{Pay: 50000, Bonus: 3000, FirstOnly: true}}}
	_, err = a.HQSaveStoredCampaign(ctx, boss, c.boss, "PHP", 0, in)
	wantCode(t, err, "HQ_STORED_MODE")
	wantCode(t, a.HQAcceptStoredTerms(ctx, boss, c.boss, "PHP"), "HQ_STORED_MODE")

	// together: the stores' own offers stop, W's top-up is called off
	_, err = a.HQSetWallet(ctx, boss, c.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	for _, id := range []int64{makati, bgc} {
		ov, err := a.StoredOverview(ctx, id)
		noErr(t, err)
		if !ov.HQ || ov.TermsAt != nil || len(ov.HQCampaigns) != 0 || len(ov.Campaigns) != 1 || ov.Campaigns[0].Status != "paused" {
			t.Fatalf("store %d's offers after the wallets went together: %+v", id, ov)
		}
		var why string
		noErr(t, a.DB.QueryRow(ctx, `SELECT detail->>'why' FROM audit_logs WHERE branch_id=$1 AND action='stored.campaign_paused'
			ORDER BY id DESC LIMIT 1`, id).Scan(&why))
		if why != "hq_wallet_chain" {
			t.Fatalf("store %d: why its offer stopped: %q", id, why)
		}
	}
	_, err = a.ConfirmTopup(ctx, makati, waiting.ID, app.TopupConfirm{PayType: "cash"}, owner[makati])
	wantCode(t, err, "TOPUP_NOT_PENDING")
	// one started by Makati's offer in the same moment is not paid into the shared wallet
	_, err = a.DB.Exec(ctx, `UPDATE topups SET status='pending' WHERE id=$1`, waiting.ID)
	noErr(t, err)
	_, err = a.ConfirmTopup(ctx, makati, waiting.ID, app.TopupConfirm{PayType: "cash"}, owner[makati])
	wantCode(t, err, "STORED_CAMPAIGN_GONE")
	_, err = a.DB.Exec(ctx, `UPDATE topups SET status='cancelled' WHERE id=$1`, waiting.ID)
	noErr(t, err)
	// a store cannot start its own again, and has none on
	ov, err := a.StoredOverview(ctx, makati)
	noErr(t, err)
	wantCode(t, a.SetStoredCampaignStatus(ctx, makati, ov.Campaigns[0].ID, "active", owner[makati]), "HQ_STORED")
	_, err = a.SaveStoredCampaign(ctx, ortigas, 0, app.StoredCampaignInput{Name: "Ortigas", Tiers: []app.StoredTierInput{{Pay: 10000}}},
		owner[ortigas])
	wantCode(t, err, "HQ_STORED")
	_, err = a.CreateTopup(ctx, w.slugOf(t, bgc), custW, app.TopupInput{Amount: 10000})
	wantCode(t, err, "STORED_NO_CAMPAIGN")

	// ---- who may ----
	roles, err := a.ListHQRoles(ctx, boss)
	noErr(t, err)
	admin := &app.HQScope{MerchantID: c.mid, Role: app.HQAdmin, Perms: roles.Default, All: true}
	area := &app.HQScope{MerchantID: c.mid, Role: app.HQArea, Perms: []string{app.PermHQStaff, app.PermHQFinance}, Branches: []int64{bgc}}
	part := &app.HQScope{MerchantID: c.mid, Role: app.HQAdmin, Perms: roles.Default, Branches: []int64{makati, bgc}}
	platform := &app.HQScope{MerchantID: c.mid, Role: app.HQBoss, Perms: app.HQPermCatalog, All: true, ReadOnly: true}
	_, err = a.HQStoredOf(ctx, area)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.HQStoredOf(ctx, platform)
	noErr(t, err)
	for _, s := range []*app.HQScope{area, part, platform} {
		_, err = a.HQSaveStoredCampaign(ctx, s, c.boss, "PHP", 0, in)
		wantCode(t, err, "FORBIDDEN")
	}
	// the boss agrees to the terms; the administrator may then set the offers
	_, err = a.HQSaveStoredCampaign(ctx, admin, c.boss, "PHP", 0, in)
	wantCode(t, err, "STORED_TERMS")
	wantCode(t, a.HQAcceptStoredTerms(ctx, admin, c.boss, "PHP"), "FORBIDDEN")
	noErr(t, a.HQAcceptStoredTerms(ctx, boss, c.boss, "PHP"))
	withBrand := in
	withBrand.BrandIDs = []int64{1}
	_, err = a.HQSaveStoredCampaign(ctx, admin, c.boss, "PHP", 0, withBrand)
	wantCode(t, err, "VALIDATION")
	_, err = a.HQSaveStoredCampaign(ctx, admin, c.boss, "USD", 0, in)
	wantCode(t, err, "VALIDATION")
	camp, err := a.HQSaveStoredCampaign(ctx, admin, c.boss, "PHP", 0, in)
	noErr(t, err)
	_, err = a.HQSaveStoredCampaign(ctx, admin, c.boss, "PHP", 0, app.StoredCampaignInput{Name: "另一个", Tiers: []app.StoredTierInput{{Pay: 10000}}})
	wantCode(t, err, "STORED_CAMPAIGN_OVERLAP")

	// ---- on at every store ----
	for _, id := range []int64{makati, bgc, ortigas} {
		of, err := a.StoredOffers(ctx, w.slugOf(t, id), custD)
		noErr(t, err)
		if of.Campaign == nil || of.Campaign.ID != camp || len(of.Campaign.Tiers) != 2 || of.Chain == nil {
			t.Fatalf("store %d's offers: %+v", id, of)
		}
		// D topped up at Makati before the wallets went together: no first top-up anywhere
		if of.Campaign.Tiers[0].Closed != "" || of.Campaign.Tiers[1].Closed != "first_only" {
			t.Fatalf("store %d: D's tiers %+v", id, of.Campaign.Tiers)
		}
		ov, err := a.StoredOverview(ctx, id)
		noErr(t, err)
		if !ov.HQ || ov.TermsAt == nil || len(ov.HQCampaigns) != 1 || ov.HQCampaigns[0].ID != camp {
			t.Fatalf("store %d's offers page: %+v", id, ov)
		}
	}
	var tiers []int64
	p, err = a.HQStoredOf(ctx, boss)
	noErr(t, err)
	for _, tr := range p.Currencies[0].Campaigns[0].Tiers {
		tiers = append(tiers, tr.ID)
	}
	_, err = a.CreateTopup(ctx, w.slugOf(t, bgc), custD, app.TopupInput{TierID: tiers[1]})
	wantCode(t, err, "STORED_TIER_CLOSED")
	// a store's own tier is not on
	_, err = a.CreateTopup(ctx, w.slugOf(t, makati), custW, app.TopupInput{TierID: w.tiers[makati][100000]})
	wantCode(t, err, "STORED_TIER_GONE")
	// W takes the first-top-up tier at Ortigas; it is then closed at every store
	tp := w.topup(t, ortigas, custW, app.TopupInput{TierID: tiers[1]})
	if tp.Pay != 50000 || tp.Bonus != 3000 {
		t.Fatalf("W's top-up: %+v", tp)
	}
	of, err := a.StoredOffers(ctx, w.slugOf(t, makati), custW)
	noErr(t, err)
	if of.Balance.Principal != 50000 || of.Balance.Bonus != 3000 || of.Campaign.Tiers[1].Closed != "first_only" {
		t.Fatalf("W at Makati after the top-up at Ortigas: %+v %+v", of.Balance, of.Campaign.Tiers)
	}

	// paused: no offer anywhere
	wantCode(t, a.HQSetStoredCampaignStatus(ctx, part, c.boss, camp, "paused"), "FORBIDDEN")
	noErr(t, a.HQSetStoredCampaignStatus(ctx, admin, c.boss, camp, "paused"))
	_, err = a.CreateTopup(ctx, w.slugOf(t, bgc), custW, app.TopupInput{TierID: tiers[0]})
	wantCode(t, err, "STORED_NO_CAMPAIGN")
	noErr(t, a.HQSetStoredCampaignStatus(ctx, admin, c.boss, camp, "active"))
	walletClean(t)

	// ---- the check catches a top-up in the wrong wallet (W52) ----
	// W's top-up said to be by an offer of Ortigas's own
	var storeCamp int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO stored_campaigns (branch_id, name, status) VALUES ($1, 'x', 'paused') RETURNING id`,
		ortigas).Scan(&storeCamp))
	tamper(t, `UPDATE topups SET campaign_id=$2 WHERE id=$1`, tp.ID, storeCamp)
	bad, err := a.CheckWallet(ctx)
	noErr(t, err)
	if !slices.ContainsFunc(bad, func(b string) bool { return strings.HasPrefix(b, "W52") }) {
		t.Fatalf("W52 not caught: %v", bad)
	}
	tamper(t, `UPDATE topups SET campaign_id=$2 WHERE id=$1`, tp.ID, camp)
	walletClean(t)
}

// Apart again: a top-up waiting by the head office's offer is called off,
// the head office's offers are off, a store starts its own again.
func TestHQStoredBack(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	w := newWalletChain(t)
	_, err := a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "chain", uniq("w"))
	noErr(t, err)
	camp, plan := w.hqPlan(t, app.StoredCampaignInput{Name: "总部充500送50", Tiers: []app.StoredTierInput{{Pay: 50000, Bonus: 5000}}})
	cust, _ := customer(t)
	waiting, err := a.CreateTopup(ctx, w.slugOf(t, w.bgc), cust, app.TopupInput{TierID: plan[50000]})
	noErr(t, err)
	_, err = a.HQSetWallet(ctx, w.boss, w.chain.boss, "PHP", "store", uniq("w"))
	noErr(t, err)
	_, err = a.ConfirmTopup(ctx, w.bgc, waiting.ID, app.TopupConfirm{PayType: "cash"}, w.owner[w.bgc])
	wantCode(t, err, "TOPUP_NOT_PENDING")
	// started by the head office's offer in the same moment: not paid into the store's wallet
	_, err = a.DB.Exec(ctx, `UPDATE topups SET status='pending' WHERE id=$1`, waiting.ID)
	noErr(t, err)
	_, err = a.ConfirmTopup(ctx, w.bgc, waiting.ID, app.TopupConfirm{PayType: "cash"}, w.owner[w.bgc])
	wantCode(t, err, "STORED_CAMPAIGN_GONE")
	_, err = a.DB.Exec(ctx, `UPDATE topups SET status='cancelled' WHERE id=$1`, waiting.ID)
	noErr(t, err)
	_, err = a.CreateTopup(ctx, w.slugOf(t, w.bgc), cust, app.TopupInput{TierID: plan[50000]})
	wantCode(t, err, "STORED_NO_CAMPAIGN")
	p, err := a.HQStoredOf(ctx, w.boss)
	noErr(t, err)
	if p.Currencies[0].Mode != "store" || len(p.Currencies[0].Campaigns) != 1 || p.Currencies[0].Campaigns[0].ID != camp {
		t.Fatalf("the head office's page apart again: %+v", p)
	}
	_, err = a.HQSaveStoredCampaign(ctx, w.boss, w.chain.boss, "PHP", camp, app.StoredCampaignInput{Name: "x",
		Tiers: []app.StoredTierInput{{Pay: 50000}}})
	wantCode(t, err, "HQ_STORED_MODE")
	if ov, err := a.StoredOverview(ctx, w.bgc); err != nil || ov.HQ || len(ov.HQCampaigns) != 0 {
		t.Fatalf("BGC's own offers again: %+v %v", ov, err)
	}
	ov, err := a.StoredOverview(ctx, w.bgc)
	noErr(t, err)
	noErr(t, a.SetStoredCampaignStatus(ctx, w.bgc, ov.Campaigns[0].ID, "active", w.owner[w.bgc]))
	w.topup(t, w.bgc, cust, app.TopupInput{TierID: w.tiers[w.bgc][50000]})
	if h := held(t, cust, w.bgc); h["stored_principal"] != 50000 || h["stored_bonus"] != 5000 {
		t.Fatalf("the top-up at BGC's own offer: %+v", h)
	}
	walletClean(t)
}
