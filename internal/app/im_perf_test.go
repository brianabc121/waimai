package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// LT1 (docs/IM_PERF_DESIGN.md): a page of messages is the same as with the
// query before, which looked the id up again for each message of the
// conversation: by the server's id, by a client id both sides used, by one
// another conversation has, older, newer, after the customer removed the
// conversation.
func TestChatMessagesSameAsBefore(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	other, _ := customer(t)
	cIM, bIM, oIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID), fmt.Sprintf("c_%d", other)
	var mine, theirs, desk int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2) RETURNING id`, cid, s.branchID).Scan(&mine))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2) RETURNING id`, other, s.branchID).Scan(&theirs))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO support_threads (party, customer_id) VALUES ($1, $2) RETURNING id`, cIM, cid).Scan(&desk))
	tag := uniq("lt")
	// 70 messages in turns between the conversations: every seventh has the
	// client id of the one before the last, one the server's id of another
	for _, x := range []struct{ table, ours string }{{"chat_messages", "store"}, {"support_messages", "platform"}} {
		_, err := a.DB.Exec(ctx, `INSERT INTO `+x.table+` (thread_id, sender, kind, body, im_msg_id, client_msg_id, sent_at)
			SELECT CASE WHEN i % 5 = 0 THEN $2::bigint ELSE $1 END, CASE WHEN i % 2 = 0 THEN $4 ELSE 'customer' END, 'text', 'number ' || i, $3 || '-' || i,
				$3 || CASE WHEN i % 7 = 0 THEN 'c' || i - 2 WHEN i = 33 THEN '-' || 12 ELSE 'c' || i END, now() - (80 - i) * interval '1 minute'
			FROM generate_series(1, 70) i`, map[string]int64{"chat_messages": mine, "support_messages": desk}[x.table],
			map[string]int64{"chat_messages": theirs, "support_messages": desk}[x.table], tag+x.table, x.ours)
		noErr(t, err)
	}
	type side struct{ self, peer, table, thread string }
	ids := func(table string) (out []int64) {
		rows, err := a.DB.Query(ctx, `SELECT id FROM `+table+` WHERE im_msg_id LIKE $1 ORDER BY id`, tag+table+"-%")
		noErr(t, err)
		out, err = pgx.CollectRows(rows, pgx.RowTo[int64])
		noErr(t, err)
		return out
	}
	hidden := false
	check := func(x side, q app.ChatQuery, by string) {
		t.Helper()
		where, args := "", []any{}
		order, limit := "DESC", 30
		switch {
		case q.ID != "":
			where, args, limit = ` AND m.id = (SELECT x.id FROM `+x.table+` x WHERE x.thread_id = m.thread_id AND (x.client_msg_id = $1 OR x.im_msg_id = $1)
				ORDER BY (x.im_msg_id = $1) DESC, x.id LIMIT 1)`, []any{q.ID}, 1
		case q.After > 0:
			where, args, order, limit = ` AND m.id > $1`, []any{q.After}, "ASC", 200
		case q.Before > 0:
			// (the page named the oldest it showed by its id)
			where, args = ` AND m.id < COALESCE((SELECT x.id FROM `+x.table+` x WHERE x.thread_id = m.thread_id AND (x.client_msg_id = $1 OR x.im_msg_id = $1)
				ORDER BY (x.im_msg_id = $1) DESC, x.id LIMIT 1), 0)`, []any{by}
		}
		if hidden && x.self == cIM && x.table == "chat_messages" {
			where += ` AND m.sent_at > (SELECT customer_hidden_at FROM chat_threads WHERE id = m.thread_id)`
		}
		rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT m.id FROM %s m WHERE m.thread_id = %s%s ORDER BY m.id %s LIMIT %d`, x.table, x.thread, where, order, limit+1), args...)
		noErr(t, err)
		want, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		noErr(t, err)
		wantEnd := len(want) <= limit
		want = want[:min(limit, len(want))]
		if order == "DESC" {
			slices.Reverse(want)
		}
		list, end, err := a.ChatMessages(ctx, x.self, x.peer, q)
		noErr(t, err)
		got := make([]int64, len(list))
		for i := range list {
			got[i] = list[i].Seq
		}
		if !slices.Equal(got, want) || q.ID == "" && q.After == 0 && end != wantEnd {
			t.Errorf("%s reads %s %+v: %v (end %v), want %v (end %v)", x.self, x.table, q, got, end, want, wantEnd)
		}
	}
	sides := []side{
		{cIM, bIM, "chat_messages", fmt.Sprint(mine)}, {bIM, cIM, "chat_messages", fmt.Sprint(mine)}, {oIM, bIM, "chat_messages", fmt.Sprint(theirs)},
		{cIM, app.PlatformParty, "support_messages", fmt.Sprint(desk)}, {app.PlatformParty, cIM, "support_messages", fmt.Sprint(desk)},
	}
	for range 2 {
		for _, x := range sides {
			all := ids(x.table)
			check(x, app.ChatQuery{}, "")
			for i, id := range all {
				if i%3 == 0 {
					check(x, app.ChatQuery{After: id}, "")
				}
			}
			for i := 1; i <= 70; i++ {
				if i%4 == 0 || i%7 == 0 || i == 12 || i == 33 {
					check(x, app.ChatQuery{ID: fmt.Sprintf("%s-%d", tag+x.table, i)}, "")
					check(x, app.ChatQuery{ID: fmt.Sprintf("%sc%d", tag+x.table, i)}, "")
					check(x, app.ChatQuery{ID: fmt.Sprintf("%sc%d", tag+x.table, i-2)}, "")
				}
			}
			check(x, app.ChatQuery{ID: "nobody-has-it"}, "")
			// up from each message of its own
			rows, err := a.DB.Query(ctx, `SELECT id, im_msg_id FROM `+x.table+` WHERE thread_id = `+x.thread+` ORDER BY id`)
			noErr(t, err)
			var id int64
			var im string
			own := map[int64]string{}
			_, err = pgx.ForEachRow(rows, []any{&id, &im}, func() error { own[id] = im; return nil })
			noErr(t, err)
			for id, im := range own {
				check(x, app.ChatQuery{Before: id}, im)
			}
		}
		// and once more after the customer removed the conversation half way
		_, err := a.DB.Exec(ctx, `UPDATE chat_threads SET customer_hidden_at = now() - interval '40 minutes' WHERE id = $1`, mine)
		noErr(t, err)
		hidden = true
		sides = sides[:2]
	}
	// a conversation that is not there is empty, and at its end
	nobody, _ := customer(t)
	list, end, err := a.ChatMessages(ctx, fmt.Sprintf("c_%d", nobody), bIM, app.ChatQuery{})
	noErr(t, err)
	if len(list) != 0 || !end {
		t.Fatalf("no conversation: %d messages, end %v", len(list), end)
	}
}

// LT2: a side is held to 20 messages a minute in a conversation, counted
// among its last messages only: those of an hour ago and the other side's do
// not count, and a long conversation behind them changes nothing.
func TestChatRateInALongConversation(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	owner := ownerOf(t, s.branchID)
	first, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "hello", ClientID: "r-0"})
	noErr(t, err)
	tag := uniq("rate")
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_messages (id, thread_id, sender, kind, body, im_msg_id, client_msg_id, sent_at)
		SELECT -m.id * 1000 - i, m.thread_id, 'customer', 'text', 'before', $2 || i, $2 || i, now() - interval '1 hour' FROM chat_messages m, generate_series(1, 300) i WHERE m.id = $1`, first.Seq, tag)
	noErr(t, err)
	for i := 1; i < 20; i++ {
		_, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "hello", ClientID: fmt.Sprintf("r-%d", i)})
		noErr(t, err)
		_, err = a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "yes", ClientID: fmt.Sprintf("a-%d", i)})
		noErr(t, err)
	}
	_, err = a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "hello", ClientID: "r-20"})
	wantCode(t, err, "CHAT_TOO_FAST")
	// the store has written 19, and may one more
	_, err = a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "yes", ClientID: "a-20"})
	noErr(t, err)
	// a minute later the customer may again
	_, err = a.DB.Exec(ctx, `UPDATE chat_messages SET sent_at = sent_at - interval '1 minute' WHERE thread_id = (SELECT thread_id FROM chat_messages WHERE id = $1)`, first.Seq)
	noErr(t, err)
	_, err = a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "hello", ClientID: "r-21"})
	noErr(t, err)
}
