package app

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// "正在输入…" (docs/IM_UX_DESIGN.md §6.14). While one side of a one-to-one
// conversation writes, its page tells the server every few seconds and the
// other side hears it over the live stream; nothing is stored. A store's
// customer sees "正在输入…", never which member of the staff writes; the
// message assistant shows "助手正在输入…" while it thinks of an answer.
// Groups have none.

// Typing is the hint, as the side told reads it.
type Typing struct {
	Kind string `json:"k"`            // store, support, rider, deal, job
	ID   int64  `json:"id,omitempty"` // the conversation as that side knows it
	// No is a rider chat's order number: the customer's page knows it so
	// (docs/ORDER_NO_DESIGN.md §5.2)
	No    string `json:"no,omitempty"`
	Party string `json:"p,omitempty"` // support, for the platform: c_<id> or s_<id>
	Who   string `json:"w"`           // customer, store, platform, rider, bot
	Secs  int    `json:"s,omitempty"` // how long it holds; 6 when 0
	// Act: video while a video is on its way ("正在发送视频…",
	// docs/CHAT_VIDEO_DESIGN.md §6.6); "" while writing
	Act string `json:"a,omitempty"`
}

// typingActKey carries what the writer does (Typing.Act).
type typingActKey struct{}

// WithTypingAct says what the writer of a typing hint does: "video" sends a
// video; anything else writes.
func WithTypingAct(ctx context.Context, act string) context.Context {
	if act != "video" {
		return ctx
	}
	return context.WithValue(ctx, typingActKey{}, act)
}

func typingActOf(ctx context.Context) string {
	act, _ := ctx.Value(typingActKey{}).(string)
	return act
}

// acting puts what the writer does on the hint, and answers the key of its
// own once-a-second: a video's is heard at once after a word.
func acting(ctx context.Context, key string, t *Typing) string {
	act := typingActOf(ctx)
	if t != nil && act != "" {
		// the page says it every 5 seconds while the pieces go
		t.Act, t.Secs = act, 8
	}
	return key + act
}

// TypingGap is how often a page may say it is still writing. Pages say it
// every 3 seconds; they start again at once after a message, which this
// lets through.
const TypingGap = time.Second

var (
	typingSeen  sync.Map // who and where -> when last told
	typingCount atomic.Int64
)

// typingSoon says the same writer was told about a moment ago: once every
// TypingGap is enough. Old entries are dropped now and then.
func typingSoon(key string) bool {
	now := time.Now()
	if v, ok := typingSeen.Load(key); ok && now.Sub(v.(time.Time)) < TypingGap {
		return true
	}
	typingSeen.Store(key, now)
	if typingCount.Add(1)%500 == 0 {
		typingSeen.Range(func(k, v any) bool {
			if now.Sub(v.(time.Time)) > time.Minute {
				typingSeen.Delete(k)
			}
			return true
		})
	}
	return false
}

// typingDone: a message went, so the writer's next "正在输入…" is news at once
func typingDone(key string) { typingSeen.Delete(key) }

// typingSent is typingDone for a store's chat or support message, by who
// sent it to whom (c_5, b_2, s_2, p_1). Without it a writer who starts the
// next message within a second of the last one is not heard: the page
// starts counting again when it sends, and so must the server.
func typingSent(send, recv string) {
	kind, id := imParty(send)
	switch kind {
	case "customer":
		// "c5s<slug>" on the store's page, "c5store<thread>" and "c5support0" from the inbox
		pre := "c" + idStr(id)
		typingSeen.Range(func(k, _ any) bool {
			if key := k.(string); len(key) > len(pre) && key[:len(pre)] == pre && (key[len(pre)] < '0' || key[len(pre)] > '9') {
				typingSeen.Delete(k)
			}
			return true
		})
	case "store":
		if _, cid := imParty(recv); cid != 0 {
			typingDone("b" + idStr(id) + "c" + idStr(cid))
		}
	case "desk":
		typingDone("s" + idStr(id))
	case "platform":
		typingDone("p" + recv)
	}
}

func (a *App) tellTyping(ctx context.Context, key string, ev Event) error {
	if typingSoon(acting(ctx, key, ev.Typing)) {
		return nil
	}
	return notify(ctx, a.DB, ev)
}

// CustomerTyping: a customer writes in one of their conversations. id is the
// conversation as their inbox names it (inbox.go): the thread of a store
// chat, 0 for support, the order of a rider chat, the thread of a deal, the
// application of a job.
func (a *App) CustomerTyping(ctx context.Context, customerID int64, kind string, id int64) error {
	key := "c" + idStr(customerID) + kind + idStr(id)
	switch kind {
	case InboxStore:
		var bid int64
		err := a.DB.QueryRow(ctx, `SELECT branch_id FROM chat_threads WHERE id=$1 AND customer_id=$2`, id, customerID).Scan(&bid)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// the store's desk knows the conversation by the customer
		return a.tellTyping(ctx, key, Event{BranchID: bid, Brand: chatBrandOf(ctx, a.DB, bid, customerID),
			Typing: &Typing{Kind: InboxStore, ID: customerID, Who: "customer"}})
	case InboxSupport:
		return a.tellTyping(ctx, key, Event{Platform: true, Typing: &Typing{Kind: InboxSupport, Party: CustomerParty(customerID), Who: "customer"}})
	case InboxRider:
		return a.RiderChatTyping(ctx, RiderChatViewer{CustomerID: customerID}, id)
	case InboxDeal:
		if _, err := a.MyListingThread(ctx, customerID, id); err != nil {
			return err
		}
		return a.DealTyping(ctx, DealParty{CustomerID: customerID}, id)
	case InboxDM:
		if _, err := a.MyMemberThread(ctx, customerID, id); err != nil {
			return err
		}
		return a.DealTyping(ctx, DealParty{CustomerID: customerID}, id)
	case InboxYp:
		if _, err := a.MyYpAskThread(ctx, customerID, id); err != nil {
			return err
		}
		return a.DealTyping(ctx, DealParty{CustomerID: customerID}, id)
	case InboxOps:
		if _, err := a.MyOpsChatThread(ctx, customerID, id); err != nil {
			return err
		}
		return a.DealTyping(ctx, DealParty{CustomerID: customerID}, id)
	case InboxJob:
		t, err := a.MyApplicationThread(ctx, customerID, id)
		if err != nil {
			return err
		}
		return a.DealTyping(ctx, DealParty{CustomerID: customerID}, t)
	case InboxHiring:
		t, err := a.MyHiringThread(ctx, customerID, id)
		if err != nil {
			return err
		}
		return a.DealTyping(ctx, DealParty{CustomerID: customerID}, t)
	}
	return ErrValidation("this conversation has no typing")
}

// CustomerChatTyping: the customer writes on a store's chat page, which has
// no conversation yet before the first message.
func (a *App) CustomerChatTyping(ctx context.Context, customerID int64, slug string) error {
	ty := &Typing{Kind: InboxStore, ID: customerID, Who: "customer"}
	if typingSoon(acting(ctx, "c"+idStr(customerID)+"s"+slug, ty)) {
		return nil
	}
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return err
	}
	return notify(ctx, a.DB, Event{BranchID: b.ID, Brand: chatBrandOf(ctx, a.DB, b.ID, customerID), Typing: ty})
}

// StoreTyping: someone at the store's desk writes to a customer.
func (a *App) StoreTyping(ctx context.Context, branchID, customerID int64) error {
	var act Typing
	if typingSoon(acting(ctx, "b"+idStr(branchID)+"c"+idStr(customerID), &act)) {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, branchID, customerID)
	if err != nil {
		return err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := notify(ctx, a.DB, Event{CustomerID: customerID, Typing: &Typing{Kind: InboxStore, ID: id, Who: "store", Act: act.Act, Secs: act.Secs}}); err != nil {
			return err
		}
	}
	return nil
}

// StoreSupportTyping: a store writes to the platform.
func (a *App) StoreSupportTyping(ctx context.Context, branchID int64) error {
	return a.tellTyping(ctx, "s"+idStr(branchID), Event{Platform: true,
		Typing: &Typing{Kind: InboxSupport, Party: StoreParty(branchID), Who: "store"}})
}

// PlatformTyping: an administrator answers a customer or a store.
func (a *App) PlatformTyping(ctx context.Context, party string) error {
	kind, id, err := a.supportParty(ctx, party)
	if err != nil {
		return err
	}
	ev := Event{Typing: &Typing{Kind: InboxSupport, Who: "platform"}}
	if kind == "store" {
		ev.BranchID = id
	} else {
		ev.CustomerID = id
	}
	return a.tellTyping(ctx, "p"+party, ev)
}

// RiderChatTyping: the customer or the rider writes about an order. A
// rider who was replaced, and the store's page, only read.
func (a *App) RiderChatTyping(ctx context.Context, v RiderChatViewer, orderID int64) error {
	side := v.side()
	if side != "customer" && side != "rider" {
		return nil
	}
	t, err := riderThreadFor(ctx, a.DB, v, orderID, false)
	// open as long as a message can still go: the window after the delivery
	// (review 5b80f72 B19-5)
	if err != nil || t.former || !t.open(a.riderChatWindow()) {
		return err
	}
	// the rider knows the order by its id, the customer by its number
	ev := Event{Typing: &Typing{Kind: InboxRider, No: t.OrderNo, Who: side}, CustomerID: t.CustomerID}
	if side == "customer" {
		ty := &Typing{Kind: InboxRider, ID: orderID, Who: side}
		if t.RiderID == 0 {
			return nil
		}
		ev = Event{Typing: ty, RiderIDs: []int64{t.RiderID}}
	}
	return a.tellTyping(ctx, side+idStr(orderID), ev)
}

// DealTyping: a side of a second-hand deal or of a job application writes.
// The seller and the buyer know a deal by its thread, both sides of a job by
// the application.
func (a *App) DealTyping(ctx context.Context, p DealParty, threadID int64) error {
	t, err := loadDealThread(ctx, a.DB, threadID, false)
	if err != nil {
		return err
	}
	if !t.belongs(p) {
		return errDealNotFound
	}
	if !t.open() {
		return nil
	}
	if t.Kind == "member" && t.sideOf(p) == "other" {
		// nor whether they are here, before the chat is taken (docs/CONTACTS_DESIGN.md LX19)
		if waits, err := dmWaits(ctx, a.DB, t); err != nil || waits {
			return err
		}
	}
	kind, id := InboxDeal, t.ID
	if t.ApplicationID != 0 {
		kind, id = InboxJob, t.ApplicationID
	}
	if t.Kind == "member" {
		kind = InboxDM
	}
	if t.Kind == "yp" {
		kind = InboxYp
	}
	if t.Kind == "ops" {
		kind = InboxOps
	}
	ty := &Typing{Kind: kind, ID: id, Who: "customer"}
	var ev Event
	switch {
	case t.sideOf(p) == "other": // the store or the seller, to the applicant or the buyer
		if p.BranchID != 0 {
			ty.Who = "store"
		}
		ev = Event{CustomerID: t.CustomerID, Typing: ty}
	case t.BranchID != 0:
		ev = Event{BranchID: t.BranchID, Typing: ty}
	default:
		if t.ApplicationID != 0 { // to the person who posted the job: their side of it
			ty.Kind = InboxHiring
		}
		ev = Event{CustomerID: t.SellerID, Typing: ty}
	}
	return a.tellTyping(ctx, t.sideOf(p)+"d"+idStr(threadID), ev)
}

// botTyping: the assistant is about to think of an answer (§6.14, Q16).
func (a *App) botTyping(ctx context.Context, c *assistCase) {
	ty := &Typing{Kind: c.Kind, Who: "bot", Secs: 20}
	ev := Event{Typing: ty}
	switch {
	case c.Kind == InboxStore:
		ty.ID, ev.CustomerID = c.ThreadID, c.CustomerID
	case c.CustomerID != 0:
		ev.CustomerID = c.CustomerID
	case c.BranchID != 0:
		ev.BranchID = c.BranchID
	default:
		return
	}
	_ = notify(ctx, a.DB, ev) // only a hint
}

func idStr(n int64) string { return strconv.FormatInt(n, 10) }
