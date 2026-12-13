package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 消息助手下发 (docs/CHAIN_DESIGN.md §13, §24.21): the assistant's switch
// locked and suggested through the hand-down of store settings, the store's
// page refused a locked switch, LS14 catching a switch changed behind the
// head office's back; the head office's questions read by every store's
// assistant and nobody else's, the store's and the platform's own kept
// apart, who may write them, their limit.
func TestHQAssist(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	makati, bgc := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	other := newChain(t)
	for _, id := range []int64{makati, bgc} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, id)
		noErr(t, err)
	}
	owner := c.boss.ID

	// ---- the head office's questions ----
	mine, err := a.SaveAssistFAQ(ctx, makati, owner, app.AssistFAQ{Question: "停车方便吗？", Answer: "楼下有停车场"})
	noErr(t, err)
	adm := adminActor(t).ID
	plat, err := a.SaveAssistFAQ(ctx, 0, adm, app.AssistFAQ{Question: "平台怎么联系？", Answer: "找平台客服"})
	noErr(t, err)
	t.Cleanup(func() { _ = a.DeleteAssistFAQ(context.Background(), 0, adm, plat.ID) })
	hq, err := a.HQSaveAssistFAQ(ctx, boss, owner, app.AssistFAQ{Question: "会员卡全连锁通用吗？", Answer: "通用，每家店都能用"})
	noErr(t, err)
	reads := func(branchID int64) []string {
		t.Helper()
		qs, err := a.AssistKBQuestions(ctx, branchID, 0)
		noErr(t, err)
		return qs
	}
	if q := reads(makati); !slices.Contains(q, "停车方便吗？") || !slices.Contains(q, "会员卡全连锁通用吗？") {
		t.Fatalf("Makati reads its own and the head office's: %v", q)
	}
	if q := reads(bgc); slices.Contains(q, "停车方便吗？") || !slices.Contains(q, "会员卡全连锁通用吗？") {
		t.Fatalf("BGC reads the head office's, not Makati's: %v", q)
	}
	if q := reads(other.branchID); slices.Contains(q, "会员卡全连锁通用吗？") {
		t.Fatalf("another merchant's store reads none of it: %v", q)
	}
	if q := reads(0); !slices.Contains(q, "平台怎么联系？") || slices.Contains(q, "会员卡全连锁通用吗？") {
		t.Fatalf("the platform reads its own only: %v", q)
	}
	pf, err := a.AssistFAQs(ctx, 0)
	noErr(t, err)
	for _, f := range pf {
		if f.ID == hq.ID {
			t.Fatalf("the platform's list has the head office's question")
		}
	}
	// nobody but the head office changes or deletes it
	_, err = a.SaveAssistFAQ(ctx, 0, adm, app.AssistFAQ{ID: hq.ID, Question: "x", Answer: "y"})
	wantCode(t, err, "NOT_FOUND")
	wantCode(t, a.DeleteAssistFAQ(ctx, 0, adm, hq.ID), "NOT_FOUND")
	_, err = a.SaveAssistFAQ(ctx, makati, owner, app.AssistFAQ{ID: hq.ID, Question: "x", Answer: "y"})
	wantCode(t, err, "NOT_FOUND")
	wantCode(t, a.DeleteAssistFAQ(ctx, makati, owner, hq.ID), "NOT_FOUND")
	_, err = a.HQSaveAssistFAQ(ctx, boss, owner, app.AssistFAQ{ID: mine.ID, Question: "x", Answer: "y"})
	wantCode(t, err, "NOT_FOUND")
	// the store's knowledge tab shows it apart, and its own list is its own
	k, err := a.AssistKnowledgeOf(ctx, bgc)
	noErr(t, err)
	if len(k.HQ) != 1 || k.HQ[0].ID != hq.ID {
		t.Fatalf("BGC's knowledge tab: the head office's %+v", k.HQ)
	}
	for _, it := range k.Items {
		if it.ID == hq.ID {
			t.Fatalf("the head office's question among the store's own")
		}
	}

	// who may: finance not at all; an administrator of one store reads; the platform read only
	finance := &app.HQScope{MerchantID: c.mid, Role: app.HQFinance, Perms: []string{app.PermHQFinance}, All: true}
	_, err = a.HQAssistFAQsOf(ctx, finance)
	wantCode(t, err, "FORBIDDEN")
	part := &app.HQScope{MerchantID: c.mid, Role: app.HQAdmin, Perms: []string{app.PermHQSettings}, Branches: []int64{makati}}
	if l, err := a.HQAssistFAQsOf(ctx, part); err != nil || l.CanEdit || len(l.FAQs) != 1 {
		t.Fatalf("an administrator of one store reads: %v %+v", err, l)
	}
	_, err = a.HQSaveAssistFAQ(ctx, part, owner, app.AssistFAQ{Question: "a", Answer: "b"})
	wantCode(t, err, "FORBIDDEN")
	platform := &app.HQScope{MerchantID: c.mid, Role: app.HQBoss, Perms: app.HQPermCatalog, All: true, ReadOnly: true}
	wantCode(t, a.HQDeleteAssistFAQ(ctx, platform, owner, hq.ID), "READ_ONLY")
	_, err = a.HQSaveAssistFAQ(ctx, boss, owner, app.AssistFAQ{Question: " ", Answer: "b"})
	wantCode(t, err, "VALIDATION")

	// changed and taken away, at every store at once
	_, err = a.HQSaveAssistFAQ(ctx, boss, owner, app.AssistFAQ{ID: hq.ID, Question: "会员卡全连锁都能用吗？", Answer: "能"})
	noErr(t, err)
	if q := reads(bgc); !slices.Contains(q, "会员卡全连锁都能用吗？") {
		t.Fatalf("the changed question: %v", q)
	}
	noErr(t, a.HQDeleteAssistFAQ(ctx, boss, owner, hq.ID))
	if q := reads(bgc); slices.Contains(q, "会员卡全连锁都能用吗？") {
		t.Fatalf("taken away: %v", q)
	}
	var logs int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM hq_log WHERE merchant_id=$1 AND action LIKE 'assist_faq.%'`, c.mid).Scan(&logs))
	if logs != 3 {
		t.Fatalf("the head office's log: %d entries", logs)
	}
	// a hundred at most
	_, err = a.DB.Exec(ctx, `INSERT INTO assist_faqs (merchant_id, question, answer, sort) SELECT $1, 'q'||n, 'a', n FROM generate_series(1, 100) n`, c.mid)
	noErr(t, err)
	_, err = a.HQSaveAssistFAQ(ctx, boss, owner, app.AssistFAQ{Question: "第 101 条", Answer: "b"})
	wantCode(t, err, "VALIDATION")
	_, err = a.DB.Exec(ctx, `DELETE FROM assist_faqs WHERE merchant_id=$1`, c.mid)
	noErr(t, err)

	// ---- the switch handed down ----
	if p, err := a.HQSettingsOf(ctx, boss); err != nil || p.Rows[len(p.Rows)-1].Key != "assist" {
		t.Fatalf("the assistant is the template's last row: %v", err)
	}
	wantCode(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "assist", Mode: "lock",
		Value: app.SettingValue{When: "sometimes"}}}), "VALIDATION")
	off := false
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "assist", Mode: "lock",
		Value: app.SettingValue{On: &off, When: "idle"}}}))
	plan, err := a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if plan.Changed != 2 {
		t.Fatalf("the switch at two stores: %d changed", plan.Changed)
	}
	for _, id := range []int64{makati, bgc} {
		s, err := a.AssistSettingsOf(ctx, id)
		noErr(t, err)
		if s.Enabled || s.Mode != "idle" || s.IdleMinutes != 3 {
			t.Fatalf("store %d: off, answering when idle, its 3 minutes kept: %+v", id, s)
		}
	}
	if s, err := a.StoreHQSettingsOf(ctx, bgc); err != nil || s.Locks["assist"].On == nil || *s.Locks["assist"].On {
		t.Fatalf("BGC is told the switch is locked: %v %+v", err, s)
	}
	// the store's page: the switch refused, the rest its own
	set, err := a.AssistSettingsOf(ctx, bgc)
	noErr(t, err)
	set.Enabled = true
	_, err = a.SaveAssistSettings(ctx, bgc, owner, *set)
	wantCode(t, err, "HQ_SETTING")
	set.Enabled, set.Mode = false, "instant"
	_, err = a.SaveAssistSettings(ctx, bgc, owner, *set)
	wantCode(t, err, "HQ_SETTING")
	set.Mode, set.Name, set.IdleMinutes = "idle", "小河", 5
	got, err := a.SaveAssistSettings(ctx, bgc, owner, *set)
	noErr(t, err)
	if got.Name != "小河" || got.IdleMinutes != 5 || got.Enabled {
		t.Fatalf("the store's own settings saved under the lock: %+v", got)
	}

	// LS14 catches the switch turned on behind the head office's back
	_, err = a.DB.Exec(ctx, `UPDATE assist_settings SET enabled=true WHERE branch_id=$1`, bgc)
	noErr(t, err)
	bad, err := a.CheckHQPrices(ctx)
	noErr(t, err)
	caught := false
	for _, s := range bad {
		caught = caught || (strings.HasPrefix(s, "LS14 store "+itoa(bgc)+" ") && strings.Contains(s, "assist"))
	}
	if !caught {
		t.Fatalf("LS14 missed the switch: %v", bad)
	}
	_, err = a.DB.Exec(ctx, `UPDATE assist_settings SET enabled=false WHERE branch_id=$1`, bgc)
	noErr(t, err)

	// suggested on: written in, the store may turn it off
	on := true
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "assist", Mode: "suggest",
		Value: app.SettingValue{On: &on, When: "instant"}}}))
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	set, err = a.AssistSettingsOf(ctx, bgc)
	noErr(t, err)
	if !set.Enabled || set.Mode != "instant" || set.Name != "小河" {
		t.Fatalf("suggested on at once, the name kept: %+v", set)
	}
	set.Enabled = false
	_, err = a.SaveAssistSettings(ctx, bgc, owner, *set)
	noErr(t, err)
}
