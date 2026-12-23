package app

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The line for services (到店服务, docs/BOOKING_DESIGN.md §9.1,
// docs/SERVICE_DESIGN.md §5.7, §6.5): a guest who comes in without a
// booking takes a number for a service and waits for someone or for
// anyone (a woman or a man, where the store lets guests ask). The number's
// letter is the service's category (A 剪发, B 烫染). The board (排钟板)
// works out how long each waits and who should take them; calling a
// number calls it to a person ("请 A012 到 Ken"), and starting it opens a
// service order for the guest (直接来).

var errNoServiceHere = Err(http.StatusConflict, "ITEM_UNAVAILABLE", "this service is not offered at the door")

// serviceLetter is the letter of a service's numbers: its category's place
// among the categories that hold services.
func serviceLetter(ctx context.Context, q Querier, branchID, categoryID int64) (string, error) {
	rows, err := q.Query(ctx, `SELECT c.id FROM menu_categories c WHERE c.branch_id=$1 AND NOT c.archived
		AND EXISTS (SELECT 1 FROM menu_items i WHERE i.category_id = c.id AND i.kind='service' AND NOT i.archived)
		ORDER BY c.sort, c.id`, branchID)
	if err != nil {
		return "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return "", err
	}
	i := slices.Index(ids, categoryID)
	if i < 0 {
		i = 0
	}
	return string(rune('A' + min(i, 25))), nil
}

// takeServiceTicket gives out a number for a service.
func (a *App) takeServiceTicket(ctx context.Context, b *Branch, set QueueSettings, in TakeTicketInput, tags []string, actor Actor) (*QueueTicket, error) {
	if !set.Service {
		return nil, errQueueClosed
	}
	if in.Source == "qr" && (set.Paused || b.Suspended || b.FeeLocked) {
		return nil, errQueueClosed
	}
	if in.Source == "qr" && b.Preparing {
		return nil, errOpeningSoon
	}
	if in.People > 9 {
		return nil, ErrValidation("people must be 1 to 9")
	}
	if !slices.Contains([]string{"", "f", "m"}, in.Gender) {
		return nil, ErrValidation("gender is f, m or empty")
	}
	if in.StaffID != 0 || !b.booking().GenderPick {
		in.Gender = ""
	}
	now := time.Now()
	today := b.bizDate(now)
	var clientHash []byte
	if in.Client != "" {
		clientHash = hashToken("queue-client:" + in.Client)
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7071, $1::int)`, b.ID); err != nil {
			return err
		}
		if again, err := takenBefore(ctx, tx, b.ID, in, &id); err != nil || again {
			return err
		}
		var category int64
		var kind string
		var published, soldOut, archived, online bool
		err := tx.QueryRow(ctx, `SELECT category_id, kind, published, sold_out, archived, online_bookable FROM menu_items WHERE id=$1 AND branch_id=$2`,
			in.ItemID, b.ID).Scan(&category, &kind, &published, &soldOut, &archived, &online)
		// a guest picks only what guests may book themselves (not "加钟")
		if isNoRows(err) || (err == nil && (kind != ItemService || !published || soldOut || archived || (in.Source == "qr" && !online))) {
			return errNoServiceHere
		}
		if err != nil {
			return err
		}
		var want *int64
		if in.StaffID != 0 {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_staff s WHERE s.id=$1 AND s.branch_id=$2 AND s.active
				AND (NOT EXISTS (SELECT 1 FROM item_staff WHERE item_id=$3) OR EXISTS (SELECT 1 FROM item_staff WHERE item_id=$3 AND staff_id=s.id)))`,
				in.StaffID, b.ID, in.ItemID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return Err(http.StatusConflict, "STAFF_UNAVAILABLE", "this person does not do this service")
			}
			want = &in.StaffID
		}
		if in.Source == "qr" {
			var busy bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM queue_tickets WHERE branch_id=$1 AND biz_date=$2::date
				AND status IN ('waiting','called') AND ((client_hash IS NOT NULL AND client_hash = $3) OR ($4 <> '' AND phone = $4)))`,
				b.ID, today, clientHash, in.Phone).Scan(&busy); err != nil {
				return err
			}
			if busy {
				return Err(http.StatusConflict, "QUEUE_HAS_TICKET", "you already have a number in this line")
			}
		}
		letter, err := serviceLetter(ctx, tx, b.ID, category)
		if err != nil {
			return err
		}
		var seq int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(seq), 0) + 1 FROM queue_tickets WHERE branch_id=$1 AND biz_date=$2::date AND letter=$3`,
			b.ID, today, letter).Scan(&seq); err != nil {
			return err
		}
		rank := float64(now.UnixMilli()) / 1000
		if in.Priority {
			var first *float64
			if err := tx.QueryRow(ctx, `SELECT min(rank) FROM queue_tickets WHERE branch_id=$1 AND group_id IS NULL AND biz_date=$2::date
				AND status='waiting'`, b.ID, today).Scan(&first); err != nil {
				return err
			}
			if first != nil {
				rank = *first - 1
			}
		}
		nonce := randomBytes(16)
		var creator *int64
		if actor.Type == "staff" && actor.ID != 0 {
			creator = &actor.ID
		}
		jump := ""
		if in.Priority {
			jump = in.Reason
		}
		if err := tx.QueryRow(ctx, `INSERT INTO queue_tickets (branch_id, biz_date, letter, seq, people, source, phone, tags,
			rank, jump_reason, lang, token_hash, token_nonce, client_hash, created_by, item_id, want_staff_id, gender)
			VALUES ($1,$2::date,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18) RETURNING id`,
			b.ID, today, letter, seq, in.People, in.Source, in.Phone, tags, rank, jump, in.Lang,
			hashToken(a.ticketToken(nonce)), nonce, clientHash, creator, in.ItemID, want, in.Gender).Scan(&id); err != nil {
			return err
		}
		detail := map[string]any{"people": in.People, "source": in.Source, "item_id": in.ItemID, "staff_id": in.StaffID}
		if in.Priority {
			detail["priority"], detail["reason"] = true, in.Reason
		}
		if err := queueEvent(ctx, tx, b.ID, id, actor, "take", detail); err != nil {
			return err
		}
		if err := takenNow(ctx, tx, b.ID, in.Key, id); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID})
	})
	if err != nil {
		return nil, err
	}
	return a.deskTicket(ctx, b.ID, id)
}

// callServiceTicket calls a number for a service to a person: the one
// given, the one it was called to before, or the one the guest waits for.
func (a *App) callServiceTicket(ctx context.Context, tx pgx.Tx, t *lockedTicket, in QueueAction, actor Actor) error {
	staff := in.StaffID
	if staff == 0 && t.CalledStaffID != nil {
		staff = *t.CalledStaffID
	}
	if staff == 0 && t.WantStaffID != nil {
		staff = *t.WantStaffID
	}
	name := ""
	if staff != 0 {
		err := tx.QueryRow(ctx, `SELECT name FROM service_staff WHERE id=$1 AND branch_id=$2 AND active`, staff, t.branchID).Scan(&name)
		if isNoRows(err) {
			return ErrValidation("this person is not here")
		}
		if err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE queue_tickets SET status='called', calls=calls+1, called_at=now(), called_staff_id=$2
		WHERE id=$1`, t.ID, nullID(staff)); err != nil {
		return err
	}
	action := "call"
	if t.Status == "called" {
		action = "recall"
	}
	if err := queueEvent(ctx, tx, t.branchID, t.ID, actor, action, map[string]any{"staff": name}); err != nil {
		return err
	}
	if staff != 0 {
		if err := a.pushCalled(ctx, tx, staff, t.Number, t.Service); err != nil {
			return err
		}
	}
	return a.textCalled(ctx, tx, t.branchID, &t.QueueTicket, t.lang)
}

// QueueServicePublic is the line for services as guests and the screen see it.
type QueueServicePublic struct {
	// StaffWord, StaffWordEn: what the store calls its people, for a guest
	// reading Chinese or not (the line is the same for every language).
	StaffWord   string              `json:"staff_word"`
	StaffWordEn string              `json:"staff_word_en"`
	GenderPick  bool                `json:"gender_pick"`
	Items       []DeskItem          `json:"items"`
	Staff       []QueueServiceStaff `json:"staff"`
	// Anyone: numbers waiting for anyone; AnyMinutes: about how long a
	// number taken now for anyone waits (the first service).
	Anyone     int `json:"anyone"`
	AnyMinutes int `json:"any_minutes"`
	// est is each waiting number's wait.
	est map[int64]int
}

// QueueServiceStaff is a person on today, for "wait for someone".
type QueueServiceStaff struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Photo     string `json:"photo"`
	Gender    string `json:"gender"`
	LevelName string `json:"level_name"`
	// State: free, busy (serving, held or on a break) or later (on later today).
	State string `json:"state"`
	// Waiting: numbers waiting for them; Minutes: about how long a guest
	// who waits for them from now waits.
	Waiting int `json:"waiting"`
	Minutes int `json:"minutes"`
}

// estimateNew is about how long a guest taking a number now for item
// (waiting for staff, or anyone) waits: the board's plan with them last.
func (st *deskState) estimateNew(item, staff int64, gender string) int {
	it := st.bk.items[item]
	if it == nil || it.Service == nil {
		return 0
	}
	w := DeskWait{Kind: "ticket", TicketID: -1, ItemID: item, Minutes: it.Service.length(), tidy: it.Service.Buffer,
		roomIDs: it.Service.RoomKinds, Gender: gender, Status: "waiting", People: 1}
	if staff != 0 {
		w.StaffID, w.Chosen = &staff, true
	}
	saved := st.waiting
	st.waiting = append(slices.Clone(saved), w)
	st.suggest()
	est := -1
	if last := st.waiting[len(st.waiting)-1]; last.Suggest != nil {
		est = last.EstMinutes
	}
	st.waiting = saved
	st.suggest()
	return est
}

// servicePublic is the line for services without anyone's details.
func (a *App) servicePublic(ctx context.Context, b *Branch, tickets []QueueTicket) (*QueueServicePublic, error) {
	st, err := a.deskState(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	out := &QueueServicePublic{StaffWord: staffWord(b, "zh"), StaffWordEn: staffWord(b, "en"), GenderPick: st.set.GenderPick, Items: []DeskItem{},
		Staff: []QueueServiceStaff{}, est: map[int64]int{}}
	for _, it := range st.items() {
		if it.online {
			out.Items = append(out.Items, it)
		}
	}
	for _, w := range st.waiting {
		if w.Kind == "ticket" {
			out.est[w.TicketID] = w.EstMinutes
		}
	}
	waitingFor := map[int64]int{}
	for _, t := range tickets {
		if t.ItemID == nil || t.Status != "waiting" {
			continue
		}
		if t.WantStaffID != nil {
			waitingFor[*t.WantStaffID]++
		} else {
			out.Anyone++
		}
	}
	first := int64(0)
	if len(out.Items) > 0 {
		first = out.Items[0].ID
		out.AnyMinutes = max(0, st.estimateNew(first, 0, ""))
	}
	for _, s := range st.staff {
		if s.State == "off" {
			continue
		}
		state := "busy"
		switch s.State {
		case "free", "later":
			state = s.State
		}
		qs := QueueServiceStaff{ID: s.ID, Name: s.Name, Photo: s.Photo, Gender: s.Gender, LevelName: s.LevelName, State: state,
			Waiting: waitingFor[s.ID]}
		for _, it := range out.Items {
			if len(it.StaffIDs) == 0 || slices.Contains(it.StaffIDs, s.ID) {
				qs.Minutes = max(0, st.estimateNew(it.ID, s.ID, ""))
				break
			}
		}
		out.Staff = append(out.Staff, qs)
	}
	return out, nil
}

// ServiceWait is about how long a number taken now waits, for the guest's
// "take a number" page as they choose (a service, someone or anyone).
func (a *App) ServiceWait(ctx context.Context, slug string, item, staff int64, gender string) (int, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	st, err := a.deskState(ctx, a.DB, b.ID)
	if err != nil {
		return 0, err
	}
	if st.bk.items[item] == nil {
		return 0, errNoServiceHere
	}
	return st.estimateNew(item, staff, gender), nil
}
