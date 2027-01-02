package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// The number on "消息" is counted without building the list, and a hint has
// only the rows it names read (docs/IM_PERF_DESIGN.md LT9). inboxSame says
// that both are what the whole list says: the same numbers in every part, the
// same rows. The tests of each kind of conversation call inboxShaken at their
// end, which asks it again and again with everything that decides changed at
// random: what is read and by whom it was written last, what is closed and
// when, muted, archived, taken out of the archive, marked, pinned.

func inboxSame(t *testing.T, who int64, scope *app.InboxScope) *app.Inbox {
	t.Helper()
	ctx, a := context.Background(), testApp
	all, err := a.CustomerInbox(ctx, who, scope)
	noErr(t, err)
	u, err := a.CustomerUnread(ctx, who, scope)
	noErr(t, err)
	p := all.Parts()
	want := app.Unread{Support: p[app.InboxSupport], Riders: p[app.InboxRider], Groups: p[app.InboxGroup],
		Deals: p[app.InboxDeal] + p[app.InboxJob] + p[app.InboxHiring] + p[app.InboxYp], DMs: p[app.InboxDM] + p[app.InboxOps] + p[app.InboxTelegram],
		Notices: p[app.InboxNotices], Total: all.Unread, Chats: all.Unread - p[app.InboxNotices]}
	if *u != want {
		t.Fatalf("customer %d scope %+v: the number alone says %+v, the list %+v\n%s", who, scope, *u, want, inboxLines(all))
	}
	// some of the rows by name, and one that is nobody's
	names := []app.InboxConv{{Kind: app.InboxDM, ID: 1 << 40}}
	var rows []*app.InboxRow
	for _, r := range all.Rows {
		if rand.IntN(3) == 0 {
			continue
		}
		id := r.ID
		if r.Kind == app.InboxRider {
			id, err = a.CustomerOrderOfNo(ctx, who, r.Key)
			noErr(t, err)
		}
		names = append(names, app.InboxConv{Kind: r.Kind, ID: id})
		rows = append(rows, r)
	}
	some, err := a.InboxRowsOf(ctx, who, scope, names)
	noErr(t, err)
	if some.Unread != all.Unread || some.ArchivedUnread != all.ArchivedUnread || some.Pins != all.Pins {
		t.Fatalf("customer %d scope %+v: the numbers beside some rows: %d %d %d, the list's %d %d %d\n%s", who, scope,
			some.Unread, some.ArchivedUnread, some.Pins, all.Unread, all.ArchivedUnread, all.Pins, inboxLines(all))
	}
	if got, exp := toJSON(t, some.Rows), toJSON(t, rows); got != exp && len(some.Rows)+len(rows) > 0 {
		t.Fatalf("customer %d scope %+v: rows by name\n%s\nthe list's\n%s", who, scope, got, exp)
	}
	return all
}

func inboxLines(in *app.Inbox) string {
	type line struct {
		Kind                             string
		ID                               int64
		Key                              string
		Unread                           int
		Red, Pinned, Muted, Arch, Marked bool
	}
	var out []byte
	for _, r := range in.Rows {
		b, _ := json.Marshal(line{r.Kind, r.ID, r.Key, r.Unread, r.Red, r.Pinned, r.Muted, r.Archived, r.Marked})
		out = append(append(out, b...), '\n')
	}
	return string(out)
}

// inboxShaken changes what decides the numbers of this customer's inbox at
// random, twenty times over or more, and asks inboxSame each time, also for the page
// of each store they talk with. kinds: what must have been on the list, or
// the test looked at nothing.
func inboxShaken(t *testing.T, who int64, kinds ...string) {
	t.Helper()
	ctx, a := context.Background(), testApp
	const often = `(random() < 0.5)`
	const lately = `(now() - random() * interval '72 hours')`
	shake := []string{
		`UPDATE chat_threads SET customer_unread = floor(random()*3), last_sender = CASE WHEN ` + often + ` THEN 'store' ELSE 'customer' END, last_at = ` + lately + `,
			customer_hidden_at = CASE WHEN random() < 0.2 THEN ` + lately + ` END WHERE customer_id=$1`,
		`UPDATE support_threads SET party_unread = floor(random()*3) WHERE party = 'c_' || $1::bigint`,
		`UPDATE rider_threads SET customer_unread = floor(random()*3), last_sender = CASE WHEN ` + often + ` THEN 'rider' ELSE 'customer' END, last_at = ` + lately + `,
			ended_at = CASE WHEN random() < 0.7 THEN ` + lately + ` END WHERE customer_id=$1`,
		`UPDATE chat_group_members m SET read_seq = floor(random()*(g.last_seq+1)), alert_seq = floor(random()*(g.last_seq+1)), rush_at = CASE WHEN random() < 0.2 THEN now() END,
			notify_mode = CASE WHEN g.kind = 'own' THEN (ARRAY['', 'all', 'mention', 'off'])[1+floor(random()*4)] ELSE m.notify_mode END
			FROM chat_groups g WHERE g.id = m.group_id AND m.customer_id=$1`,
		`UPDATE deal_threads SET customer_unread = floor(random()*3), other_unread = floor(random()*3), last_at = ` + lately + `,
			closes_at = CASE WHEN ` + often + ` THEN now() + (random() - 0.7) * interval '60 days' END WHERE customer_id=$1 OR seller_id=$1`,
		// some of the private chats others began are strangers', some taken, some let be (strangers.go)
		`UPDATE deal_threads SET other_accepted_at = CASE WHEN ` + often + ` THEN now() END, other_ignored_at = CASE WHEN random() < 0.2 THEN now() END WHERE kind = 'member' AND seller_id=$1`,
		`UPDATE telegram_chats SET unread = floor(random()*3), last_at = ` + lately + `, accepted_at = CASE WHEN ` + often + ` THEN now() END,
			blocked_at = CASE WHEN random() < 0.2 THEN now() END WHERE customer_id=$1`,
		`UPDATE hire_applications SET status = (ARRAY['new', 'talking', 'hired', 'rejected', 'withdrawn', 'closed'])[1+floor(random()*6)] WHERE customer_id=$1 OR poster_id=$1`,
		`UPDATE customer_messages SET read_at = CASE WHEN ` + often + ` THEN now() END WHERE customer_id=$1`,
		`INSERT INTO inbox_prefs (customer_id, kind, conv_id)
			SELECT $1, 'store', id FROM chat_threads WHERE customer_id=$1
			UNION ALL SELECT $1, 'support', 0 UNION ALL SELECT $1, 'notices', 0
			UNION ALL SELECT $1, 'rider', order_id FROM rider_threads WHERE customer_id=$1
			UNION ALL SELECT $1, 'group', group_id FROM chat_group_members WHERE customer_id=$1
			UNION ALL SELECT $1, CASE kind WHEN 'member' THEN 'dm' WHEN 'yp' THEN 'yp' WHEN 'ops' THEN 'ops' ELSE 'deal' END, id FROM deal_threads
				WHERE (customer_id=$1 OR seller_id=$1) AND kind <> 'application'
			UNION ALL SELECT $1, 'telegram', id FROM telegram_chats WHERE customer_id=$1
			UNION ALL SELECT $1, CASE WHEN poster_id=$1 THEN 'hiring' ELSE 'job' END, id FROM hire_applications WHERE customer_id=$1 OR poster_id=$1
			ON CONFLICT DO NOTHING`,
		`UPDATE inbox_prefs SET pinned_at = CASE WHEN random() < 0.3 THEN ` + lately + ` END, archived_at = CASE WHEN kind <> 'notices' AND random() < 0.4 THEN ` + lately + ` END,
			kept_at = CASE WHEN random() < 0.4 THEN ` + lately + ` END, muted_until = CASE WHEN random() < 0.4 THEN now() + (random() - 0.5) * interval '8 hours' END,
			marked_unread = random() < 0.3 WHERE customer_id=$1`,
	}
	scopes := []*app.InboxScope{nil}
	rows, err := a.DB.Query(ctx, `SELECT t.branch_id, coalesce(t.brand_id, (SELECT x.id FROM brands x WHERE x.branch_id = t.branch_id AND x.is_main)) FROM chat_threads t WHERE customer_id=$1
		UNION SELECT g.branch_id, g.brand_id FROM chat_groups g JOIN chat_group_members m ON m.group_id = g.id WHERE m.customer_id=$1 AND g.kind = 'fan'
		UNION SELECT t.branch_id, o.brand_id FROM rider_threads t JOIN orders o ON o.id = t.order_id WHERE t.customer_id=$1`, who)
	noErr(t, err)
	for rows.Next() {
		s := &app.InboxScope{}
		noErr(t, rows.Scan(&s.BranchID, &s.BrandID))
		scopes = append(scopes, s)
	}
	noErr(t, rows.Err())
	seen := map[string]bool{}
	unread, archived := 0, 0
	look := func() {
		t.Helper()
		for _, s := range scopes {
			in := inboxSame(t, who, s)
			for _, r := range in.Rows {
				seen[r.Kind] = true
			}
			unread, archived = unread+in.Unread, archived+in.ArchivedUnread
		}
	}
	look()
	// at least 20 times, and until both numbers were something: of one
	// conversation the one in the archive has its luck to wait for
	for i := 0; i < 20 || len(kinds) > 0 && (unread == 0 || archived == 0) && i < 400; i++ {
		for _, sql := range shake {
			_, err := a.DB.Exec(ctx, sql, who)
			noErr(t, err)
		}
		look()
	}
	if i := slices.IndexFunc(kinds, func(k string) bool { return !seen[k] }); i >= 0 {
		t.Fatalf("no %s on the list: %v", kinds[i], seen)
	}
	if len(kinds) > 0 && (unread == 0 || archived == 0) {
		t.Fatalf("nothing counted: %d unread, %d in the archive", unread, archived)
	}
}

// A customer with a bit of everything that takes no more than a few rows:
// two stores, the platform, the notices. The other kinds are looked at by
// their own tests.
func TestInboxCountSame(t *testing.T) {
	ctx, a := context.Background(), need(t)
	one, two := newStore(t, false), newStore(t, false)
	who, _ := customer(t)
	for _, s := range []*store{one, two} {
		_, err := a.DB.Exec(ctx, `INSERT INTO chat_threads (customer_id, branch_id, last_kind, last_text, last_sender, last_at, msg_count, customer_unread)
			VALUES ($1, $2, 'text', '好的', 'store', now(), 1, 1)`, who, s.branchID)
		noErr(t, err)
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO support_threads (party, customer_id, last_kind, last_text, last_sender, last_at, msg_count, party_unread)
		VALUES ('c_' || $1::bigint, $1, 'text', '您好', 'platform', now(), 1, 1)`, who)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO customer_messages (customer_id, kind, title) SELECT $1, 'order', '通知' FROM generate_series(1, 4)`, who)
	noErr(t, err)
	// the one with an order under way: a message about it comes out of the archive
	o := one.place(t, "delivery", []app.QuoteLineInput{{ItemID: one.water, Qty: 1}})
	_, err = a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, who)
	noErr(t, err)
	inboxShaken(t, who, app.InboxStore, app.InboxSupport, app.InboxNotices)

	// nobody's inbox: nothing, and no error
	none, _ := customer(t)
	if in := inboxSame(t, none, nil); len(in.Rows) != 0 || in.Unread != 0 {
		t.Fatalf("a new customer's inbox: %s", inboxLines(in))
	}
}

// hintsHeard listens to the hints; the answer gives those sent since the last call.
func hintsHeard(t *testing.T) func() []app.Event {
	t.Helper()
	ctx, a := context.Background(), testApp
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	noErr(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	_, err = conn.Exec(ctx, "LISTEN "+app.NotifyChannel)
	noErr(t, err)
	return func() (out []app.Event) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `SELECT pg_notify($1, '{"c":-1}')`, app.NotifyChannel)
		noErr(t, err)
		for {
			wait, stop := context.WithTimeout(ctx, 5*time.Second)
			n, err := conn.WaitForNotification(wait)
			stop()
			noErr(t, err)
			var ev app.Event
			noErr(t, json.Unmarshal([]byte(n.Payload), &ev))
			if ev.CustomerID == -1 {
				return out
			}
			out = append(out, ev)
		}
	}
}

// What happens in a conversation is told with its name, the one the inbox's
// row has (a stream with a name has one row read, one without the whole
// list), to each side its own; a notice is told too.
func TestCustomerHintsNamed(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	s := newStore(t, false)
	o, _ := riderChatOrder(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, bob)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET customer_id=$2 WHERE order_id=$1`, o.ID, bob)
	noErr(t, err)

	heard := hintsHeard(t)
	// what bob's and ann's streams were told since the last time
	told := func() map[int64][]string {
		t.Helper()
		out := map[int64][]string{}
		for _, ev := range heard() {
			if (ev.CustomerID == ann || ev.CustomerID == bob) && ev.Typing == nil && ev.Chat == nil && !slices.Contains(out[ev.CustomerID], ev.Conv) {
				out[ev.CustomerID] = append(out[ev.CustomerID], ev.Conv)
			}
		}
		return out
	}
	rows := func(who int64) (keys []string) {
		in, err := a.CustomerInbox(ctx, who, nil)
		noErr(t, err)
		for _, r := range in.Rows {
			k := r.Key
			if k == "" {
				k = fmt.Sprint(r.ID)
			}
			if r.Kind == app.InboxNotices {
				keys = append(keys, r.Kind)
				continue
			}
			keys = append(keys, r.Kind+":"+k)
		}
		return keys
	}
	check := func(what string, who int64, want string) {
		t.Helper()
		got := told()[who]
		if !slices.Equal(got, []string{want}) || !slices.Contains(rows(who), want) {
			t.Fatalf("%s: told of %q, want %q; the rows %q", what, got, want, rows(who))
		}
	}
	told()

	dm := dmStart(t, ann, bob)
	dmStart(t, bob, ann) // he looked her up too: no stranger's (strangers.go)
	told()
	noErr(t, dmSay(ann, dm, "在吗"))
	check("a private message", bob, fmt.Sprintf("dm:%d", dm))
	_, err = say(ann, gid, "大家好")
	noErr(t, err)
	check("a small group's message", bob, fmt.Sprintf("group:%d", gid))
	_, err = a.RiderChatSend(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, app.RiderChatInput{Kind: "text", Text: "到楼下了", ClientID: uniq("h")})
	noErr(t, err)
	check("the rider's message", bob, "rider:"+o.OrderNo)
	noErr(t, a.TellForTest(ctx, bob))
	check("a notice", bob, app.InboxNotices)
}
