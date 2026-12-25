package app

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// A group order's link and the people who come in by it
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md §10, FX3–FX8). Whoever has the link
// may look at the group order while it is not over; to add goods they sign
// in and take a name for it, and they are then of it like a member of its
// group, without coming into any group. Its starter may put one out, turn
// the link off, or give it a new one.

const (
	// a name for a group order: so many characters (FX5)
	gorderNickMin = 2
	gorderNickMax = 12
	// gorderJoined: so many may come in by a link, whether or not they add
	// anything (the ones who add are gorderPeople at most)
	gorderJoined = 2 * gorderPeople
)

// GoLinkView is a group order's link as the one who opens it sees it.
type GoLinkView struct {
	// ID: the group order, to open its own page once one is of it
	ID int64 `json:"id"`
	// Seat: where the reader stands: in (of it: its own page), join (may
	// come in now), sign_in (may come in once signed in), out (its starter
	// put them out), no (may not come in: Why says why); run: the link is a
	// store's run (Run)
	Seat string `json:"seat"`
	// Why: closed (it takes no more goods), full, link_off, over (ordered,
	// cancelled or void)
	Why string `json:"why,omitempty"`
	// Nick: the name they would take for it (their community name)
	Nick string `json:"nick,omitempty"`
	// Order: the group order as anyone with its link reads it (FX5), while
	// it is open or closed and its link is on
	Order *GOrderView `json:"order,omitempty"`
	// Run: the link is a 商家拼单's (group_runs_order.go): its page (SJ14,
	// SJ15), and nothing else is set
	Run *GroupRunPublic `json:"run,omitempty"`
}

func gorderByCode(ctx context.Context, q Querier, code string, lock bool) (*groupCart, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" || len(code) > 16 {
		return nil, ErrNotFound
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM group_carts WHERE code = $1`, code).Scan(&id)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return loadGroupCart(ctx, q, id, lock)
}

// GoLink is a group order's link opened (FX5, FX8). customerID 0 is one
// not signed in. A link that is off, or a group order that is over, shows
// nothing of it.
func (a *App) GoLink(ctx context.Context, code string, customerID int64, lang string) (*GoLinkView, error) {
	c, err := gorderByCode(ctx, a.DB, code, false)
	if err == ErrNotFound {
		// a store's run has a link of the same kind, and no group order its code
		run, err := a.GroupRunByCode(ctx, code, customerID)
		if err == errRunNotFound {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		return &GoLinkView{Seat: "run", Run: run}, nil
	}
	if err != nil {
		return nil, err
	}
	st, err := a.gorderSeatOf(ctx, a.DB, customerID, c)
	if err != nil {
		return nil, err
	}
	v := &GoLinkView{ID: c.id}
	if st.out() {
		v.Seat = "out"
		return v, nil
	}
	if customerID != 0 && (st.starter() || st.member || st.payer || st.linked()) && st.sees() {
		v.Seat = "in"
		return v, nil
	}
	state := c.state()
	switch {
	case state != "open" && state != "closed":
		v.Seat, v.Why = "no", "over"
		return v, nil
	case !c.linkOn:
		v.Seat, v.Why = "no", "link_off"
		return v, nil
	}
	if v.Order, err = a.gorderPage(ctx, &gorderSeat{c: c}, lang); err != nil {
		return nil, err
	}
	v.Order.ID = 0 // the page opens by the link, not by its number
	if state == "closed" {
		v.Seat, v.Why = "no", "closed"
		return v, nil
	}
	joined, people, err := gorderSeats(ctx, a.DB, c.id)
	if err != nil {
		return nil, err
	}
	if joined >= gorderJoined || people >= gorderPeople {
		v.Seat, v.Why = "no", "full"
		return v, nil
	}
	if customerID == 0 {
		v.Seat = "sign_in"
		return v, nil
	}
	v.Seat = "join"
	faces, err := customerFaces(ctx, a.DB, []int64{customerID})
	if err != nil {
		return nil, err
	}
	v.Nick = faces[customerID].Name
	return v, nil
}

// gorderNick checks a name taken for a group order (FX5): 2 to 12
// characters that can be seen, none the community's words keep out, nor a
// name kept for the platform.
func (a *App) gorderNick(ctx context.Context, nick string) (string, error) {
	nick = strings.Join(strings.Fields(noInvisible(nick)), " ")
	if n := utf8.RuneCountInString(nick); shownRunes(nick) < gorderNickMin || n > gorderNickMax {
		return "", ErrD(http.StatusUnprocessableEntity, "GORDER_NICK", "a name for the group order is 2 to 12 characters", map[string]any{"min": gorderNickMin, "max": gorderNickMax})
	}
	if err := a.ownTextOK(ctx, nick, gorderNickMax, true); err != nil {
		return "", err
	}
	return nick, nil
}

// gorderSeats is how full a group order is: those who came in by its link,
// and its people, its starter among them whatever they added. Both the link
// and coming in by it count so (review d70f746 B42-9: the link offered a
// seat that was refused).
func gorderSeats(ctx context.Context, q Querier, cartID int64) (joined, people int, err error) {
	err = q.QueryRow(ctx, `SELECT (SELECT count(*) FROM group_cart_people WHERE cart_id = $1 AND out_at IS NULL AND via = 'link'),
		(SELECT count(*) FROM group_cart_payers WHERE cart_id = $1)`, cartID).Scan(&joined, &people)
	return joined, people, err
}

// GoJoin is one who opened a group order's link coming into it, under the
// name they take for it (FX5): while it takes goods and its link is on, and
// never one its starter put out. One of it already only takes the name.
func (a *App) GoJoin(ctx context.Context, customerID int64, code, nick, lang string) (*GOrderView, error) {
	nick, err := a.gorderNick(ctx, nick)
	if err != nil {
		return nil, err
	}
	var cartID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		c, err := gorderByCode(ctx, tx, code, true)
		if err != nil {
			return err
		}
		cartID = c.id
		st, err := a.gorderSeatOf(ctx, tx, customerID, c)
		if err != nil {
			return err
		}
		if st.out() {
			return errGOrderOut
		}
		switch c.state() {
		case "open":
		case "closed":
			return errGOrderClosed
		default:
			return errGOrderOver
		}
		if st.in() {
			return gorderNickSet(ctx, tx, st, nick)
		}
		if !c.linkOn {
			return errGOrderLinkOff
		}
		joined, people, err := gorderSeats(ctx, tx, c.id)
		if err != nil {
			return err
		}
		if joined >= gorderJoined || people >= gorderPeople {
			return errGOrderFull
		}
		if _, err := tx.Exec(ctx, `INSERT INTO group_cart_people (cart_id, customer_id, via, nick) VALUES ($1, $2, 'link', $3)
			ON CONFLICT (cart_id, customer_id) DO UPDATE SET via = 'link', nick = EXCLUDED.nick`, c.id, customerID, nick); err != nil {
			return err
		}
		return gorderTouch(ctx, tx, st)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// gorderNickSet keeps the name one of a group order takes for it (FX6).
func gorderNickSet(ctx context.Context, tx pgx.Tx, st *gorderSeat, nick string) error {
	// 'link' lets one add goods, and is only GoJoin's to give, which looks at
	// the link: written here for one who had left the group, a new name put
	// them back into it (review d70f746 B42-2)
	via := "group"
	switch {
	case st.p != nil:
		via = st.p.via
	case st.starter():
		via = "start"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO group_cart_people (cart_id, customer_id, via, nick) VALUES ($1, $2, $3, $4)
		ON CONFLICT (cart_id, customer_id) DO UPDATE SET nick = EXCLUDED.nick`, st.c.id, st.me, via, nick); err != nil {
		return err
	}
	return gorderTouch(ctx, tx, st)
}

// GroupOrderNick is one of a group order changing the name they go by in
// it, until it is ordered (FX6).
func (a *App) GroupOrderNick(ctx context.Context, customerID, cartID int64, nick, lang string) (*GOrderView, error) {
	nick, err := a.gorderNick(ctx, nick)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderFor(ctx, tx, customerID, cartID, true)
		if err != nil {
			return err
		}
		if !st.c.live() {
			return errGOrderOver
		}
		if !st.in() && !st.payer {
			return errNotMember
		}
		return gorderNickSet(ctx, tx, st, nick)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// GroupOrderLink is its starter turning a group order's link on or off
// (FX4): off, only its group's members come in (and for one in no group,
// nobody but its starter); who came in by it before stays.
func (a *App) GroupOrderLink(ctx context.Context, customerID, cartID int64, on bool, lang string) (*GOrderView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderStarter(ctx, tx, customerID, cartID)
		if err != nil {
			return err
		}
		if !st.c.live() {
			return errGOrderOver
		}
		_, err = tx.Exec(ctx, `UPDATE group_carts SET link_on = $2 WHERE id = $1`, cartID, on)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// GroupOrderNewLink is its starter giving a group order a new link (FX4):
// the old one opens nothing from now on. It turns the link on.
func (a *App) GroupOrderNewLink(ctx context.Context, customerID, cartID int64, lang string) (*GOrderView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderStarter(ctx, tx, customerID, cartID)
		if err != nil {
			return err
		}
		if !st.c.live() {
			return errGOrderOver
		}
		// a code nobody has; none found is said, not passed over: the old
		// link would go on (review d70f746 B42-17)
		code, err := newRunCode(ctx, tx)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE group_carts SET code = $2, link_on = true WHERE id = $1`, cartID, code)
		if isUnique(err, "group_carts_code") {
			return Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}

// GroupOrderOut is its starter putting one of a group order out of it,
// until it is ordered (FX7): what they added is gone, and neither its link
// nor its group lets them in again. pos is where they stand in it; came,
// instead, one of those with nothing in it (GOrderView.Came), who could not
// be put out and still held one of the link's seats (review d70f746 B42-3).
func (a *App) GroupOrderOut(ctx context.Context, customerID, cartID int64, pos int, came int64, lang string) (*GOrderView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		st, err := a.gorderStarter(ctx, tx, customerID, cartID)
		if err != nil {
			return err
		}
		if !st.c.live() {
			return errGOrderOver
		}
		var whose int64
		if came != 0 {
			err = tx.QueryRow(ctx, `SELECT customer_id FROM group_cart_people WHERE cart_id = $1 AND id = $2 AND customer_id <> $3
				AND out_at IS NULL`, cartID, came, customerID).Scan(&whose)
			if err == nil {
				// what they added since the starter looked goes with them
				_, err = tx.Exec(ctx, `DELETE FROM group_cart_payers WHERE cart_id = $1 AND customer_id = $2`, cartID, whose)
			}
		} else if pos <= 0 {
			return ErrValidation("the starter cannot put themselves out")
		} else {
			err = tx.QueryRow(ctx, `DELETE FROM group_cart_payers WHERE cart_id = $1 AND pos = $2 AND customer_id <> $3 RETURNING customer_id`,
				cartID, pos, customerID).Scan(&whose)
		}
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM group_cart_items WHERE cart_id = $1 AND customer_id = $2`, cartID, whose); err != nil {
			return err
		}
		via := "link"
		if st.c.groupID != 0 {
			m, err := loadMember(ctx, tx, st.c.groupID, whose)
			if err != nil {
				return err
			}
			if m.in() {
				via = "group"
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO group_cart_people (cart_id, customer_id, via, out_at) VALUES ($1, $2, $3, now())
			ON CONFLICT (cart_id, customer_id) DO UPDATE SET out_at = now()`, cartID, whose, via); err != nil {
			return err
		}
		return gorderTouch(ctx, tx, st)
	})
	if err != nil {
		return nil, err
	}
	return a.GroupOrder(ctx, customerID, cartID, lang)
}
