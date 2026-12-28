package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 约看房, 看完以后问一句, 看过的人说 and 有人说已经租出了 (docs/HOMES_DESIGN.md
// FY35, FY37, FY38, FY40, FY50). A visit is asked for in the home's
// conversation, as a card the lister answers: confirmed, another time
// offered, or no; either side calls it off with a reason. Two hours before
// both hear it; two hours after, the visitor is asked how it went and the
// lister whether they came. What visitors said shows on the home; "not
// this home", "no such home" and "money first" go to the platform.

// HouseViewingIn is a visit asked for.
type HouseViewingIn struct {
	At       time.Time `json:"at"`
	People   int       `json:"people"`
	Note     string    `json:"note"`
	ClientID string    `json:"client_id"`
}

// viewingCard is a visit as its card in the conversation says it.
type viewingCard struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	People int       `json:"people"`
	Note   string    `json:"note,omitempty"`
	State  string    `json:"state"`
	By     string    `json:"by"`
}

var (
	errViewingNotFound = Err(http.StatusNotFound, "HOUSE_VIEWING_NOT_FOUND", "no such visit")
	errViewingOpen     = Err(http.StatusConflict, "HOUSE_VIEWING_OPEN", "a visit is asked already in this conversation")
	errViewingAnswered = Err(http.StatusConflict, "HOUSE_VIEWING_ANSWERED", "this visit was answered already")
	errViewingPast     = Err(http.StatusConflict, "HOUSE_VIEWING_PAST", "the time of this visit has passed")
)

const houseViewingNoteMax = 100

// houseViewingStop is till when one who did not come too often asks no
// visit (FY38), or nil.
func houseViewingStop(ctx context.Context, q Querier, r HouseRules, customerID int64) (*time.Time, error) {
	var n int
	var last *time.Time
	if err := q.QueryRow(ctx, `SELECT count(*), max(at) FROM house_viewings WHERE customer_id=$1 AND state='confirmed' AND came='no'
		AND at > now() - interval '30 days'`, customerID).Scan(&n, &last); err != nil {
		return nil, err
	}
	if n < r.ViewingNoShows || last == nil {
		return nil, nil
	}
	until := last.AddDate(0, 0, r.ViewingStopDays)
	if !until.After(time.Now()) {
		return nil, nil
	}
	return &until, nil
}

// AskHouseViewing asks the lister for a visit: in the home's conversation
// (opened if this is the first word), at most ViewingsOpen at once.
func (a *App) AskHouseViewing(ctx context.Context, customerID int64, code string, in HouseViewingIn) (*StartedDeal, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.People == 0 {
		in.People = 1
	}
	switch {
	case in.At.Before(time.Now().Add(time.Hour)):
		return nil, ErrValidation("a time an hour from now or later")
	case in.At.After(time.Now().AddDate(0, 0, 30)):
		return nil, ErrValidation("a time within 30 days")
	case in.People < 1 || in.People > 10:
		return nil, ErrValidation("1–10 people")
	case utf8.RuneCountInString(in.Note) > houseViewingNoteMax:
		return nil, ErrValidation("a note is 100 characters at most")
	case utf8.RuneCountInString(in.ClientID) > 64:
		return nil, ErrValidation("client id too long")
	}
	var tags []string
	if in.Note != "" {
		din := DealIn{Body: in.Note}
		var err error
		if tags, err = a.dealText(ctx, &din); err != nil {
			return nil, err
		}
		in.Note = din.Body
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &StartedDeal{SentDeal: SentDeal{Tips: []string{}}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id, owner, store int64
		var status, phase, country string
		var plazaID *int64
		var current, live bool
		err := tx.QueryRow(ctx, `SELECT id, coalesce(customer_id, 0), coalesce(branch_id, 0), status, phase, country_code, plaza_id, expires_at > now(),
				branch_id IS NULL OR `+houseStoreLiveSQL+` FROM house_listings h WHERE code=$1 FOR NO KEY UPDATE`, code).
			Scan(&id, &owner, &store, &status, &phase, &country, &plazaID, &current, &live)
		if isNoRows(err) || err == nil && (owner == 0 && store == 0 || !live) {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		if owner == customerID {
			return ErrValidation("this is your own home")
		}
		var threadID int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT id FROM deal_threads WHERE house_id=$1 AND customer_id=$2), 0)`, id, customerID).
			Scan(&threadID); err != nil {
			return err
		}
		isNew := threadID == 0
		if !isNew && in.ClientID != "" {
			// the retry of one asked already is answered as it was, before the
			// checks of a new one (review bea0966 B51c-7: the last of the most
			// at once was refused though it was in the conversation)
			err := tx.QueryRow(ctx, `SELECT m.id FROM deal_messages m JOIN house_viewings v ON v.message_id = m.id
				WHERE m.thread_id=$1 AND m.sender='customer' AND m.client_id=$2`, threadID, in.ClientID).Scan(&out.SentDeal.ID)
			if err == nil {
				out.ID = threadID
				return nil
			}
			if !isNoRows(err) {
				return err
			}
		}
		if isNew {
			if err := a.mayStartHouseDeal(ctx, tx, r, cr, customerID, owner, status, phase, country, plazaID, current); err != nil {
				return err
			}
		} else if status != "published" || phase != "open" && phase != "talking" || !current {
			return errHouseEnded
		}
		until, err := houseViewingStop(ctx, tx, r, customerID)
		if err != nil {
			return err
		}
		if until != nil {
			return ErrD(http.StatusForbidden, "HOUSE_VIEWING_STOP", "visits not kept: no visit asked for a while", map[string]any{"until": until})
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM house_viewings WHERE customer_id=$1 AND state IN ('asked', 'offered', 'confirmed') AND at > now()`,
			customerID).Scan(&open); err != nil {
			return err
		}
		if open >= r.ViewingsOpen {
			return errDailyLimit("house_viewings", r.ViewingsOpen)
		}
		if isNew {
			if err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, house_id, customer_id, seller_id, branch_id, delete_at)
				VALUES ('house', $1, $2, nullif($3, 0), nullif($4, 0), now() + make_interval(days => $5)) RETURNING id`,
				id, customerID, owner, store, rules.DealKeepDays).Scan(&threadID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE house_listings SET chats = chats + 1 WHERE id=$1`, id); err != nil {
				return err
			}
		}
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		out.ID = threadID
		p := DealParty{CustomerID: customerID}
		if !isNew {
			if err := a.mayDeal(ctx, tx, rules, p, t); err != nil {
				return err
			}
		}
		var vid int64
		err = tx.QueryRow(ctx, `INSERT INTO house_viewings (house_id, thread_id, customer_id, at, people) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			id, threadID, customerID, in.At.UTC(), in.People).Scan(&vid)
		if isUnique(err, "") {
			return errViewingOpen
		}
		if err != nil {
			return err
		}
		// the note is the message's body, sealed like what people write
		// (chat_seal.go), and is kept nowhere else (review bea0966 B51c-12)
		card := viewingCard{ID: vid, At: in.At.UTC(), People: in.People, State: "asked", By: "customer"}
		m := dealMsg{Kind: "viewing", Body: in.Note, Data: card, Client: in.ClientID, AlertKey: "viewing"}
		if isNew {
			m.AlertKey = "new_deal"
		}
		if err := a.sendDealIn(ctx, tx, rules, p, t, m, tags, &out.SentDeal); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE house_viewings SET message_id=$2 WHERE id=$1`, vid, out.SentDeal.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// HouseViewingAnswer is a side's word on a visit: the lister's confirm,
// offer (another time), decline; the visitor's accept (the time offered);
// either's cancel, with a reason.
type HouseViewingAnswer struct {
	Do   string     `json:"do"`
	At   *time.Time `json:"at"`
	Note string     `json:"note"`
}

// AnswerHouseViewing moves a visit and says so in the conversation.
func (a *App) AnswerHouseViewing(ctx context.Context, p DealParty, viewingID int64, in HouseViewingAnswer) error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > houseViewingNoteMax {
		return ErrValidation("a reason is 100 characters at most")
	}
	// a reason is read in the conversation: it meets what a message there
	// does (review bea0966 B51c-3)
	var tags []string
	if in.Note != "" {
		din := DealIn{Body: in.Note}
		var err error
		if tags, err = a.dealText(ctx, &din); err != nil {
			return err
		}
		in.Note = din.Body
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var threadID, msgID int64
		var state string
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT thread_id, coalesce(message_id, 0), state, at FROM house_viewings WHERE id=$1 FOR UPDATE`, viewingID).
			Scan(&threadID, &msgID, &state, &at)
		if isNoRows(err) {
			return errViewingNotFound
		}
		if err != nil {
			return err
		}
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		if !t.belongs(p) {
			return errViewingNotFound
		}
		if err := a.mayDeal(ctx, tx, rules, p, t); err != nil {
			return err
		}
		side := t.sideOf(p)
		lister := side == "other"
		next, newAt := "", at
		switch {
		case in.Do == "confirm" && lister && state == "asked", in.Do == "accept" && !lister && state == "offered":
			if at.Before(time.Now()) {
				return errViewingPast
			}
			next = "confirmed"
		case in.Do == "offer" && lister && (state == "asked" || state == "offered"):
			if in.At == nil || in.At.Before(time.Now().Add(time.Hour)) || in.At.After(time.Now().AddDate(0, 0, 30)) {
				return ErrValidation("another time, an hour from now to 30 days")
			}
			next, newAt = "offered", in.At.UTC()
		case in.Do == "decline" && lister && (state == "asked" || state == "offered"):
			next = "declined"
		case in.Do == "cancel" && (state == "asked" || state == "offered" || state == "confirmed"):
			// its time passed, a visit agreed on was kept or not: what the
			// visitor says of it and whether they came go by it, and it is not
			// taken back (review bea0966 B51c-2)
			if state == "confirmed" && !at.After(time.Now()) {
				return errViewingPast
			}
			if state == "confirmed" && in.Note == "" {
				return ErrValidation("say why it is called off")
			}
			next = "cancelled"
		case slices.Contains([]string{"confirm", "accept", "offer", "decline", "cancel"}, in.Do):
			return errViewingAnswered
		default:
			return ErrValidation("confirm, offer, decline, accept or cancel")
		}
		by := ""
		if next == "cancelled" {
			by = side
		}
		if msgID != 0 {
			if _, err := tx.Exec(ctx, `UPDATE deal_messages SET data = data || jsonb_build_object('state', $2::text, 'at', $3::timestamptz) WHERE id=$1`,
				msgID, next, newAt); err != nil {
				return err
			}
		}
		// the reason is the event's body, sealed, and the visit points at it
		tags = dealTagsFor(t.Kind, tags)
		evID, err := a.postDeal(ctx, tx, t, dealMsg{Sender: side, By: p.UserID, Kind: "event", Body: in.Note, Risk: tags,
			Data: map[string]any{"event": "viewing_" + next, "about": msgID, "at": newAt}})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE house_viewings SET state=$2, at=$3, cancel_by=$4, answer_id=CASE WHEN $6 THEN $5::bigint END, updated_at=now() WHERE id=$1`,
			viewingID, next, newAt, by, evID, in.Note != ""); err != nil {
			return err
		}
		if err := a.warnDeal(ctx, tx, p, t, evID, tags); err != nil {
			return err
		}
		return enqueue(ctx, tx, "deal_alert", dealAlertJob{ThreadID: t.ID, To: otherSide(side), Key: "viewing"})
	})
}

// HouseViewing is a visit as "我的看房" and the store's list show it.
type HouseViewing struct {
	ID       int64      `json:"id"`
	House    HousePin   `json:"house"`
	ThreadID int64      `json:"thread_id"`
	At       time.Time  `json:"at"`
	People   int        `json:"people"`
	Note     string     `json:"note,omitempty"`
	State    string     `json:"state"`
	CancelBy string     `json:"cancel_by,omitempty"`
	Reason   string     `json:"cancel_note,omitempty"`
	Came     string     `json:"came,omitempty"`
	Asked    bool       `json:"asked,omitempty"`
	Feedback *HouseSaid `json:"feedback,omitempty"`
	// the other side: the visitor (for the lister), the lister (for the visitor)
	Who PostFace `json:"who"`
	// Mine: the reader is the visitor
	Mine bool `json:"mine"`
	// a store's: who handles the home
	Agent    string `json:"agent,omitempty"`
	customer int64
	owner    int64
	brand    int64
}

// the note and the reason are the words of the visit's messages, sealed there
const houseViewingCols = `v.id, v.thread_id, v.at, v.people, coalesce(v.message_id, 0), (SELECT m.sealed FROM deal_messages m WHERE m.id = v.message_id AND m.status <> 'removed'),
	v.state, v.cancel_by, coalesce(v.answer_id, 0), (SELECT m.sealed FROM deal_messages m WHERE m.id = v.answer_id AND m.status <> 'removed'), v.came, v.asked_at IS NOT NULL,
	v.customer_id, coalesce(h.customer_id, 0), coalesce(h.brand_id, 0), coalesce(u.display_name, ''), ` + housePinCols + `,
	f.answer, f.differs, f.missed, f.note, f.reply, f.created_at`

func (a *App) scanHouseViewing(r pgx.CollectableRow) (*HouseViewing, error) {
	v := &HouseViewing{}
	var photos, asked, answered []byte
	var askedID, answeredID int64
	var status string
	var current bool
	var answer, missed, note, reply *string
	var differs []string
	var fat *time.Time
	err := r.Scan(&v.ID, &v.ThreadID, &v.At, &v.People, &askedID, &asked, &v.State, &v.CancelBy, &answeredID, &answered, &v.Came, &v.Asked,
		&v.customer, &v.owner, &v.brand, &v.Agent, &v.House.Code, &v.House.Deal, &v.House.BizDeal, &v.House.Kind, &v.House.Title, &v.House.Price, &v.House.Currency,
		&v.House.Phase, &photos, &status, &current, &answer, &differs, &missed, &note, &reply, &fat)
	if err != nil {
		return nil, err
	}
	v.House.fill(photos, status, current)
	v.Note = a.words(context.Background(), "deal_messages", askedID, "", asked)
	v.Reason = a.words(context.Background(), "deal_messages", answeredID, "", answered)
	if answer != nil {
		v.Feedback = &HouseSaid{Answer: *answer, Differs: differs, Missed: *missed, Note: *note, Reply: *reply, At: *fat}
	}
	return v, nil
}

func dressHouseViewings(ctx context.Context, q Querier, list []*HouseViewing, mine func(*HouseViewing) bool) error {
	var people, brands []int64
	for _, v := range list {
		v.Mine = mine(v)
		switch {
		case !v.Mine:
			people = append(people, v.customer)
		case v.brand != 0:
			brands = append(brands, v.brand)
		default:
			people = append(people, v.owner)
		}
	}
	faces, err := customerFaces(ctx, q, people)
	if err != nil {
		return err
	}
	stores, err := brandFaces(ctx, q, brands)
	if err != nil {
		return err
	}
	for _, v := range list {
		switch {
		case !v.Mine:
			v.Who = faces[v.customer]
		case v.brand != 0:
			v.Who = stores[v.brand]
		default:
			v.Who = faces[v.owner]
		}
		if v.Mine && v.Feedback != nil {
			// the visitor's own word; the lister reads only what differed
		} else if !v.Mine && v.Feedback != nil && v.Feedback.Answer != "differs" && v.Feedback.Answer != "same" {
			v.Feedback = nil
		}
	}
	return nil
}

// MyHouseViewings are a customer's visits (FY35 "我的看房"): those they asked
// for, and those asked for the homes they list, newest first.
func (a *App) MyHouseViewings(ctx context.Context, customerID int64) ([]*HouseViewing, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+houseViewingCols+` FROM house_viewings v JOIN house_listings h ON h.id = v.house_id
		LEFT JOIN users u ON u.id = h.agent_user_id LEFT JOIN house_feedback f ON f.viewing_id = v.id
		WHERE (v.customer_id = $1 OR h.customer_id = $1) AND v.at > now() - interval '60 days'
		ORDER BY v.state IN ('asked', 'offered', 'confirmed') AND v.at > now() DESC, v.at DESC LIMIT 100`, customerID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, a.scanHouseViewing)
	if err != nil {
		return nil, err
	}
	return list, dressHouseViewings(ctx, a.DB, list, func(v *HouseViewing) bool { return v.customer == customerID })
}

// StoreHouseViewings are the visits of a store's homes (one agent's when
// agent is not 0): those coming first, the next at the top, then those
// past, the latest at the top.
func (a *App) StoreHouseViewings(ctx context.Context, branchID, agent int64) ([]*HouseViewing, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+houseViewingCols+` FROM house_viewings v JOIN house_listings h ON h.id = v.house_id
		LEFT JOIN users u ON u.id = h.agent_user_id LEFT JOIN house_feedback f ON f.viewing_id = v.id
		WHERE h.branch_id = $1 AND ($2 = 0 OR h.agent_user_id = $2) AND v.at > now() - interval '60 days'
		ORDER BY v.state IN ('asked', 'offered', 'confirmed') AND v.at > now() DESC,
			CASE WHEN v.state IN ('asked', 'offered', 'confirmed') AND v.at > now() THEN v.at END, v.at DESC LIMIT 200`, branchID, agent)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, a.scanHouseViewing)
	if err != nil {
		return nil, err
	}
	return list, dressHouseViewings(ctx, a.DB, list, func(*HouseViewing) bool { return false })
}

// ---- 看完以后问一句 (FY37, FY38) ----

// HouseSaid is a visitor's word on a visit.
type HouseSaid struct {
	Answer  string    `json:"answer"`
	Differs []string  `json:"differs,omitempty"`
	Missed  string    `json:"missed,omitempty"`
	Note    string    `json:"note,omitempty"`
	Reply   string    `json:"reply,omitempty"`
	At      time.Time `json:"at"`
	// Who: the first character of the visitor's name, on the home's page
	Who string `json:"who,omitempty"`
}

var (
	houseSaidAnswers = []string{"same", "differs", "fake", "pay_first", "missed"}
	houseSaidDiffers = []string{"older", "size", "furniture", "price", "other"}
	houseSaidMissed  = []string{"they", "me", "moved"}
)

// SayHouseViewing is the visitor's word on a visit once its time passed:
// it was as listed, it differed (how), not this home or no such home,
// money was asked first, or it did not happen (why). The worst go to the
// platform as a report; one that differed is told the lister.
func (a *App) SayHouseViewing(ctx context.Context, customerID, viewingID int64, in HouseSaid) error {
	in.Note = strings.TrimSpace(in.Note)
	in.Differs = slices.Compact(slices.Sorted(slices.Values(in.Differs)))
	switch {
	case !slices.Contains(houseSaidAnswers, in.Answer):
		return ErrValidation("pick an answer")
	case in.Answer == "differs" && len(in.Differs) == 0:
		return ErrValidation("say what differed")
	case in.Answer == "missed" && !slices.Contains(houseSaidMissed, in.Missed):
		return ErrValidation("say why it did not happen")
	case utf8.RuneCountInString(in.Note) > houseViewingNoteMax:
		return ErrValidation("a note is 100 characters at most")
	}
	for _, d := range in.Differs {
		if !slices.Contains(houseSaidDiffers, d) {
			return ErrValidation("unknown difference")
		}
	}
	if in.Answer != "differs" {
		in.Differs = []string{}
	}
	if in.Answer != "missed" {
		in.Missed = ""
	}
	// same and differs show on the home's page; the rest go to the platform,
	// where the number of someone who asked for money first is of use
	if in.Note != "" {
		if err := a.houseSaidText(ctx, in.Note, in.Answer == "same" || in.Answer == "differs"); err != nil {
			return err
		}
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var houseID, ownerID int64
		var code, title, state string
		var at time.Time
		var threadID int64
		err := tx.QueryRow(ctx, `SELECT v.house_id, v.state, v.at, v.thread_id, h.code, h.title, coalesce(h.customer_id, 0) FROM house_viewings v
			JOIN house_listings h ON h.id = v.house_id WHERE v.id=$1 AND v.customer_id=$2 FOR UPDATE OF v`, viewingID, customerID).
			Scan(&houseID, &state, &at, &threadID, &code, &title, &ownerID)
		if isNoRows(err) {
			return errViewingNotFound
		}
		if err != nil {
			return err
		}
		if state != "confirmed" || at.After(time.Now()) {
			return Err(http.StatusConflict, "HOUSE_VIEWING_NOT_YET", "a visit is told about once its time passed")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO house_feedback (viewing_id, house_id, customer_id, answer, differs, missed, note) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT DO NOTHING`, viewingID, houseID, customerID, in.Answer, in.Differs, in.Missed, in.Note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "HOUSE_SAID", "you told about this visit already")
		}
		switch in.Answer {
		case "same":
			_, err = tx.Exec(ctx, `UPDATE house_listings SET seen_same = seen_same + 1 WHERE id=$1`, houseID)
		case "fake", "pay_first":
			_, err = tx.Exec(ctx, `UPDATE house_listings SET seen_bad = seen_bad + 1 WHERE id=$1`, houseID)
		case "differs":
			t, lerr := loadDealThread(ctx, tx, threadID, true)
			if lerr != nil {
				return lerr
			}
			// the lister hears it differed, and may answer (FY38)
			_, err = a.postDeal(ctx, tx, t, dealMsg{Sender: "customer", Kind: "event", ForSide: "other",
				Data: map[string]any{"event": "viewing_differs", "viewing": viewingID, "differs": in.Differs}})
			if err == nil && ownerID != 0 {
				err = tell(ctx, tx, ownerID, Message{Kind: "community", Title: "看过的人说和房源有点不一样", TitleEn: "A visitor said it differs from the listing",
					Body: title, BodyEn: title, Link: "/me/viewings?said=" + idStr(viewingID), Key: "homes.said_differs", Args: map[string]string{"title": title}})
			}
		}
		if err != nil || in.Answer != "fake" && in.Answer != "pay_first" {
			return err
		}
		// not this home, no such home, money first: a report (FY38), and "no
		// such home" weighs two in 有人说已经租出了 (FY50); with the word
		// itself, or neither, and whatever they reported today (review bea0966
		// B51c-19)
		reason := "fake"
		if in.Answer == "pay_first" {
			reason = "fee"
		}
		note := "约看房后反馈：" + map[string]string{"fake": "根本不是这套或房子不存在", "pay_first": "到了要先付钱"}[in.Answer]
		if in.Note != "" {
			note += "。" + in.Note
		}
		if err := a.reportIn(ctx, tx, rules, Reporter{CustomerID: customerID}, ReportIn{Kind: "house", ID: houseID, Reason: reason, Note: cutText(note, 500)}, true); err != nil &&
			errCode(err) != "NOT_FOUND" {
			return err
		}
		if in.Answer == "fake" {
			if err := sayHouseGoneIn(ctx, tx, r, customerID, code, "gone", 2); err != nil && !slices.Contains([]string{"HOUSE_NOT_FOUND", "HOUSE_ENDED"}, errCode(err)) {
				return err
			}
		}
		return nil
	})
}

// houseSaidText checks what is said of a visit: no blocked words; and, shown
// on the home's page to anyone (public), no number, app or link there, as in
// the listing itself (FY28, review bea0966 B51c-13).
func (a *App) houseSaidText(ctx context.Context, text string, public bool) error {
	tc, err := a.checkText(ctx, text, false)
	if err != nil {
		return err
	}
	if tc.Block {
		return errBlocked(tc.BlockRule)
	}
	if !public {
		return nil
	}
	if tc.Contact != "" {
		return errContact(tc.Contact)
	}
	if _, link := dealRisk(text); link {
		return errContact("link")
	}
	return nil
}

// ReplyHouseSaid is the lister's one answer to a visitor who said it differed (FY38).
func (a *App) ReplyHouseSaid(ctx context.Context, by houseBy, viewingID int64, reply string) error {
	reply = strings.TrimSpace(reply)
	if reply == "" || utf8.RuneCountInString(reply) > houseViewingNoteMax {
		return ErrValidation("an answer of 1–100 characters")
	}
	if err := a.houseSaidText(ctx, reply, true); err != nil {
		return err
	}
	col, who := by.owner()
	tag, err := a.DB.Exec(ctx, `UPDATE house_feedback f SET reply=$3 FROM house_listings h WHERE f.viewing_id=$1 AND h.id = f.house_id AND h.`+col+`=$2
		AND f.answer='differs' AND f.reply=''`, viewingID, who, reply)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errViewingNotFound
	}
	return nil
}

// HouseViewingCame is the lister's word on whether the visitor came, once
// its time passed (FY38: three times not in 30 days stop one asking).
func (a *App) HouseViewingCame(ctx context.Context, by houseBy, viewingID int64, came bool) error {
	col, who := by.owner()
	v := map[bool]string{true: "yes", false: "no"}[came]
	tag, err := a.DB.Exec(ctx, `UPDATE house_viewings v SET came=$3, updated_at=now() FROM house_listings h WHERE v.id=$1 AND h.id = v.house_id AND h.`+col+`=$2
		AND v.state='confirmed' AND v.at < now()`, viewingID, who, v)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errViewingNotFound
	}
	return nil
}

// HouseSeen is what visitors said of a home (FY40): "约看过的 6 人：5 人说和
// 房源一样，1 人说比照片旧一点"; not those who did not go, nor what went to the
// platform.
type HouseSeen struct {
	Total int          `json:"total"`
	Same  int          `json:"same"`
	Said  []*HouseSaid `json:"said"`
}

func houseSeenOf(ctx context.Context, q Querier, houseID int64) (*HouseSeen, error) {
	rows, err := q.Query(ctx, `SELECT f.answer, f.differs, f.note, f.reply, f.created_at, coalesce(nullif(c.nickname, ''), '食客')
		FROM house_feedback f JOIN customers c ON c.id = f.customer_id WHERE f.house_id=$1 AND f.answer IN ('same', 'differs')
		ORDER BY f.created_at DESC LIMIT 50`, houseID)
	if err != nil {
		return nil, err
	}
	said, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*HouseSaid, error) {
		s := &HouseSaid{}
		var name string
		err := r.Scan(&s.Answer, &s.Differs, &s.Note, &s.Reply, &s.At, &name)
		if rs := []rune(name); len(rs) > 0 {
			s.Who = string(rs[0])
		}
		return s, err
	})
	if err != nil {
		return nil, err
	}
	// of all of them, not of those read (review bea0966 B51c-18)
	out := &HouseSeen{Said: said}
	err = q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE answer='same') FROM house_feedback WHERE house_id=$1 AND answer IN ('same', 'differs')`, houseID).
		Scan(&out.Total, &out.Same)
	return out, err
}

// houseListerMissed says whether a lister did not come to two visits they
// confirmed in 30 days (FY38: "发布人最近爽约过").
func houseListerMissed(ctx context.Context, q Querier, col string, who int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM house_feedback f JOIN house_listings h ON h.id = f.house_id
		WHERE h.`+col+`=$1 AND f.answer='missed' AND f.missed='they' AND f.created_at > now() - interval '30 days'`, who).Scan(&n)
	return n >= 2, err
}

// ---- 有人说已经租出了 (FY50) ----

// SayHouseGone is anyone's word that a home is rented, sold or not there:
// GoneVotes people in 30 days put the yellow bar up and the lister hears it.
func (a *App) SayHouseGone(ctx context.Context, customerID int64, code, what string) error {
	if what != "done" && what != "gone" {
		return ErrValidation("rented or sold, or no such home")
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error { return sayHouseGoneIn(ctx, tx, r, customerID, code, what, 1) })
}

func sayHouseGoneIn(ctx context.Context, tx pgx.Tx, r HouseRules, customerID int64, code, what string, weight int) error {
	if !houseCodeOK(code) {
		return errHouseNotFound
	}
	var id, owner, store int64
	var status, phase, deal, title string
	var current, live bool
	var said, kept *time.Time
	err := tx.QueryRow(ctx, `SELECT id, coalesce(customer_id, 0), coalesce(branch_id, 0), status, phase, deal, title, expires_at > now(), said_gone_at, said_kept_at,
				branch_id IS NULL OR `+houseStoreLiveSQL+` FROM house_listings h WHERE code=$1 FOR NO KEY UPDATE`, code).
		Scan(&id, &owner, &store, &status, &phase, &deal, &title, &current, &said, &kept, &live)
	if isNoRows(err) || err == nil && (!live || status != "published") {
		return errHouseNotFound
	}
	if err != nil {
		return err
	}
	if owner == customerID {
		return ErrValidation("this is your own home")
	}
	if phase != "open" && phase != "talking" || !current {
		return errHouseEnded
	}
	if _, err := tx.Exec(ctx, `INSERT INTO house_gone (house_id, customer_id, what, weight) VALUES ($1,$2,$3,$4)
			ON CONFLICT (house_id, customer_id) DO UPDATE SET what=EXCLUDED.what, weight=greatest(house_gone.weight, EXCLUDED.weight), at=now()`,
		id, customerID, what, weight); err != nil {
		return err
	}
	if said != nil {
		return nil
	}
	var votes int
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(weight), 0) FROM house_gone WHERE house_id=$1 AND at > greatest(now() - interval '30 days', $2::timestamptz)`,
		id, kept).Scan(&votes); err != nil {
		return err
	}
	if votes < r.GoneVotes {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE house_listings SET said_gone_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	still := "还在租"
	if deal != "rent" {
		still = "还在卖"
	}
	text := fmt.Sprintf("有人说“%s”可能已经租出或卖了。%d 天内点“%s”，黄条就撤掉；不点会先收起来。", title, r.GoneDays, still)
	if owner != 0 {
		return tell(ctx, tx, owner, Message{Kind: "community", Title: "有人说你的房源可能已经租出了", TitleEn: "People say your home may be gone",
			Body: text, BodyEn: title, Link: "/homes/" + code, Key: "homes.said_gone", Args: map[string]string{"title": title, "days": fmt.Sprint(r.GoneDays)}})
	}
	return enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: store, Text: text})
}

// KeepHouse is the lister's "还在租": the yellow bar goes and what was said
// before no longer counts. A person says it with a code texted to their
// number again (FY50); a store's member of staff who may list homes.
func (a *App) KeepHouse(ctx context.Context, by houseBy, code, otp string) error {
	if !houseCodeOK(code) {
		return errHouseNotFound
	}
	wrong := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the home first: a code is not even tried for one that is not theirs,
		// so what comes back never says if it was right (review bea0966 B51c-1)
		if err := houseToKeep(ctx, tx, by, code); err != nil {
			return err
		}
		if by.CustomerID != 0 {
			var phone string
			if err := tx.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, by.CustomerID).Scan(&phone); err != nil {
				return err
			}
			ok, err := a.useCode(ctx, tx, phone, strings.TrimSpace(otp), CodeCustomer)
			if err != nil {
				return err
			}
			if !ok {
				// the try counts: it is kept, five wrong and the code is no
				// more (useCode), and the answer is given once it is
				wrong = true
				return nil
			}
		}
		col, who := by.owner()
		tag, err := tx.Exec(ctx, `UPDATE house_listings h SET said_gone_at=NULL, said_kept_at=now(), updated_at=now()
			WHERE h.code=$1 AND h.`+col+`=$2 AND h.said_gone_at IS NOT NULL AND h.status IN ('published', 'folded')`, code, who)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errHouseNotFound
		}
		// one folded for it is out again
		_, err = tx.Exec(ctx, `UPDATE house_listings h SET status='published', flags=array_remove(flags, 'gone') WHERE h.code=$1 AND h.`+col+`=$2
			AND h.status='folded' AND 'gone' = ANY(h.flags)`, code, who)
		return err
	})
	if err == nil && wrong {
		return errBadCode
	}
	return err
}

// houseToKeep: the home is the lister's, and has the yellow bar.
func houseToKeep(ctx context.Context, q Querier, by houseBy, code string) error {
	col, who := by.owner()
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_listings h WHERE h.code=$1 AND h.`+col+`=$2 AND h.said_gone_at IS NOT NULL
		AND h.status IN ('published', 'folded'))`, code, who).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errHouseNotFound
	}
	return nil
}

// endHouseViewings calls off the visits still to come of homes that are no
// more (which: a test of h, with args from $1): the platform took one down,
// it is rented or sold, its lister took it off. A visitor whose visit was
// agreed on is told not to go (review bea0966 B51c-8: they were reminded two
// hours before, of a home taken down as a scam too); its card says why.
func endHouseViewings(ctx context.Context, q Querier, which string, args ...any) (int, error) {
	rows, err := q.Query(ctx, `WITH e AS (SELECT v.id, v.state, h.title, h.code FROM house_viewings v JOIN house_listings h ON h.id = v.house_id
			WHERE v.state IN ('asked', 'offered', 'confirmed') AND v.at > now() AND (`+which+`) FOR UPDATE OF v)
		UPDATE house_viewings v SET state='cancelled', cancel_by='', updated_at=now() FROM e WHERE e.id = v.id
		RETURNING v.customer_id, coalesce(v.message_id, 0), v.thread_id, e.state = 'confirmed', e.title`, args...)
	if err != nil {
		return 0, err
	}
	type visit struct {
		customer, msg, thread int64
		agreed                bool
		title                 string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (visit, error) {
		var v visit
		return v, r.Scan(&v.customer, &v.msg, &v.thread, &v.agreed, &v.title)
	})
	if err != nil {
		return 0, err
	}
	for _, v := range list {
		if v.msg != 0 {
			if _, err := q.Exec(ctx, `UPDATE deal_messages SET data = data || '{"state":"ended"}' WHERE id=$1`, v.msg); err != nil {
				return 0, err
			}
		}
		if !v.agreed {
			continue
		}
		if err := tell(ctx, q, v.customer, Message{Kind: "community", Title: "约好的看房取消了，先别过去", TitleEn: "Your viewing is off: do not go",
			Body: "“" + v.title + "”已经不在了（下架或者租出、卖掉了）。", BodyEn: "“" + v.title + "” is no longer listed.",
			Link: fmt.Sprintf("/me/deals/%d", v.thread), Key: "homes.viewing_off", Args: map[string]string{"title": v.title}}); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// houseViewingRound is the visits' part of the round: the hour before,
// the question after, the asks nobody answered in time.
func (a *App) houseViewingRound(ctx context.Context, tx pgx.Tx) (int, error) {
	// visits still to come of homes that ended without saying so (their
	// lister's account closed, a store stopped): called off first, so nobody
	// is reminded to go there
	n, err := endHouseViewings(ctx, tx, `h.status IN ('removed', 'deleted') OR h.phase IN ('done', 'off')`)
	if err != nil {
		return 0, err
	}
	type due struct {
		id, customer, owner, store, msg, thread int64
		at                                      time.Time
		title, code                             string
	}
	collect := func(rows pgx.Rows) ([]due, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
			var d due
			return d, r.Scan(&d.id, &d.customer, &d.owner, &d.store, &d.msg, &d.thread, &d.at, &d.title, &d.code)
		})
	}
	// two hours before (FY35)
	rows, err := tx.Query(ctx, `UPDATE house_viewings v SET reminded_at=now() FROM house_listings h
		WHERE h.id = v.house_id AND v.state='confirmed' AND v.reminded_at IS NULL AND v.at > now() AND v.at <= now() + interval '2 hours'
		RETURNING v.id, v.customer_id, coalesce(h.customer_id, 0), coalesce(h.branch_id, 0), coalesce(v.message_id, 0), v.thread_id, v.at, h.title, h.code`)
	if err != nil {
		return 0, err
	}
	soon, err := collect(rows)
	if err != nil {
		return 0, err
	}
	for _, d := range soon {
		for _, c := range []int64{d.customer, d.owner} {
			if c == 0 {
				continue
			}
			if err := tell(ctx, tx, c, Message{Kind: "community", Title: "2 小时后约了看房", TitleEn: "A visit in 2 hours", Body: d.title, BodyEn: d.title,
				Link: fmt.Sprintf("/me/deals/%d", d.thread), Key: "homes.viewing_soon", Args: map[string]string{"title": d.title}}); err != nil {
				return 0, err
			}
		}
		if d.owner == 0 && d.store != 0 {
			// a store's home: whoever handles it, on their phone, and the
			// store (review bea0966 B51c-9: only the visitor heard)
			if err := enqueue(ctx, tx, "deal_alert", dealAlertJob{ThreadID: d.thread, To: "other", Key: "viewing_soon"}); err != nil {
				return 0, err
			}
			if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: d.store,
				Text: fmt.Sprintf("2 小时后有人来看“%s”。来的是谁、约在几点，在“房源 → 看房”里。", d.title)}); err != nil {
				return 0, err
			}
		}
	}
	n += len(soon)
	// two hours after: how was it (FY37); did they come
	rows, err = tx.Query(ctx, `UPDATE house_viewings v SET asked_at=now() FROM house_listings h
		WHERE h.id = v.house_id AND v.state='confirmed' AND v.asked_at IS NULL AND v.at <= now() - interval '2 hours'
		RETURNING v.id, v.customer_id, coalesce(h.customer_id, 0), coalesce(h.branch_id, 0), coalesce(v.message_id, 0), v.thread_id, v.at, h.title, h.code`)
	if err != nil {
		return 0, err
	}
	after, err := collect(rows)
	if err != nil {
		return 0, err
	}
	for _, d := range after {
		if err := tell(ctx, tx, d.customer, Message{Kind: "community", Title: "看了吗？房子和房源上一样吗？", TitleEn: "Did you see it? Was it as listed?",
			Body: d.title, BodyEn: d.title, Link: "/me/viewings?said=" + idStr(d.id), Key: "homes.viewing_how", Args: map[string]string{"title": d.title}}); err != nil {
			return 0, err
		}
		if d.owner != 0 {
			if err := tell(ctx, tx, d.owner, Message{Kind: "community", Title: "约你看房的人来了吗？", TitleEn: "Did your visitor come?",
				Body: d.title, BodyEn: d.title, Link: "/me/viewings?came=" + idStr(d.id), Key: "homes.viewing_came", Args: map[string]string{"title": d.title}}); err != nil {
				return 0, err
			}
		} else if d.store != 0 {
			if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: d.store,
				Text: fmt.Sprintf("约好来看“%s”的人来了吗？到“房源 → 看房”里点一下“来了”或“没来”。", d.title)}); err != nil {
				return 0, err
			}
		}
	}
	n += len(after)
	// asked, never answered, and its time came: called off by itself
	rows, err = tx.Query(ctx, `UPDATE house_viewings v SET state='cancelled', updated_at=now() FROM house_listings h
		WHERE h.id = v.house_id AND v.state IN ('asked', 'offered') AND v.at <= now()
		RETURNING v.id, v.customer_id, coalesce(h.customer_id, 0), coalesce(h.branch_id, 0), coalesce(v.message_id, 0), v.thread_id, v.at, h.title, h.code`)
	if err != nil {
		return 0, err
	}
	lapsed, err := collect(rows)
	if err != nil {
		return 0, err
	}
	for _, d := range lapsed {
		if d.msg == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE deal_messages SET data = data || '{"state":"lapsed"}' WHERE id=$1`, d.msg); err != nil {
			return 0, err
		}
	}
	n += len(lapsed)
	return n, nil
}

// houseGoneRound folds the homes whose yellow bar their lister left for
// GoneDays (FY50): the platform sees them among the folded.
func (a *App) houseGoneRound(ctx context.Context, tx pgx.Tx, r HouseRules) (int, error) {
	rows, err := tx.Query(ctx, `UPDATE house_listings SET status='folded', flags = array_append(array_remove(flags, 'gone'), 'gone'), updated_at=now()
		WHERE status='published' AND said_gone_at IS NOT NULL AND said_gone_at <= now() - make_interval(days => $1)
		RETURNING coalesce(customer_id, 0), coalesce(branch_id, 0), title, code`, r.GoneDays)
	if err != nil {
		return 0, err
	}
	type folded struct {
		owner, store int64
		title, code  string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (folded, error) {
		var f folded
		return f, r.Scan(&f.owner, &f.store, &f.title, &f.code)
	})
	if err != nil {
		return 0, err
	}
	for _, f := range list {
		if f.owner == 0 {
			if f.store != 0 {
				if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: f.store,
					Text: fmt.Sprintf("“%s”先收起来了：有人说它已经租出或卖了，%d 天没有人答复。还在的话，到“房源”里点“还在租”“还在卖”就回来。", f.title, r.GoneDays)}); err != nil {
					return 0, err
				}
			}
			continue
		}
		if err := tell(ctx, tx, f.owner, Message{Kind: "community", Title: "你的房源先收起来了", TitleEn: "Your home was put away", Body: f.title, BodyEn: f.title,
			Link: "/homes/" + f.code, Key: "homes.gone_folded", Args: map[string]string{"title": f.title}}); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// viewingCardOf reads a card's data (for the tests and the page).
func viewingCardOf(data []byte) viewingCard {
	var c viewingCard
	_ = json.Unmarshal(data, &c)
	return c
}

// HouseKeepCode texts a lister the code that says their home is still
// there (FY50: a person says it again with their number): only for a home of
// theirs that has the bar (review bea0966 B51c-21).
func (a *App) HouseKeepCode(ctx context.Context, customerID int64, code, ip string) (string, error) {
	if !houseCodeOK(code) {
		return "", errHouseNotFound
	}
	if err := houseToKeep(ctx, a.DB, houseBy{CustomerID: customerID}, code); err != nil {
		return "", err
	}
	var phone string
	if err := a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, customerID).Scan(&phone); err != nil {
		return "", err
	}
	return a.sendCode(ctx, phone, ip, CodeCustomer, nil)
}
