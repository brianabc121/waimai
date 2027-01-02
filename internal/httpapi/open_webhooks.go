package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/safeurl"
)

// Webhooks (docs/OPEN_API_DESIGN.md §6.8, batch 3): the owner's addresses
// in the back office, a key's own through the stable API, the events read
// back with GET /open/v1/events, and the sender that runs in every API
// server (the object an event carries is shaped by the same code as the
// stable API's reads; servers share the work with SKIP LOCKED).

// ---- the owner's, in the back office ----

func (s *Server) webhookRoutes(auth *gin.RouterGroup) {
	base := "/merchant/branches/:bid/webhooks"
	auth.GET(base, s.listWebhooks)
	auth.POST(base, s.limit(s.openKeyLimit), s.createWebhook)
	auth.PUT(base+"/:wid", s.limit(s.openKeyLimit), s.updateWebhook)
	auth.POST(base+"/:wid/rotate", s.limit(s.openKeyLimit), s.rotateWebhook)
	auth.POST(base+"/:wid/enable", s.limit(s.openKeyLimit), s.enableWebhook)
	auth.POST(base+"/:wid/disable", s.limit(s.openKeyLimit), s.disableWebhook)
	auth.POST(base+"/:wid/delete", s.limit(s.openKeyLimit), s.deleteWebhook)
	auth.GET(base+"/:wid/deliveries", s.webhookDeliveries)
	auth.GET(base+"/:wid/deliveries/:did", s.webhookDelivery)
	auth.POST(base+"/:wid/deliveries/:did/resend", s.limit(s.openKeyLimit), s.resendWebhook)
	auth.POST(base+"/:wid/test", s.limit(s.openKeyLimit), s.testWebhook)
}

func ownerWebhookActor(c *gin.Context) (app.WebhookActor, bool) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return app.WebhookActor{}, false
	}
	return app.WebhookActor{User: currentUser(c), BranchID: bid}, true
}

func (s *Server) listWebhooks(c *gin.Context) {
	by, ok := ownerWebhookActor(c)
	if !ok {
		return
	}
	l, err := s.App.Webhooks(c, by.User, by.BranchID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"webhooks": l, "max": app.MaxWebhooks, "types": app.WebhookTypes})
}

// The secret is in the answer this once; it is kept sealed, to sign with.
func (s *Server) createWebhook(c *gin.Context) {
	by, ok := ownerWebhookActor(c)
	var in app.WebhookInput
	if !ok || !bind(c, &in) {
		return
	}
	w, secret, err := s.App.CreateWebhook(c, by, in, nil, nil)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, gin.H{"webhook": w, "secret": secret})
}

func (s *Server) updateWebhook(c *gin.Context) {
	by, ok := ownerWebhookActor(c)
	if !ok {
		return
	}
	wid, ok := idParam(c, "wid")
	var in app.WebhookInput
	if !ok || !bind(c, &in) {
		return
	}
	w, err := s.App.UpdateWebhook(c, by, wid, in, nil, nil)
	reply(c, w, err)
}

type webhookPassword struct {
	Password string `json:"password"`
	Backfill bool   `json:"backfill"`
}

func ownerWebhookCall(c *gin.Context) (app.WebhookActor, int64, webhookPassword, bool) {
	var in webhookPassword
	by, ok := ownerWebhookActor(c)
	if !ok {
		return by, 0, in, false
	}
	wid, ok := idParam(c, "wid")
	if !ok || !bind(c, &in) {
		return by, 0, in, false
	}
	return by, wid, in, true
}

func (s *Server) rotateWebhook(c *gin.Context) {
	by, wid, in, ok := ownerWebhookCall(c)
	if !ok {
		return
	}
	w, secret, err := s.App.RotateWebhookSecret(c, by, wid, in.Password)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"webhook": w, "secret": secret})
}

func (s *Server) enableWebhook(c *gin.Context) {
	if by, wid, in, ok := ownerWebhookCall(c); ok {
		w, err := s.App.SetWebhookOn(c, by, wid, true, in.Backfill, in.Password)
		reply(c, w, err)
	}
}

func (s *Server) disableWebhook(c *gin.Context) {
	if by, wid, in, ok := ownerWebhookCall(c); ok {
		w, err := s.App.SetWebhookOn(c, by, wid, false, false, in.Password)
		reply(c, w, err)
	}
}

func (s *Server) deleteWebhook(c *gin.Context) {
	if by, wid, in, ok := ownerWebhookCall(c); ok {
		if err := s.App.DeleteWebhook(c, by, wid, in.Password); err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, gin.H{"ok": true})
	}
}

// ownerWebhook is an address the owner may look at.
func (s *Server) ownerWebhook(c *gin.Context) (*app.WebhookEndpoint, bool) {
	by, ok := ownerWebhookActor(c)
	if !ok {
		return nil, false
	}
	wid, ok := idParam(c, "wid")
	if !ok {
		return nil, false
	}
	w, err := s.App.WebhookFor(c, by, wid)
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return w, true
}

func (s *Server) webhookDeliveries(c *gin.Context) {
	w, ok := s.ownerWebhook(c)
	if !ok {
		return
	}
	l, more, err := s.App.WebhookDeliveries(c, w, c.Query("status"), int(queryInt(c, "page")))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"webhook": w, "deliveries": l, "more": more})
}

// webhookDelivery is one delivery with every try and the message as it is
// sent now (the object read again, §6.8).
func (s *Server) webhookDelivery(c *gin.Context) {
	w, ok := s.ownerWebhook(c)
	if !ok {
		return
	}
	did, ok := idParam(c, "did")
	if !ok {
		return
	}
	d, e, tries, err := s.App.WebhookDeliveryDetail(c, w, did)
	if err != nil {
		fail(c, err)
		return
	}
	body, err := s.newEventShaper().body(c, e, w.PII)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"delivery": d, "attempts": tries, "message": json.RawMessage(body), "message_id": evtID(e.ID),
		"retry_waits": webhookWaitMinutes()})
}

// webhookWaitMinutes is the schedule of tries again, in minutes.
func webhookWaitMinutes() []int {
	out := []int{}
	for n := 1; n <= 7; n++ {
		out = append(out, int(app.WebhookWait(n).Minutes()))
	}
	return out
}

func (s *Server) resendWebhook(c *gin.Context) {
	w, ok := s.ownerWebhook(c)
	if !ok {
		return
	}
	did, ok := idParam(c, "did")
	if !ok {
		return
	}
	if err := s.App.ResendDelivery(c, w, did); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) testWebhook(c *gin.Context) {
	w, ok := s.ownerWebhook(c)
	if !ok {
		return
	}
	r, err := s.Webhooks.Test(c, w)
	reply(c, gin.H{"result": r}, err)
}

// ---- the platform's: 开放平台 › Webhook (§9.2) ----

func (s *Server) adminWebhooks(c *gin.Context) {
	l, err := s.App.AdminWebhooks(c, app.AdminWebhookFilter{Q: c.Query("q"), Status: c.Query("status"),
		MerchantID: queryInt(c, "merchant_id"), Page: queryPage(c)})
	reply(c, l, err)
}

func (s *Server) adminWebhook(c *gin.Context) (*app.WebhookEndpoint, bool) {
	wid, ok := idParam(c, "wid")
	if !ok {
		return nil, false
	}
	w, err := s.App.WebhookByID(c, wid)
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return w, true
}

func (s *Server) adminWebhookDeliveries(c *gin.Context) {
	w, ok := s.adminWebhook(c)
	if !ok {
		return
	}
	l, more, err := s.App.WebhookDeliveries(c, w, c.Query("status"), int(queryInt(c, "page")))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"webhook": w, "deliveries": l, "more": more})
}

// adminWebhookDelivery: the message as it goes, the customer's contacts
// always masked here (the platform sees no more than it needs).
func (s *Server) adminWebhookDelivery(c *gin.Context) {
	w, ok := s.adminWebhook(c)
	if !ok {
		return
	}
	did, ok := idParam(c, "did")
	if !ok {
		return
	}
	d, e, tries, err := s.App.WebhookDeliveryDetail(c, w, did)
	if err != nil {
		fail(c, err)
		return
	}
	body, err := s.newEventShaper().body(c, e, false)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"delivery": d, "attempts": tries, "message": json.RawMessage(body), "message_id": evtID(e.ID),
		"retry_waits": webhookWaitMinutes()})
}

func (s *Server) adminWebhookResend(c *gin.Context) {
	w, ok := s.adminWebhook(c)
	if !ok {
		return
	}
	did, ok := idParam(c, "did")
	if !ok {
		return
	}
	if err := s.App.AdminResendDelivery(c, adminActor(c), w, did); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// ---- a key's own, through the stable API ----

func (s *Server) openWebhookRoutes(g *gin.RouterGroup) {
	in := map[string]any{"type": "object", "required": []string{"url", "types"}, "properties": map[string]any{
		"url":   map[string]any{"type": "string", "description": "https://, on the internet; redirects are not followed"},
		"note":  map[string]any{"type": "string", "maxLength": 60},
		"types": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": app.WebhookTypes}},
		"all_stores": map[string]any{"type": "boolean",
			"description": "every store the key reaches, those added later too"},
		"store_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	}}
	none := map[string]any{"type": "object", "properties": map[string]any{}}
	s.openHandle(g, "GET", "/webhooks", classRead, "webhooks", "The addresses this key made", pAny, s.openWebhooks)
	s.openWrite(g, "POST", "/webhooks", "webhooks", "Add an address; its signing secret (whsec_…) is in this answer only", pAny, in, s.openCreateWebhook)
	s.openHandle(g, "GET", "/webhooks/:webhook", classRead, "webhooks", "One address and how its deliveries go", pAny, s.openWebhook)
	s.openWrite(g, "PUT", "/webhooks/:webhook", "webhooks", "Change an address's place, events or stores", pAny, in, s.openUpdateWebhook)
	s.openWrite(g, "POST", "/webhooks/:webhook/rotate-secret", "webhooks", "A new secret; the old one signs too for 7 days", pAny, none, s.openRotateWebhook)
	s.openWrite(g, "POST", "/webhooks/:webhook/enable", "webhooks", "Turn an address on again; backfill sends what did not get through (15 days)",
		pAny, map[string]any{"type": "object", "properties": map[string]any{"backfill": map[string]any{"type": "boolean"}}}, s.openEnableWebhook)
	s.openWrite(g, "POST", "/webhooks/:webhook/disable", "webhooks", "Turn an address off; what waits is not sent", pAny, none, s.openDisableWebhook)
	s.openWrite(g, "DELETE", "/webhooks/:webhook", "webhooks", "Remove an address", pAny, none, s.openDeleteWebhook)
	s.openHandle(g, "GET", "/webhooks/:webhook/deliveries", classRead, "webhooks", "Deliveries, newest first, 50 a page; status ok, failed or pending",
		pAny, s.openWebhookDeliveries)
	s.openHandle(g, "GET", "/webhooks/:webhook/deliveries/:delivery", classRead, "webhooks", "One delivery with every try", pAny,
		s.openWebhookDelivery)
	s.openWrite(g, "POST", "/webhooks/:webhook/deliveries/:delivery/resend", "webhooks", "Send an event again (the last 15 days)",
		pAny, none, s.openResendWebhook)
	s.openWrite(g, "POST", "/webhooks/:webhook/test", "webhooks", "Send a webhook.test now and say what the address answered",
		pAny, none, s.openTestWebhook)
	s.openHandle(g, "GET", "/events", classHeavy, "events", "Events after since (evt_…), in the order they were published, the last 30 days: what the webhooks send",
		pAny, s.openEvents)
}

type openWebhookIn struct {
	URL       string   `json:"url"`
	Note      string   `json:"note"`
	Types     []string `json:"types"`
	AllStores bool     `json:"all_stores"`
	StoreIDs  []int64  `json:"store_ids"`
}

type openWebhookView struct {
	ID             string   `json:"id"`
	URL            string   `json:"url"`
	Note           string   `json:"note"`
	Secret         string   `json:"secret,omitempty"`
	SecretHint     string   `json:"secret_hint"`
	OldSecretUntil *string  `json:"old_secret_until"`
	Types          []string `json:"types"`
	AllStores      bool     `json:"all_stores"`
	StoreIDs       []string `json:"store_ids"`
	PII            bool     `json:"customer_contacts"`
	Status         string   `json:"status"`
	DisabledAt     *string  `json:"disabled_at"`
	DisabledReason string   `json:"disabled_reason"`
	FailingSince   *string  `json:"failing_since"`
	LastOKAt       *string  `json:"last_ok_at"`
	LastFailAt     *string  `json:"last_fail_at"`
	Sent24         int      `json:"sent_24h"`
	Failed24       int      `json:"failed_24h"`
	Waiting        int      `json:"waiting"`
	CreatedAt      string   `json:"created_at"`
}

func openWebhookOf(w *app.WebhookEndpoint, tz string) openWebhookView {
	loc := storeLoc(tz)
	return openWebhookView{ID: sid(w.ID), URL: w.URL, Note: w.Note, SecretHint: w.Hint, OldSecretUntil: tfmtp(loc, w.OldUntil),
		Types: w.Types, AllStores: w.AllBranches, StoreIDs: sids(w.BranchIDs), PII: w.PII, Status: w.Status,
		DisabledAt: tfmtp(loc, w.DisabledAt), DisabledReason: w.DisabledWhy, FailingSince: tfmtp(loc, w.FailingFrom),
		LastOKAt: tfmtp(loc, w.LastOKAt), LastFailAt: tfmtp(loc, w.LastFailAt), Sent24: w.Sent24, Failed24: w.Failed24,
		Waiting: w.Waiting, CreatedAt: tfmt(loc, w.CreatedAt)}
}

// keyReach is the stores the key reaches.
func keyReach(u *app.User) []int64 {
	out := []int64{}
	for _, r := range u.Roles {
		out = append(out, r.BranchID)
	}
	return out
}

// webhookTypePerms: what an event carries is read with these (any of
// them); a key gets the events it could read (§6.8).
var webhookTypePerms = map[string][]string{
	"order.":  pOrderView,
	"member.": pMemberView,
	"table.":  pTable,
	"stock.":  pOpenStock,
	"wallet.": pWalletView,
	"export.": pExport,
}

// keyWebhookTypes are the events a key may have: a key's permissions are
// the same at each of its stores.
func keyWebhookTypes(u *app.User) []string {
	out := []string{}
	if len(u.Roles) == 0 {
		return out
	}
	bid := u.Roles[0].BranchID
	for _, t := range app.WebhookTypes {
		perms := pAny
		for prefix, p := range webhookTypePerms {
			if strings.HasPrefix(t, prefix) {
				perms = p
			}
		}
		if slices.ContainsFunc(perms, func(p string) bool { return p == needAny || u.Can(bid, p) }) {
			out = append(out, t)
		}
	}
	return out
}

// keyExportKinds are the reports whose exports a key may read (exportPerm):
// export.ready says of an export what GET /exports/{id} does, so a key for
// the reconciliation alone does not hear of the bills' (review d70f746 B34-12).
func keyExportKinds(u *app.User) []string {
	out := []string{}
	if len(u.Roles) == 0 {
		return out
	}
	for _, kind := range app.OpenExportKinds {
		if slices.ContainsFunc(exportPerm(kind), func(p string) bool { return p == needAny || u.Can(u.Roles[0].BranchID, p) }) {
			out = append(out, kind)
		}
	}
	return out
}

func keyWebhookActor(c *gin.Context) app.WebhookActor {
	return app.WebhookActor{Key: openCaller(c).Key}
}

func (s *Server) openWebhookBack(c *gin.Context, status int, w *app.WebhookEndpoint, secret string) {
	v := openWebhookOf(w, openCaller(c).Timezone)
	if secret != "" {
		v.Secret = secret
		// the stored answer for a call sent again does not keep it (§6.5)
		c.Set(openIdemSecretKey, secret)
	}
	c.JSON(status, gin.H{"data": v})
}

func (s *Server) openWebhooks(c *gin.Context) {
	l, err := s.App.KeyWebhooks(c, openCaller(c).Key)
	if err != nil {
		fail(c, err)
		return
	}
	tz := openCaller(c).Timezone
	out := make([]openWebhookView, len(l))
	for i, w := range l {
		out[i] = openWebhookOf(w, tz)
	}
	c.JSON(200, gin.H{"data": out})
}

func openWebhookInput(c *gin.Context) (app.WebhookInput, bool) {
	var in openWebhookIn
	if !bind(c, &in) {
		return app.WebhookInput{}, false
	}
	return app.WebhookInput{URL: in.URL, Note: in.Note, Types: in.Types, AllBranches: in.AllStores, BranchIDs: in.StoreIDs}, true
}

func (s *Server) openCreateWebhook(c *gin.Context) {
	in, ok := openWebhookInput(c)
	if !ok {
		return
	}
	u := openCaller(c).User
	w, secret, err := s.App.CreateWebhook(c, keyWebhookActor(c), in, keyReach(u), keyWebhookTypes(u))
	if err != nil {
		fail(c, err)
		return
	}
	s.openWebhookBack(c, http.StatusCreated, w, secret)
}

// openWebhookScope is :webhook, one the key made.
func (s *Server) openWebhookScope(c *gin.Context) (*app.WebhookEndpoint, bool) {
	id, ok := openParam(c, "webhook")
	if !ok {
		return nil, false
	}
	w, err := s.App.WebhookFor(c, keyWebhookActor(c), id)
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return w, true
}

func (s *Server) openWebhook(c *gin.Context) {
	if w, ok := s.openWebhookScope(c); ok {
		s.openWebhookBack(c, 200, w, "")
	}
}

func (s *Server) openUpdateWebhook(c *gin.Context) {
	id, ok := openParam(c, "webhook")
	if !ok {
		return
	}
	in, ok := openWebhookInput(c)
	if !ok {
		return
	}
	u := openCaller(c).User
	w, err := s.App.UpdateWebhook(c, keyWebhookActor(c), id, in, keyReach(u), keyWebhookTypes(u))
	if err != nil {
		fail(c, err)
		return
	}
	s.openWebhookBack(c, 200, w, "")
}

func (s *Server) openRotateWebhook(c *gin.Context) {
	id, ok := openParam(c, "webhook")
	if !ok {
		return
	}
	w, secret, err := s.App.RotateWebhookSecret(c, keyWebhookActor(c), id, "")
	if err != nil {
		fail(c, err)
		return
	}
	s.openWebhookBack(c, 200, w, secret)
}

func (s *Server) openEnableWebhook(c *gin.Context) {
	id, ok := openParam(c, "webhook")
	var in struct {
		Backfill bool `json:"backfill"`
	}
	if !ok || (c.Request.ContentLength != 0 && !bind(c, &in)) {
		return
	}
	w, err := s.App.SetWebhookOn(c, keyWebhookActor(c), id, true, in.Backfill, "")
	if err != nil {
		fail(c, err)
		return
	}
	s.openWebhookBack(c, 200, w, "")
}

func (s *Server) openDisableWebhook(c *gin.Context) {
	id, ok := openParam(c, "webhook")
	if !ok {
		return
	}
	w, err := s.App.SetWebhookOn(c, keyWebhookActor(c), id, false, false, "")
	if err != nil {
		fail(c, err)
		return
	}
	s.openWebhookBack(c, 200, w, "")
}

func (s *Server) openDeleteWebhook(c *gin.Context) {
	id, ok := openParam(c, "webhook")
	if !ok {
		return
	}
	if err := s.App.DeleteWebhook(c, keyWebhookActor(c), id, ""); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"id": sid(id), "deleted": true}})
}

type openDeliveryView struct {
	ID         string  `json:"id"`
	EventID    string  `json:"event_id"`
	Type       string  `json:"type"`
	StoreID    string  `json:"store_id"`
	ObjectType string  `json:"object_type"`
	ObjectID   string  `json:"object_id"`
	Status     string  `json:"status"`
	Attempts   int     `json:"attempts"`
	NextAt     *string `json:"next_at"`
	LastCode   int     `json:"last_code"`
	LastError  string  `json:"last_error"`
	LastMs     int     `json:"last_ms"`
	LastAt     *string `json:"last_at"`
	DoneAt     *string `json:"done_at"`
	CreatedAt  string  `json:"created_at"`
	CanResend  bool    `json:"can_resend"`
}

func (s *Server) openWebhookDeliveries(c *gin.Context) {
	w, ok := s.openWebhookScope(c)
	if !ok {
		return
	}
	page := 1
	if p := c.Query("page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 1000 {
			fail(c, app.OpenFieldError("page", "from 1"))
			return
		}
		page = n
	}
	l, more, err := s.App.WebhookDeliveries(c, w, c.Query("status"), page)
	if err != nil {
		fail(c, err)
		return
	}
	loc := storeLoc(openCaller(c).Timezone)
	out := make([]openDeliveryView, len(l))
	for i := range l {
		out[i] = openDeliveryOf(&l[i], loc)
	}
	c.JSON(200, gin.H{"data": out, "has_more": more})
}

func openDeliveryOf(d *app.WebhookDelivery, loc *time.Location) openDeliveryView {
	return openDeliveryView{ID: sid(d.ID), EventID: evtID(d.EventID), Type: d.Type, StoreID: sid(d.BranchID),
		ObjectType: d.Object, ObjectID: objectRef(d.Object, d.ObjectID, d.ObjectNo), Status: d.Status, Attempts: d.Attempts, NextAt: tfmtp(loc, d.NextAt),
		LastCode: d.LastCode, LastError: d.LastError, LastMs: d.LastMs, LastAt: tfmtp(loc, d.LastAt), DoneAt: tfmtp(loc, d.DoneAt),
		CreatedAt: tfmt(loc, d.CreatedAt), CanResend: d.Resend}
}

type openAttemptView struct {
	N      int    `json:"n"`
	OK     bool   `json:"ok"`
	Status int    `json:"status_code"`
	Error  string `json:"error"`
	Ms     int    `json:"ms"`
	At     string `json:"at"`
}

func (s *Server) openWebhookDelivery(c *gin.Context) {
	w, ok := s.openWebhookScope(c)
	if !ok {
		return
	}
	did, ok := openParam(c, "delivery")
	if !ok {
		return
	}
	d, _, tries, err := s.App.WebhookDeliveryDetail(c, w, did)
	if err != nil {
		fail(c, err)
		return
	}
	loc := storeLoc(openCaller(c).Timezone)
	at := make([]openAttemptView, len(tries))
	for i, x := range tries {
		at[i] = openAttemptView{N: x.N, OK: x.OK, Status: x.Code, Error: x.Error, Ms: x.Ms, At: tfmt(loc, x.At)}
	}
	c.JSON(200, gin.H{"data": gin.H{"delivery": openDeliveryOf(d, loc), "attempts": at}})
}

func (s *Server) openResendWebhook(c *gin.Context) {
	w, ok := s.openWebhookScope(c)
	if !ok {
		return
	}
	did, ok := openParam(c, "delivery")
	if !ok {
		return
	}
	if err := s.App.ResendDelivery(c, w, did); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"id": sid(did), "status": "pending"}})
}

func (s *Server) openTestWebhook(c *gin.Context) {
	w, ok := s.openWebhookScope(c)
	if !ok {
		return
	}
	r, err := s.Webhooks.Test(c, w)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"ok": r.OK, "status_code": r.Code, "ms": r.Ms, "error": r.Error}})
}

// ---- GET /open/v1/events ----

func evtID(id int64) string { return "evt_" + strconv.FormatInt(id, 10) }

func parseEvtID(s string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimPrefix(s, "evt_"), 10, 64)
	return n, err == nil && n >= 0
}

func (s *Server) openEvents(c *gin.Context) {
	caller := openCaller(c)
	u := caller.User
	limit, err := openLimitParam(c)
	if err != nil {
		fail(c, err)
		return
	}
	var since int64
	if v := c.Query("since"); v != "" {
		n, ok := parseEvtID(v)
		if !ok {
			fail(c, app.OpenFieldError("since", "an event's id, like evt_1532"))
			return
		}
		since = n
	}
	allowed := keyWebhookTypes(u)
	types := allowed
	if v := c.Query("types"); v != "" {
		types = []string{}
		for _, t := range strings.Split(v, ",") {
			t = strings.TrimSpace(t)
			switch {
			case !slices.Contains(app.WebhookTypes, t):
				fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "no such event: "+t,
					map[string]any{"field": "types", "allowed": app.WebhookTypes}))
				return
			case !slices.Contains(allowed, t):
				fail(c, app.ErrD(http.StatusForbidden, "FORBIDDEN", "the key may not read what this event carries: "+t,
					map[string]any{"field": "types", "type": t}))
				return
			}
			types = append(types, t)
		}
	}
	stores := keyReach(u)
	if v := c.Query("store_id"); v != "" {
		bid, err := strconv.ParseInt(v, 10, 64)
		if err != nil || !slices.Contains(stores, bid) {
			fail(c, app.ErrNotFound)
			return
		}
		stores = []int64{bid}
	}
	l, err := s.App.OpenEventsSince(c, caller.Key.MerchantID, stores, types, keyExportKinds(u), since, limit)
	if err != nil {
		fail(c, err)
		return
	}
	sh := s.newEventShaper()
	out := make([]json.RawMessage, 0, len(l))
	pii := map[string][]int64{}
	for _, e := range l {
		b, err := sh.body(c, e, caller.Key.PII)
		if err != nil {
			fail(c, err)
			return
		}
		out = append(out, b)
		if kind, id := sh.piiRead(e); caller.Key.PII && id != 0 {
			pii[kind] = append(pii[kind], id)
		}
	}
	for kind, ids := range pii {
		_ = s.App.NotePIIReads(c, caller.Key.ID, kind, ids)
	}
	next := since
	if len(l) > 0 {
		next = l[len(l)-1].ID
	}
	c.JSON(200, gin.H{"data": out, "next_since": evtID(next), "has_more": len(l) == limit})
}

// ---- what an event looks like ----

// webhookMessage is an event as it is sent and read back (§6.8, Standard
// Webhooks): the object as the stable API reads it now, and its version,
// the number of its latest event: a receiver drops one older than what it
// has (the order of arrival is not promised).
type webhookMessage struct {
	ID         string      `json:"id"`
	Type       string      `json:"type"`
	CreatedAt  string      `json:"created_at"`
	StoreID    string      `json:"store_id"`
	BrandID    *string     `json:"brand_id"`
	APIVersion string      `json:"api_version"`
	Data       webhookData `json:"data"`
}

type webhookData struct {
	ObjectType string         `json:"object_type"`
	ObjectID   string         `json:"object_id"`
	Version    int64          `json:"version"`
	Object     any            `json:"object"`
	Previous   map[string]any `json:"previous"`
}

// eventShaper shapes events, keeping what several need (a store, its
// catalog, an answer already made) for a turn or a call.
type eventShaper struct {
	s       *Server
	mu      sync.Mutex
	stores  map[int64]*app.Branch
	catalog map[int64][]app.Category
	bodies  map[string][]byte
	// a table's event carries its order, with the customer's contacts:
	// the order of each event shaped (review a8647ba C2-4)
	tableOrder map[int64]int64
}

func (s *Server) newEventShaper() *eventShaper {
	return &eventShaper{s: s, stores: map[int64]*app.Branch{}, catalog: map[int64][]app.Category{}, bodies: map[string][]byte{},
		tableOrder: map[int64]int64{}}
}

// piiRead is whose contacts an event shaped with them carried, as a key's
// read is noted (api_pii_reads): the order or member itself, a table's
// order; 0 for none.
func (sh *eventShaper) piiRead(e app.OpenEvent) (string, int64) {
	switch e.ObjectKind {
	case "order", "member":
		return e.ObjectKind, e.ObjectID
	case "table_session":
		sh.mu.Lock()
		defer sh.mu.Unlock()
		return "order", sh.tableOrder[e.ID]
	}
	return "", 0
}

func (sh *eventShaper) store(ctx context.Context, id int64) (*app.Branch, error) {
	if b := sh.stores[id]; b != nil {
		return b, nil
	}
	b, err := sh.s.App.BranchByID(ctx, id)
	if err == nil {
		sh.stores[id] = b
	}
	return b, err
}

func gone(err error) bool { return errors.Is(err, app.ErrNotFound) }

// body is the event's message as JSON, with the customer's contacts or not.
func (sh *eventShaper) body(ctx context.Context, e app.OpenEvent, pii bool) ([]byte, error) {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	key := fmt.Sprintf("%d:%t", e.ID, pii)
	if b, ok := sh.bodies[key]; ok {
		return b, nil
	}
	m, err := sh.message(ctx, e, pii)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(m)
	if err == nil {
		sh.bodies[key] = b
	}
	return b, err
}

// objectRef is an event's object as the stable API names it: an order by
// its number (docs/ORDER_NO_DESIGN.md §5.2; "" once it is gone), anything
// else by its id.
func objectRef(kind string, id int64, orderNo string) string {
	if kind == "order" {
		return orderNo
	}
	return sid(id)
}

// orderPrevious adds, to what an order's event says was before it, the
// order's status as the stable API names it (an order's status) when the
// event says both things it is made of: object is the order as it is when
// the message is sent, so this is the one place a receiver reads what the
// status was (评估 96a6f25 第 3 批).
func orderPrevious(prev map[string]any) map[string]any {
	acceptance, ok := prev["acceptance_status"].(string)
	fulfillment, ok2 := prev["fulfillment_status"].(string)
	if !ok || !ok2 {
		return prev
	}
	out := maps.Clone(prev)
	out["status"] = app.DisplayStatus(acceptance, fulfillment)
	return out
}

func (sh *eventShaper) message(ctx context.Context, e app.OpenEvent, pii bool) (*webhookMessage, error) {
	a := sh.s.App
	b, err := sh.store(ctx, e.BranchID)
	if err != nil {
		return nil, err
	}
	loc := storeLoc(b.Timezone)
	m := &webhookMessage{ID: evtID(e.ID), Type: e.Type, CreatedAt: tfmt(loc, e.CreatedAt), StoreID: sid(e.BranchID), APIVersion: "v1",
		Data: webhookData{ObjectType: e.ObjectKind, ObjectID: objectRef(e.ObjectKind, e.ObjectID, ""), Previous: e.Previous}}
	if m.Data.Previous == nil {
		m.Data.Previous = map[string]any{}
	}
	if e.ObjectKind == "order" {
		m.Data.Previous = orderPrevious(m.Data.Previous)
	}
	if m.Data.Version, err = a.OpenObjectVersion(ctx, e.ObjectKind, e.ObjectID); err != nil {
		return nil, err
	}
	brand := func(id int64) {
		if id != 0 {
			x := sid(id)
			m.BrandID = &x
		}
	}
	switch e.ObjectKind {
	case "order":
		o, meta, err := a.OpenOrder(ctx, e.ObjectID)
		if gone(err) {
			return m, nil
		} else if err != nil {
			return nil, err
		}
		m.Data.ObjectID = o.OrderNo
		m.Data.Object = openOrderOf(o, meta, pii)
		brand(o.BrandID)
	case "item":
		cats, ok := sh.catalog[e.BranchID]
		if !ok {
			if cats, err = a.OpenCatalog(ctx, e.BranchID, 0, ""); err != nil {
				return nil, err
			}
			sh.catalog[e.BranchID] = cats
		}
		for _, cat := range cats {
			for j := range cat.Items {
				if cat.Items[j].ID == e.ObjectID {
					m.Data.Object = openItemOf(&cat.Items[j], b.Currency)
				}
			}
		}
	case "member":
		r, err := a.MemberDetail(ctx, e.ObjectID)
		if gone(err) {
			return m, nil
		} else if err != nil {
			return nil, err
		}
		m.Data.Object = openMemberOf(r, pii, true)
		brand(r.Member.BrandID)
	case "store":
		l, err := a.OpenStores(ctx, []int64{e.ObjectID}, "")
		if err != nil {
			return nil, err
		}
		if len(l) > 0 {
			m.Data.Object = openStoreOf(l[0])
		}
	case "wallet":
		// a customer's balance and stored value at the store; never the
		// phone (§6.8)
		v, err := sh.s.openWalletOf(ctx, e.BranchID, e.ObjectID)
		if err != nil {
			return nil, err
		}
		m.Data.Object = v
	case "table_session":
		bill, err := a.GetBill(ctx, e.ObjectID)
		if gone(err) {
			return m, nil
		} else if err != nil {
			return nil, err
		}
		v, err := sh.s.openBillOf(ctx, bill, b.Timezone, pii)
		if err != nil {
			return nil, err
		}
		if bill.Order != nil {
			sh.tableOrder[e.ID] = bill.Order.ID
		}
		m.Data.Object = v
	default:
		obj, _, err := a.OpenBrief(ctx, e.ObjectKind, e.ObjectID, e.BranchID)
		if err != nil {
			return nil, err
		}
		if obj != nil {
			m.Data.Object = openBriefOf(obj, loc)
			if bid, ok := obj["brand_id"].(*int64); ok && bid != nil {
				brand(*bid)
			}
		}
	}
	return m, nil
}

// openBriefOf writes a brief object as the stable API writes: ids as
// strings, times on the store's clock.
func openBriefOf(obj map[string]any, loc *time.Location) map[string]any {
	out := map[string]any{}
	for k, v := range obj {
		isID := k == "id" || strings.HasSuffix(k, "_id")
		switch x := v.(type) {
		case int64:
			if isID {
				out[k] = sid(x)
				continue
			}
		case *int64:
			if isID {
				if x == nil {
					out[k] = nil
				} else {
					out[k] = sid(*x)
				}
				continue
			}
		case time.Time:
			out[k] = tfmt(loc, x)
			continue
		case *time.Time:
			out[k] = tfmtp(loc, x)
			continue
		}
		out[k] = v
	}
	return out
}

// webhookSignature signs as Standard Webhooks: base64 of HMAC-SHA256 with
// the secret's bytes over "id.timestamp.body", "v1," before it; with two
// secrets (one replaced lately) both, a space apart.
func webhookSignature(secrets []string, id string, ts int64, body []byte) string {
	sigs := make([]string, 0, len(secrets))
	for _, sec := range secrets {
		key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sec, "whsec_"))
		if err != nil {
			continue
		}
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(id + "." + strconv.FormatInt(ts, 10) + "."))
		mac.Write(body)
		sigs = append(sigs, "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	}
	return strings.Join(sigs, " ")
}

// ---- the sender ----

const (
	// webhookPerAddress and webhookPerSecond: what an address gets at once
	// and in a second, so that a merchant's small server is not knocked
	// over (§6.8); a server sends at most webhookAtOnce in all.
	webhookPerAddress = 5
	webhookPerSecond  = 20
	webhookAtOnce     = 64
	// webhookTimeout: no 2xx in this long is a failure
	webhookTimeout = 10 * time.Second
	webhookTurn    = time.Second
	webhookTake    = 200
)

// WebhookSender sends the events to the merchants' addresses: each second
// it hands out the new events and takes what is due.
type WebhookSender struct {
	s              *Server
	guarded, local *http.Client
	mu             sync.Mutex
	inFlight       map[int64]int
	all            int
	rate           *rateBuckets
	// exporting: an export is being made on this server (turnExports)
	exporting atomic.Bool
}

func newWebhookClient(guard bool) *http.Client {
	d := &net.Dialer{Timeout: webhookTimeout}
	if guard {
		// whatever the name resolves to, nothing inside the network
		d.Control = safeurl.DialGuard
	}
	return &http.Client{
		Timeout: webhookTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			DialContext:           d.DialContext,
			TLSHandshakeTimeout:   webhookTimeout,
			ResponseHeaderTimeout: webhookTimeout,
			MaxIdleConns:          100,
			MaxIdleConnsPerHost:   webhookPerAddress,
			IdleConnTimeout:       time.Minute,
		},
	}
}

func newWebhookSender(s *Server) *WebhookSender {
	return &WebhookSender{s: s, guarded: newWebhookClient(true), local: newWebhookClient(false),
		inFlight: map[int64]int{}, rate: newRateBuckets()}
}

func (w *WebhookSender) client() *http.Client {
	if w.s.App.WebhookLocal {
		return w.local
	}
	return w.guarded
}

// Run sends until ctx ends, then lets the sends at work finish.
func (w *WebhookSender) Run(ctx context.Context) {
	t := time.NewTicker(webhookTurn)
	defer t.Stop()
	var wg sync.WaitGroup
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-t.C:
			w.turn(ctx, &wg)
		}
	}
}

// Tick is one turn, its sends finished (tests).
func (w *WebhookSender) Tick(ctx context.Context) {
	var wg sync.WaitGroup
	w.turn(ctx, &wg)
	wg.Wait()
}

func (w *WebhookSender) admit(id int64, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.all >= webhookAtOnce || w.inFlight[id] >= webhookPerAddress {
		return false
	}
	if ok, _, _, _ := w.rate.take(fmt.Sprintf("w%d", id), webhookPerSecond, webhookPerSecond, now); !ok {
		return false
	}
	w.inFlight[id]++
	w.all++
	return true
}

func (w *WebhookSender) done(id int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.all--
	if w.inFlight[id]--; w.inFlight[id] <= 0 {
		delete(w.inFlight, id)
	}
}

type webhookTarget struct {
	ep      *app.WebhookEndpoint
	secrets []string
	err     error
	// the key that made it, as it is now (nil: the owner's address), and
	// why it may send nothing (review a8647ba D-2)
	key    *app.OpenCaller
	keyErr error
}

// keyRefused: the key's own answer (revoked, expired, paused, gone), not
// the database failing.
func keyRefused(err error) bool {
	var ae *app.Error
	return errors.As(err, &ae)
}

// keyStops is why an event may not go to an address a key made: the key
// no longer works, no longer reaches the store, or may no longer read what
// the event carries (review a8647ba D-2). "" lets it go.
func keyStops(t *webhookTarget, e app.OpenEvent) string {
	switch {
	case t.ep.KeyID == nil:
		return ""
	case t.keyErr != nil:
		return "the key that made the address no longer works"
	case !slices.Contains(keyReach(t.key.User), e.BranchID):
		return "the key that made the address no longer reaches the store"
	case !slices.Contains(keyWebhookTypes(t.key.User), e.Type):
		return "the key that made the address may no longer read this event"
	}
	return ""
}

func (w *WebhookSender) turn(ctx context.Context, wg *sync.WaitGroup) {
	w.turnWebhooks(ctx, wg)
	w.turnPartners(ctx, wg)
	w.turnOps(ctx, wg)
	w.turnExports(ctx, wg)
}

// turnExports makes the exports keys asked for (open_reports.go), beside
// the sending: one at a time on this server, so a long one holds up
// neither the webhooks nor the next turn.
func (w *WebhookSender) turnExports(ctx context.Context, wg *sync.WaitGroup) {
	if !w.exporting.CompareAndSwap(false, true) {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer w.exporting.Store(false)
		if _, err := w.s.BuildExports(ctx); err != nil && ctx.Err() == nil {
			log.Printf("exports: %v", err)
		}
	}()
}

func (w *WebhookSender) turnWebhooks(ctx context.Context, wg *sync.WaitGroup) {
	a := w.s.App
	if _, err := a.FanOutEvents(ctx); err != nil {
		if ctx.Err() == nil {
			log.Printf("webhooks: hand out: %v", err)
		}
		return
	}
	due, err := a.ClaimDeliveries(ctx, webhookTake, webhookPerSecond)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("webhooks: take: %v", err)
		}
		return
	}
	if len(due) == 0 {
		return
	}
	sh := w.s.newEventShaper()
	targets := map[int64]*webhookTarget{}
	apiOff := map[int64]bool{}
	back := []int64{}
	now := time.Now()
	// what met an error before anything was sent: handed back, held or a
	// failed try (whyUnsent)
	unsent := func(d app.DueDelivery, err error, tried, held string) {
		switch whyUnsent(ctx, err) {
		case unsentBack:
			back = append(back, d.ID)
		case unsentTried:
			notMade(ctx, a, d, tried)
		default:
			if err := a.DeliveryHeld(context.WithoutCancel(ctx), d, held); err != nil {
				log.Printf("webhooks: delivery %d: %v", d.ID, err)
			}
		}
	}
	for _, d := range due {
		// the server is stopping: what is not sent yet goes back as it was
		// taken, for the next server (review 21f1e0c B34+B35-3)
		if ctx.Err() != nil {
			back = append(back, d.ID)
			continue
		}
		t := targets[d.EndpointID]
		if t == nil {
			t = &webhookTarget{}
			if t.ep, t.err = a.WebhookByID(ctx, d.EndpointID); t.err == nil {
				t.secrets, t.err = a.WebhookSecrets(ctx, t.ep)
			}
			if t.err == nil && t.ep.KeyID != nil {
				t.key, t.keyErr = a.OpenCallerByKeyID(ctx, *t.ep.KeyID)
			}
			targets[d.EndpointID] = t
		}
		switch {
		case gone(t.err) || t.err == nil && t.ep.Status != "active":
			_ = a.DropDelivery(ctx, d.ID, "the address was removed or turned off")
			continue
		// a secret that never opens counts as a failed try and waits, so
		// that it does not come back every second ahead of the address's
		// other deliveries (review a8647ba D-4); a database that did not
		// answer is our own trouble: held a minute, not a try
		case t.err != nil:
			log.Printf("webhooks: address %d: %v", d.EndpointID, t.err)
			unsent(d, t.err, "the address's signing secret could not be read", heldWords("read the address"))
			continue
		case t.keyErr != nil && !keyRefused(t.keyErr):
			log.Printf("webhooks: address %d's key: %v", d.EndpointID, t.keyErr)
			unsent(d, nil, "", heldWords("read the key that made the address"))
			continue
		}
		if why := keyStops(t, d.Event); why != "" {
			_ = a.DropDelivery(ctx, d.ID, why)
			continue
		}
		// the store turned 商家 API off since the event was handed out (GJ32)
		off, asked := apiOff[d.Event.BranchID]
		if !asked {
			on, err := a.OpenAPIOn(ctx, d.Event.BranchID)
			if err != nil && !gone(err) {
				log.Printf("webhooks: store %d: %v", d.Event.BranchID, err)
				unsent(d, err, "", heldWords("read the store"))
				continue
			}
			off = err == nil && !on
			apiOff[d.Event.BranchID] = off
		}
		if off {
			_ = a.DropDelivery(ctx, d.ID, "the store has its merchant API off")
			continue
		}
		if t.key != nil && d.Event.ObjectKind == "export" {
			e, err := a.OpenExportByID(ctx, d.Event.BranchID, d.Event.ObjectID)
			if err != nil && !gone(err) {
				log.Printf("webhooks: event %d: %v", d.Event.ID, err)
				unsent(d, nil, "", heldWords("read the export"))
				continue
			}
			if err == nil && !slices.Contains(keyExportKinds(t.key.User), e.Kind) {
				_ = a.DropDelivery(ctx, d.ID, "the key that made the address may not read this export")
				continue
			}
		}
		// the customers' contacts only while the key may see them now
		pii := t.ep.PII && (t.key == nil || t.key.Key.PII)
		body, err := sh.body(ctx, d.Event, pii)
		if err != nil {
			log.Printf("webhooks: event %d: %v", d.Event.ID, err)
			unsent(d, nil, "", heldWords("make the message"))
			continue
		}
		if !w.admit(d.EndpointID, now) {
			back = append(back, d.ID)
			continue
		}
		if kind, id := sh.piiRead(d.Event); pii && t.ep.KeyID != nil && id != 0 {
			_ = a.NotePIIReads(ctx, *t.ep.KeyID, kind, []int64{id})
		}
		wg.Add(1)
		go func(d app.DueDelivery, t *webhookTarget, body []byte) {
			defer wg.Done()
			defer w.done(d.EndpointID)
			r := w.post(ctx, t.ep.URL, evtID(d.Event.ID), t.secrets, body)
			if _, err := a.DeliveryDone(context.WithoutCancel(ctx), d, r); err != nil {
				log.Printf("webhooks: delivery %d: %v", d.ID, err)
			}
		}(d, t, body)
	}
	if err := a.ReleaseDeliveries(context.WithoutCancel(ctx), back); err != nil {
		log.Printf("webhooks: hand back: %v", err)
	}
}

// unsentWhat is what becomes of a delivery or a callback taken that met an
// error before anything was sent.
type unsentWhat int

const (
	// our own side failed for now (the database did not answer): it waits
	// a minute and is not a try
	unsentHeld unsentWhat = iota
	// the server is stopping: handed back as it was taken
	unsentBack
	// the secret never opens: a failed try (review a8647ba D-4)
	unsentTried
)

// whyUnsent sorts the error (nil: one of our own reads failed). A fault of
// our own side is not the address's failure: it was written as a failed
// try, which made the wait grow and started the days after which a working
// address is turned off and its owner told to mend it (review 21f1e0c
// B34+B35-3).
func whyUnsent(ctx context.Context, err error) unsentWhat {
	switch {
	case ctx.Err() != nil:
		return unsentBack
	case err != nil && app.SealUnreadable(err):
		return unsentTried
	}
	return unsentHeld
}

// heldWords is what a held delivery says in the records.
func heldWords(what string) string {
	return "not sent yet: our side could not " + what + " for now (tried again in a minute, not counted as a failed try)"
}

// notMade writes a delivery whose address's secret never opens as a failed try.
func notMade(ctx context.Context, a *app.App, d app.DueDelivery, why string) {
	if err := a.DeliveryNotMade(context.WithoutCancel(ctx), d, why); err != nil {
		log.Printf("webhooks: delivery %d: %v", d.ID, err)
	}
}

// partnerTarget is a partner as one turn sends to it.
type partnerTarget struct {
	p       *app.OpenPartner
	secrets []string
	err     error
}

// turnPartners sends the delivery platforms their callbacks (§7.3): the
// catalogs that settled first, then what is due. A partner is admitted as
// an address is, under its own number (negative, apart from the
// merchants' addresses).
func (w *WebhookSender) turnPartners(ctx context.Context, wg *sync.WaitGroup) {
	a := w.s.App
	if _, err := a.PartnerCatalogDue(ctx); err != nil {
		if ctx.Err() == nil {
			log.Printf("callbacks: catalogs: %v", err)
		}
		return
	}
	due, err := a.ClaimPartnerCallbacks(ctx, webhookTake, webhookPerSecond)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("callbacks: take: %v", err)
		}
		return
	}
	if len(due) == 0 {
		return
	}
	targets := map[int64]*partnerTarget{}
	back := []int64{}
	now := time.Now()
	unsent := func(d app.DueCallback, err error, tried, held string) {
		switch whyUnsent(ctx, err) {
		case unsentBack:
			back = append(back, d.ID)
		case unsentTried:
			callbackNotMade(ctx, a, d, tried)
		default:
			if err := a.PartnerCallbackHeld(context.WithoutCancel(ctx), d, held); err != nil {
				log.Printf("callbacks: %d: %v", d.ID, err)
			}
		}
	}
	for _, d := range due {
		// the server is stopping: handed back (review 21f1e0c B34+B35-3)
		if ctx.Err() != nil {
			back = append(back, d.ID)
			continue
		}
		t := targets[d.PartnerID]
		if t == nil {
			t = &partnerTarget{}
			if t.p, t.err = a.AdminOpenPartner(ctx, d.PartnerID); t.err == nil {
				t.secrets, t.err = a.PartnerCallbackSecrets(ctx, d.PartnerID)
			}
			targets[d.PartnerID] = t
		}
		switch {
		case gone(t.err) || t.err == nil && (t.p.Status != "active" || t.p.CallbackURL == "" || len(t.secrets) == 0):
			_ = a.DropPartnerCallback(ctx, d.ID, "the partner is paused or turned off, or has no callback address")
			continue
		case t.err != nil:
			// a secret that never opens: a failed try that waits, not one
			// taken every second (review a8647ba D-4); our own database
			// not answering: held, not a try
			log.Printf("callbacks: partner %d: %v", d.PartnerID, t.err)
			unsent(d, t.err, "the partner's signing secret could not be read", heldWords("read the partner"))
			continue
		}
		body, err := a.PartnerCallbackMessage(ctx, t.p, d)
		if err != nil {
			log.Printf("callbacks: %d: %v", d.ID, err)
			unsent(d, nil, "", heldWords("make the message"))
			continue
		}
		if !w.admit(-d.PartnerID, now) {
			back = append(back, d.ID)
			continue
		}
		wg.Add(1)
		go func(d app.DueCallback, t *partnerTarget, body []byte) {
			defer wg.Done()
			defer w.done(-d.PartnerID)
			r := w.post(ctx, t.p.CallbackURL, app.CallbackMessageID(d.ID), t.secrets, body)
			if err := a.PartnerCallbackDone(context.WithoutCancel(ctx), d, r); err != nil {
				log.Printf("callbacks: %d: %v", d.ID, err)
			}
		}(d, t, body)
	}
	if err := a.ReleasePartnerCallbacks(context.WithoutCancel(ctx), back); err != nil {
		log.Printf("callbacks: hand back: %v", err)
	}
}

// turnOps sends the platform's ops keys what they hear (batches done,
// posts decided: docs/OPS_API_DESIGN.md YY34, YY41), each key admitted as
// an address is, under its own number apart from the others.
func (w *WebhookSender) turnOps(ctx context.Context, wg *sync.WaitGroup) {
	a := w.s.App
	due, err := a.ClaimOpsCallbacks(ctx, webhookTake, webhookPerSecond)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("ops callbacks: take: %v", err)
		}
		return
	}
	targets := map[int64]*app.OpsHookTarget{}
	errs := map[int64]error{}
	back := []int64{}
	now := time.Now()
	for _, d := range due {
		if ctx.Err() != nil {
			back = append(back, d.ID)
			continue
		}
		t, seen := targets[d.KeyID]
		if !seen {
			t, errs[d.KeyID] = a.OpsHookTargetOf(ctx, d.KeyID)
			targets[d.KeyID] = t
		}
		terr := errs[d.KeyID]
		switch {
		case gone(terr) || terr == nil && !t.Working:
			_ = a.DropOpsCallback(ctx, d.ID, "the key was revoked or has no address any more")
			continue
		case terr != nil:
			log.Printf("ops callbacks: key %d: %v", d.KeyID, terr)
			switch whyUnsent(ctx, terr) {
			case unsentBack:
				back = append(back, d.ID)
			case unsentTried:
				_ = a.OpsCallbackDone(context.WithoutCancel(ctx), d, app.DeliveryResult{Error: "the key's signing secret could not be read"})
			default:
				_ = a.OpsCallbackHeld(context.WithoutCancel(ctx), d, heldWords("read the key"))
			}
			continue
		}
		body, err := app.OpsCallbackMessage(d)
		if err != nil {
			log.Printf("ops callbacks: %d: %v", d.ID, err)
			_ = a.OpsCallbackHeld(context.WithoutCancel(ctx), d, heldWords("make the message"))
			continue
		}
		slot := opsSlot(d.KeyID)
		if !w.admit(slot, now) {
			back = append(back, d.ID)
			continue
		}
		wg.Add(1)
		go func(d app.DueOpsCallback, t *app.OpsHookTarget, body []byte) {
			defer wg.Done()
			defer w.done(slot)
			r := w.post(ctx, t.URL, app.OpsCallbackID(d.ID), t.Secrets, body)
			if err := a.OpsCallbackDone(context.WithoutCancel(ctx), d, r); err != nil {
				log.Printf("ops callbacks: %d: %v", d.ID, err)
			}
		}(d, t, body)
	}
	if err := a.ReleaseOpsCallbacks(context.WithoutCancel(ctx), back); err != nil {
		log.Printf("ops callbacks: hand back: %v", err)
	}
}

func callbackNotMade(ctx context.Context, a *app.App, d app.DueCallback, why string) {
	if err := a.PartnerCallbackNotMade(context.WithoutCancel(ctx), d, why); err != nil {
		log.Printf("callbacks: %d: %v", d.ID, err)
	}
}

// TestPartner posts a callback.test to the partner's address now, outside
// the records.
func (w *WebhookSender) TestPartner(ctx context.Context, p *app.OpenPartner) (app.DeliveryResult, error) {
	secrets, err := w.s.App.PartnerCallbackSecrets(ctx, p.ID)
	if err != nil {
		return app.DeliveryResult{}, err
	}
	rnd := make([]byte, 6)
	_, _ = rand.Read(rnd)
	id := "cb_test_" + hex.EncodeToString(rnd)
	body, err := json.Marshal(map[string]any{"id": id, "type": "callback.test", "created_at": time.Now().UTC().Format(time.RFC3339),
		"api_version": "v1", "data": map[string]any{"message": "a test from Hippo Order: the address is reached and the signature can be checked"}})
	if err != nil {
		return app.DeliveryResult{}, err
	}
	return w.post(ctx, p.CallbackURL, id, secrets, body), nil
}

// post sends one message and says what came of it.
func (w *WebhookSender) post(ctx context.Context, url, msgID string, secrets []string, body []byte) app.DeliveryResult {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), webhookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return app.DeliveryResult{Error: "the address cannot be used"}
	}
	ts := time.Now().Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "HippoOrder-Webhooks/1")
	req.Header.Set("webhook-id", msgID)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("webhook-signature", webhookSignature(secrets, msgID, ts, body))
	start := time.Now()
	resp, err := w.client().Do(req)
	ms := int(time.Since(start).Milliseconds())
	if err != nil {
		return app.DeliveryResult{Error: webhookErrText(err), Ms: ms}
	}
	defer resp.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	r := app.DeliveryResult{OK: resp.StatusCode >= 200 && resp.StatusCode < 300, Code: resp.StatusCode, Ms: ms}
	if !r.OK {
		r.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			r.Error += ": redirects are not followed"
		} else if t := strings.TrimSpace(string(head)); t != "" && utf8.ValidString(t) {
			r.Error += ": " + truncateRunes(t, 200)
		}
	}
	return r
}

func webhookErrText(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, safeurl.ErrNotPublic):
		return safeurl.ErrNotPublic.Error()
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "no answer in 10 seconds"
	}
	return truncateRunes(err.Error(), 300)
}

// Test sends a webhook.test to the address now, outside the records.
func (w *WebhookSender) Test(ctx context.Context, ep *app.WebhookEndpoint) (app.DeliveryResult, error) {
	secrets, err := w.s.App.WebhookSecrets(ctx, ep)
	if err != nil {
		return app.DeliveryResult{}, err
	}
	rnd := make([]byte, 6)
	_, _ = rand.Read(rnd)
	m := webhookMessage{ID: "evt_test_" + hex.EncodeToString(rnd), Type: "webhook.test", CreatedAt: time.Now().UTC().Format(time.RFC3339),
		APIVersion: "v1", Data: webhookData{ObjectType: "test", ObjectID: "0",
			Object:   map[string]any{"message": "a test from Hippo Order: the address is reached and the signature can be checked"},
			Previous: map[string]any{}}}
	if len(ep.BranchIDs) > 0 {
		m.StoreID = sid(ep.BranchIDs[0])
	}
	body, err := json.Marshal(m)
	if err != nil {
		return app.DeliveryResult{}, err
	}
	return w.post(ctx, ep.URL, m.ID, secrets, body), nil
}
