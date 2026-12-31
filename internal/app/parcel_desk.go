package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The warehouse's side of parcels (docs/PARCEL_DESIGN.md §5.3): taking a
// parcel in (scan, weigh, photograph, shelve), parcels nobody could tell
// whose they are, and problems.

// InboundInput is a parcel as the warehouse takes it in.
type InboundInput struct {
	Tracking    string `json:"tracking"`
	Courier     string `json:"courier"`
	WarehouseID int64  `json:"warehouse_id"`
	// Mark is the customer's mark read off the label, for a parcel nobody
	// forecast; "" leaves it without a name (无主).
	Mark      string `json:"mark"`
	WeightG   int64  `json:"weight_g"`
	L         int    `json:"l"`
	W         int    `json:"w"`
	H         int    `json:"h"`
	GoodsType string `json:"goods_type"`
	Shelf     string `json:"shelf"`
	// Problem marks it a problem at once (banned, damaged, missing,
	// mismatch, confirm) with a note.
	Problem     string `json:"problem"`
	ProblemNote string `json:"problem_note"`
	// Keep are the warehouses of a member of staff kept to some
	// (ParcelScope): parcels go in one of them (kept to one: that one), and
	// another warehouse's are not theirs to change.
	Keep []int64 `json:"-"`
}

var parcelProblems = []string{"banned", "damaged", "missing", "mismatch", "confirm"}

func (in *InboundInput) clean() error {
	in.Tracking, in.Courier, in.Shelf = cleanTracking(in.Tracking), strings.TrimSpace(in.Courier), strings.TrimSpace(in.Shelf)
	in.ProblemNote = strings.TrimSpace(in.ProblemNote)
	switch {
	case !trackingRe.MatchString(in.Tracking):
		return Err(http.StatusUnprocessableEntity, "BAD_TRACKING", "a tracking number is 6 to 40 letters and digits")
	case in.WeightG < 1 || in.WeightG > 10_000_000:
		return ErrValidation("weigh the parcel (grams)")
	case (in.L == 0) != (in.W == 0) || (in.W == 0) != (in.H == 0):
		return ErrValidation("measure all three sides or none")
	case in.L < 0 || in.L > 1000 || in.W < 0 || in.W > 1000 || in.H < 0 || in.H > 1000:
		return ErrValidation("sides are 1 to 1000 cm")
	case len([]rune(in.Courier)) > 30 || len([]rune(in.Shelf)) > 20 || len([]rune(in.ProblemNote)) > 200:
		return ErrValidation("text too long")
	case in.GoodsType != "" && !slices.Contains(parcelGoods, in.GoodsType):
		return ErrValidation("invalid kind of goods")
	case in.Problem != "" && !slices.Contains(parcelProblems, in.Problem):
		return ErrValidation("invalid problem")
	}
	return nil
}

// InboundFind is what the warehouse learns from a tracking number: the
// parcel when it was forecast or is in already.
type InboundFind struct {
	Parcel *ParcelView `json:"parcel"`
}

// FindInbound looks a tracking number up at the store.
func (a *App) FindInbound(ctx context.Context, branchID int64, tracking string) (*InboundFind, error) {
	return a.FindInboundAs(ctx, branchID, ParcelScope{}, tracking)
}

// FindInboundAs looks it up for someone kept to a warehouse: a parcel
// forecast is theirs to take in wherever it was forecast to, one in
// another warehouse already is not there for them.
func (a *App) FindInboundAs(ctx context.Context, branchID int64, sc ParcelScope, tracking string) (*InboundFind, error) {
	tracking = cleanTracking(tracking)
	args := []any{branchID, tracking}
	where := `p.branch_id=$1 AND p.tracking=$2`
	if c := sc.parcelsWhere(&args); c != "" {
		where += ` AND (p.status='forecast'` + strings.Replace(c, ` AND `, ` OR `, 1) + `)`
	}
	ps, err := queryParcels(ctx, a.DB, branchID, where, args...)
	if err != nil {
		return nil, err
	}
	out := &InboundFind{}
	if len(ps) == 1 {
		out.Parcel = ps[0]
		sc.MaskParcel(out.Parcel)
	}
	return out, nil
}

// MarkHint is a member whose mark matches what was typed so far.
type MarkHint struct {
	MemberID int64  `json:"member_id"`
	Mark     string `json:"mark"`
	Name     string `json:"name"`
	// Phone4 is the last four of the phone number.
	Phone4 string `json:"phone4"`
}

// MarkHints suggests members from three or more characters of a mark.
func (a *App) MarkHints(ctx context.Context, branchID int64, q string) ([]MarkHint, error) {
	q = strings.ToUpper(strings.TrimSpace(q))
	out := []MarkHint{}
	if len(q) < 3 || len(q) > 20 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, CASE WHEN br.is_main THEN b.store_code ELSE br.code END || lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0') mk,
			m.name, right(m.phone, 4)
		FROM store_members m JOIN brands br ON br.id = m.brand_id JOIN branches b ON b.id = m.branch_id
		WHERE m.branch_id=$1 AND m.status='active'
			AND (CASE WHEN br.is_main THEN b.store_code ELSE br.code END || lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0')) LIKE '%' || $2 || '%'
		ORDER BY m.member_no LIMIT 10`, branchID, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h MarkHint
		if err := rows.Scan(&h.MemberID, &h.Mark, &h.Name, &h.Phone4); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// TakeIn takes a parcel into the warehouse (§5.3): a forecast one becomes
// stored for its customer; one nobody forecast goes to the mark read off its
// label, or stays without a name. Taking in a parcel already in corrects
// its weight, sides and shelf.
func (a *App) TakeIn(ctx context.Context, branchID int64, in InboundInput, actor Actor) (*ParcelView, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	var out *ParcelView
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		// a parcel in already moves only to a warehouse given: taken in
		// again to correct its weight it stays where it is (review 5b80f72
		// B15b-4). Given is what the caller named, or the one warehouse of
		// their post: the first of several of a post, filled in below for a
		// new parcel, is not one given, and it moved a parcel weighed again
		// by someone of two warehouses to the first of them (review 21f1e0c
		// B12b…B16-1)
		given := in.WarehouseID != 0 || len(in.Keep) == 1
		switch {
		case len(in.Keep) == 1 || len(in.Keep) > 1 && in.WarehouseID == 0:
			in.WarehouseID = in.Keep[0]
		case len(in.Keep) > 1 && !slices.Contains(in.Keep, in.WarehouseID):
			return ErrValidation("choose one of your warehouses")
		}
		if in.WarehouseID == 0 {
			ws, err := warehousesOf(ctx, tx, branchID, true)
			if err != nil {
				return err
			}
			if len(ws) == 0 {
				return Err(http.StatusConflict, "NO_WAREHOUSE", "add the warehouse first")
			}
			in.WarehouseID = ws[0].ID
		} else if _, err := warehouseOf(ctx, tx, branchID, in.WarehouseID); err != nil {
			if err == ErrNotFound {
				return ErrValidation("choose one of the warehouses")
			}
			return err
		}
		var byMark *Member
		if strings.TrimSpace(in.Mark) != "" {
			if byMark, err = findMark(ctx, tx, branchID, in.Mark); err == ErrNotFound {
				return Err(http.StatusUnprocessableEntity, "MARK_UNKNOWN", "no member of the store has this mark")
			} else if err != nil {
				return err
			}
		}
		var dims [3]*int
		if in.L > 0 {
			dims = [3]*int{&in.L, &in.W, &in.H}
		}
		status := "stored"
		if in.Problem != "" {
			status = "problem"
		}
		var id int64
		var owner, wasIn, claim *int64
		var was string
		err = tx.QueryRow(ctx, `SELECT id, member_id, status, warehouse_id, claim_member_id FROM parcels WHERE branch_id=$1 AND tracking=$2 FOR UPDATE`,
			branchID, in.Tracking).Scan(&id, &owner, &was, &wasIn, &claim)
		if err == nil && len(in.Keep) > 0 && was != "forecast" && (wasIn == nil || !slices.Contains(in.Keep, *wasIn)) {
			return errOtherWarehouse
		}
		first := false
		switch {
		case isNoRows(err):
			var member *int64
			if byMark != nil {
				member = &byMark.ID
			}
			if in.GoodsType == "" {
				in.GoodsType = "general"
			}
			if in.Courier == "" {
				in.Courier = courierOf(in.Tracking)
			}
			if err := tx.QueryRow(ctx, `INSERT INTO parcels (branch_id, warehouse_id, member_id, courier, tracking, status, problem,
				problem_note, goods_type, stored_at, stored_by, weight_g, l, w, h, shelf)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,now(),NULLIF($10, 0),$11,$12,$13,$14,$15) RETURNING id`,
				branchID, in.WarehouseID, member, in.Courier, in.Tracking, status, in.Problem, in.ProblemNote, in.GoodsType,
				actor.ID, in.WeightG, dims[0], dims[1], dims[2], in.Shelf).Scan(&id); err != nil {
				return err
			}
			owner, first = member, true
		case err != nil:
			return err
		case was == "forecast":
			// The label's mark is checked against who forecast it: a member
			// could forecast someone else's tracking number first. Another
			// mark holds the parcel as a problem with nobody's name until the
			// store gives it (docs/SECURITY_REVIEW_NEW_MODULES.md R14).
			if byMark != nil && owner != nil && *owner != byMark.ID {
				if err := audit(ctx, tx, branchID, 0, actor, "parcel.forecast_mark_differs", map[string]any{"parcel": id,
					"forecast_by": *owner, "label": byMark.ID}); err != nil {
					return err
				}
				owner, status, in.Problem = nil, "problem", "mismatch"
				in.ProblemNote = firstNonEmpty(in.ProblemNote, "forecast by another member than the label's mark")
			}
			if _, err := tx.Exec(ctx, `UPDATE parcels SET warehouse_id=$2, status=$3, problem=$4, problem_note=$5,
				goods_type=COALESCE(NULLIF($6, ''), goods_type), courier=COALESCE(NULLIF($7, ''), courier), stored_at=now(),
				stored_by=NULLIF($8, 0), weight_g=$9, l=$10, w=$11, h=$12, shelf=$13, member_id=$14, updated_at=now() WHERE id=$1`,
				id, in.WarehouseID, status, in.Problem, in.ProblemNote, in.GoodsType, in.Courier, actor.ID, in.WeightG,
				dims[0], dims[1], dims[2], in.Shelf, owner); err != nil {
				return err
			}
			first = true
		case was == "stored" || was == "problem":
			if byMark != nil && owner != nil && *owner != byMark.ID {
				return Err(http.StatusConflict, "MARK_MISMATCH", "this parcel is another member's")
			}
			if byMark != nil && owner == nil {
				// given its owner by the mark: they are told, as GiveParcel
				// tells them, and someone else who asked for it is told no
				// (review 5b80f72 B15b-10)
				owner = &byMark.ID
				if err := a.tellParcel(ctx, tx, b, byMark.ID, "parcel_stored", in.Tracking); err != nil {
					return err
				}
				if claim != nil && *claim != byMark.ID {
					if err := a.tellParcel(ctx, tx, b, *claim, "parcel_claim_refused", "…"+in.Tracking[max(0, len(in.Tracking)-4):]); err != nil {
						return err
					}
				}
			}
			if in.Problem == "" && was == "problem" {
				status = "problem" // a problem is cleared on its own (ClearProblem)
				in.Problem = "-"
			}
			if !given && wasIn != nil {
				in.WarehouseID = *wasIn
			}
			if _, err := tx.Exec(ctx, `UPDATE parcels SET warehouse_id=$2, member_id=$3, status=$4,
				problem = CASE WHEN $5 = '-' THEN problem ELSE $5 END,
				problem_note = CASE WHEN $5 = '-' THEN problem_note ELSE $6 END,
				goods_type=COALESCE(NULLIF($7, ''), goods_type), weight_g=$8, l=$9, w=$10, h=$11, shelf=$12,
				claim_member_id = CASE WHEN $3::bigint IS NULL THEN claim_member_id END, updated_at=now() WHERE id=$1`,
				id, in.WarehouseID, owner, status, in.Problem, in.ProblemNote, in.GoodsType, in.WeightG, dims[0], dims[1], dims[2],
				in.Shelf); err != nil {
				return err
			}
		default:
			return ErrInvalidState("this parcel is packed or gone already")
		}
		if first {
			if err := parcelEvent(ctx, tx, branchID, "parcel", id, "stored", "", actor); err != nil {
				return err
			}
			if owner != nil {
				if err := a.tellParcel(ctx, tx, b, *owner, "parcel_stored", in.Tracking); err != nil {
					return err
				}
			}
		}
		if status == "problem" && in.Problem != "-" {
			// the customer's days to decide start now (§4.9)
			if _, err := tx.Exec(ctx, `UPDATE parcels SET problem_at=now(), problem_reminded=false WHERE id=$1`, id); err != nil {
				return err
			}
			if err := parcelEvent(ctx, tx, branchID, "parcel", id, "problem", in.Problem, actor); err != nil {
				return err
			}
			if owner != nil {
				if err := a.tellParcel(ctx, tx, b, *owner, "parcel_problem", in.Tracking); err != nil {
					return err
				}
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "parcel.taken_in", map[string]any{"parcel": id, "tracking": in.Tracking,
			"weight_g": in.WeightG, "first": first, "member": owner}); err != nil {
			return err
		}
		list, err := queryParcels(ctx, tx, branchID, `p.id=$1`, id)
		if err != nil {
			return err
		}
		out = list[0]
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	return out, err
}

// tellParcel leaves the member a message about their parcels at the store:
// event names the text (msg.order.<event> on the pages), what the parcel
// (its tracking number), kv more of the text's {words}. Parcels taken in
// within the hour while the last such message is unread make one message
// ("3 parcels are in", §18); the customer's phone is told once for a burst
// of them (parcelPushLater).
func (a *App) tellParcel(ctx context.Context, tx pgx.Tx, b *Branch, memberID int64, event, what string, kv ...string) error {
	var customerID int64
	var slug string
	err := tx.QueryRow(ctx, `SELECT c.id, CASE WHEN br.is_main THEN b.slug ELSE br.slug END
		FROM store_members m JOIN customers c ON c.phone = m.phone JOIN brands br ON br.id = m.brand_id
		JOIN branches b ON b.id = m.branch_id WHERE m.id=$1`, memberID).Scan(&customerID, &slug)
	if isNoRows(err) {
		return nil // a member the store keeps for someone not signed up
	}
	if err != nil {
		return err
	}
	link := "/me/parcels/" + slug
	args := map[string]string{"store": b.Name, "no": what}
	for i := 0; i+1 < len(kv); i += 2 {
		args[kv[i]] = kv[i+1]
	}
	if event == "parcel_stored" {
		merged, err := mergeParcelNote(ctx, tx, customerID, link, b.Name, what)
		if err != nil || merged {
			if err == nil {
				err = parcelPushLater(ctx, tx, customerID)
			}
			return err
		}
	}
	t := sysTexts["sys.order."+event]
	title, titleEn := t["zh"], t["en"]
	for k, v := range args {
		title, titleEn = strings.ReplaceAll(title, "{"+k+"}", v), strings.ReplaceAll(titleEn, "{"+k+"}", v)
	}
	body := b.Name + " · " + what
	m := Message{Kind: "order", Title: title, TitleEn: titleEn, Body: body, BodyEn: body, Link: link, Key: "order." + event, Args: args}
	if err := tell(ctx, tx, customerID, m); err != nil {
		return err
	}
	return parcelPushLater(ctx, tx, customerID)
}

// mergeParcelNote adds a parcel taken in to the customer's unread message
// of the last hour about parcels taken in at the same store, if any.
func mergeParcelNote(ctx context.Context, tx pgx.Tx, customerID int64, link, store, tracking string) (bool, error) {
	var id int64
	var args map[string]string
	err := tx.QueryRow(ctx, `SELECT id, msg_args FROM customer_messages WHERE customer_id=$1 AND link=$2
		AND msg_key IN ('order.parcel_stored', 'order.parcel_stored_n') AND read_at IS NULL AND created_at > now() - interval '1 hour'
		ORDER BY id DESC LIMIT 1 FOR UPDATE`, customerID, link).Scan(&id, &args)
	if isNoRows(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	n, _ := strconv.Atoi(args["n"])
	n = max(n, 1) + 1
	nos := args["no"]
	if len([]rune(nos)) < 120 {
		nos += "、" + tracking
	} else if !strings.HasSuffix(nos, "…") {
		nos += "…"
	}
	args["n"], args["no"], args["store"] = strconv.Itoa(n), nos, store
	t := sysTexts["sys.order.parcel_stored_n"]
	title := strings.ReplaceAll(t["zh"], "{n}", args["n"])
	titleEn := strings.ReplaceAll(t["en"], "{n}", args["n"])
	_, err = tx.Exec(ctx, `UPDATE customer_messages SET msg_key='order.parcel_stored_n', msg_args=$2, title=$3, title_en=$4,
		body=$5, body_en=$5, created_at=now() WHERE id=$1`, id, args, title, titleEn, store+" · "+nos)
	return true, err
}

// DeskFilter picks the parcels the desk lists.
type DeskFilter struct {
	// View is today (taken in today), unknown, claims, forecast (overdue
	// first), stored, problem or all; Q a tracking number, mark or phone
	// (not a phone for a partner).
	View  string
	Q     string
	Scope ParcelScope
}

// DeskParcels lists the store's parcels for the desk.
func (a *App) DeskParcels(ctx context.Context, branchID int64, f DeskFilter) ([]*ParcelView, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	where := `p.branch_id=$1`
	args := []any{branchID}
	order := ` ORDER BY COALESCE(p.stored_at, p.forecast_at) DESC, p.id DESC`
	switch f.View {
	case "today":
		args = append(args, b.location().String())
		where += ` AND p.stored_at >= date_trunc('day', now() AT TIME ZONE $2) AT TIME ZONE $2`
	case "unknown":
		where += ` AND p.member_id IS NULL AND p.status IN ('stored', 'problem')`
		order = ` ORDER BY p.stored_at`
	case "claims":
		where += ` AND p.member_id IS NULL AND p.claim_member_id IS NOT NULL`
		order = ` ORDER BY p.claim_at`
	case "forecast":
		where += ` AND p.status='forecast'`
		order = ` ORDER BY p.forecast_at`
	case "stored", "problem", "packing", "shipped":
		args = append(args, f.View)
		where += ` AND p.status=$2`
	case "", "all":
	default:
		return nil, ErrValidation("invalid view")
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		if len(q) > 40 {
			return nil, ErrValidation("search too long")
		}
		args = append(args, strings.ToUpper(q))
		n := len(args)
		// a partner does not search by phone: the number goes with the
		// words that use it. Given without them, the query had a value no
		// part of it read, the database could not tell its type and every
		// search of a partner's was a 500 (review 21f1e0c B12b…B16-2)
		phone := ""
		if !f.Scope.Partner {
			args = append(args, phoneLook(q))
			phone = ` OR ` + phoneHas("m.phone", "$"+strconv.Itoa(len(args)))
		}
		where += ` AND (upper(p.tracking) LIKE '%' || $` + strconv.Itoa(n) + ` || '%'` + phone + `
			OR EXISTS (SELECT 1 FROM brands br JOIN branches bb ON bb.id = br.branch_id WHERE br.id = m.brand_id
				AND (CASE WHEN br.is_main THEN bb.store_code ELSE br.code END || lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0')) LIKE '%' || $` + strconv.Itoa(n) + ` || '%'))`
	}
	where += f.Scope.parcelsWhere(&args)
	out, err := queryParcels(ctx, a.DB, branchID, where+order+` LIMIT 300`, args...)
	f.Scope.MaskParcels(out)
	return out, err
}

// GiveParcel gives a parcel without a name to a member (by mark): a claim
// the store agrees with, or the store working it out itself (Q22). An empty
// mark refuses the claim waiting on it.
func (a *App) GiveParcel(ctx context.Context, branchID, parcelID int64, mark string, actor Actor) (*ParcelView, error) {
	var out *ParcelView
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		var tracking string
		var claim *int64
		if err := tx.QueryRow(ctx, `SELECT tracking, claim_member_id FROM parcels WHERE id=$1 AND branch_id=$2 AND member_id IS NULL
			FOR UPDATE`, parcelID, branchID).Scan(&tracking, &claim); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if strings.TrimSpace(mark) == "" {
			if claim == nil {
				return ErrInvalidState("nobody asked for this parcel")
			}
			if _, err := tx.Exec(ctx, `UPDATE parcels SET claim_member_id=NULL, claim_at=NULL, updated_at=now() WHERE id=$1`, parcelID); err != nil {
				return err
			}
			if err := a.tellParcel(ctx, tx, b, *claim, "parcel_claim_refused", "…"+tracking[max(0, len(tracking)-4):]); err != nil {
				return err
			}
		} else {
			m, err := findMark(ctx, tx, branchID, mark)
			if err == ErrNotFound {
				return Err(http.StatusUnprocessableEntity, "MARK_UNKNOWN", "no member of the store has this mark")
			} else if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE parcels SET member_id=$2, claim_member_id=NULL, claim_at=NULL, updated_at=now() WHERE id=$1`,
				parcelID, m.ID); err != nil {
				return err
			}
			if err := a.tellParcel(ctx, tx, b, m.ID, "parcel_stored", tracking); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "parcel.given", map[string]any{"parcel": parcelID, "mark": mark, "claim": claim}); err != nil {
			return err
		}
		list, err := queryParcels(ctx, tx, branchID, `p.id=$1`, parcelID)
		if err != nil {
			return err
		}
		out = list[0]
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	return out, err
}

// SetParcelProblem marks a parcel in the warehouse a problem (problem one of
// parcelProblems), or clears it ("") so that it can be packed.
func (a *App) SetParcelProblem(ctx context.Context, branchID, parcelID int64, problem, note string, actor Actor) (*ParcelView, error) {
	note = strings.TrimSpace(note)
	if (problem != "" && !slices.Contains(parcelProblems, problem)) || len([]rune(note)) > 200 {
		return nil, ErrValidation("invalid problem")
	}
	var out *ParcelView
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		status := "stored"
		if problem != "" {
			status = "problem"
		}
		var owner *int64
		var tracking string
		if err := tx.QueryRow(ctx, `UPDATE parcels SET status=$3, problem=$4, problem_note=$5, updated_at=now(),
			problem_at = CASE WHEN $3 = 'problem' THEN now() END, problem_reminded=false
			WHERE id=$1 AND branch_id=$2 AND status IN ('stored', 'problem') RETURNING member_id, tracking`,
			parcelID, branchID, status, problem, note).Scan(&owner, &tracking); err != nil {
			if isNoRows(err) {
				return ErrInvalidState("only a parcel in the warehouse")
			}
			return err
		}
		node := "problem"
		if problem == "" {
			node, note = "note", "problem_cleared"
		}
		if err := parcelEvent(ctx, tx, branchID, "parcel", parcelID, node, firstNonEmpty(problem, note), actor); err != nil {
			return err
		}
		if owner != nil && problem != "" {
			if err := a.tellParcel(ctx, tx, b, *owner, "parcel_problem", tracking); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "parcel.problem", map[string]any{"parcel": parcelID, "problem": problem, "note": note}); err != nil {
			return err
		}
		list, err := queryParcels(ctx, tx, branchID, `p.id=$1`, parcelID)
		if err != nil {
			return err
		}
		out = list[0]
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	return out, err
}

// ---- photos ----

const parcelPhotosMax = 8

var errNoParcelPhoto = Err(http.StatusNotFound, "NOT_FOUND", "there is no photo")

// AddParcelPhoto keeps a photo of a parcel: outside (外观) or opened (开箱).
func (a *App) AddParcelPhoto(ctx context.Context, branchID, parcelID int64, kind string, up Upload) (*ParcelView, error) {
	if kind != "outside" && kind != "open" {
		return nil, ErrValidation("outside or open")
	}
	if err := a.addParcelPhoto(ctx, branchID, parcelID, kind, up, "parcel_photo"); err != nil {
		return nil, err
	}
	list, err := queryParcels(ctx, a.DB, branchID, `p.id=$1`, parcelID)
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

func (a *App) addParcelPhoto(ctx context.Context, branchID, parcelID int64, kind string, up Upload, uploadKind string) error {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	// a label taken again takes the place of the one before, so retakes do
	// not fill the parcel's photos (review 5b80f72 B15b-15)
	var n int
	err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM parcel_photos f WHERE f.parcel_id = p.id AND f.kind <> 'claim'
			AND NOT ($3 = 'label' AND f.kind = 'label')) FROM parcels p
		WHERE p.id=$1 AND p.branch_id=$2`, parcelID, branchID, kind).Scan(&n)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if n >= parcelPhotosMax {
		return Err(http.StatusConflict, "TOO_MANY_PHOTOS", "a parcel keeps at most 8 photos")
	}
	f, err := a.placePhoto(ctx, uploadKind, branchID, up)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if kind == "label" {
			if _, err := tx.Exec(ctx, `DELETE FROM parcel_photos WHERE parcel_id=$1 AND branch_id=$2 AND kind='label'`, parcelID, branchID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO parcel_photos (branch_id, parcel_id, kind, image, object, small, small_object) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			branchID, parcelID, kind, f.Data, f.Object, f.Small, f.SmallObject)
		return err
	})
}

// AddBoxPhoto keeps a photo of a packed box.
func (a *App) AddBoxPhoto(ctx context.Context, branchID, boxID int64, up Upload) error {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	var n int
	err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM parcel_photos f WHERE f.box_id = x.id) FROM parcel_boxes x
		JOIN parcel_shipments s ON s.order_id = x.order_id WHERE x.id=$1 AND s.branch_id=$2`, boxID, branchID).Scan(&n)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if n >= 4 {
		return Err(http.StatusConflict, "TOO_MANY_PHOTOS", "a box keeps at most 4 photos")
	}
	f, err := a.placePhoto(ctx, "parcel_photo", branchID, up)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO parcel_photos (branch_id, box_id, kind, image, object, small, small_object) VALUES ($1,$2,'box',$3,$4,$5,$6)`,
		branchID, boxID, f.Data, f.Object, f.Small, f.SmallObject)
	return err
}

// StoreParcelPhoto answers a photo to the store it belongs to.
func (a *App) StoreParcelPhoto(ctx context.Context, branchID, photoID int64, small bool) (File, error) {
	return a.photoBy(ctx, errNoParcelPhoto, small, "", `SELECT %s FROM parcel_photos p WHERE p.id=$1 AND p.branch_id=$2`, photoID, branchID)
}

// ParcelPhotoOfClaim says a store's photo is of a claim (理赔): what came
// broken, or a receipt of a payment made outside the system. Those are for
// who handles claims (docs/SECURITY_REVIEW_NEW_MODULES.md R17).
func (a *App) ParcelPhotoOfClaim(ctx context.Context, branchID, photoID int64) (bool, error) {
	var claim bool
	err := a.DB.QueryRow(ctx, `SELECT claim_id IS NOT NULL FROM parcel_photos WHERE id=$1 AND branch_id=$2`, photoID, branchID).Scan(&claim)
	if isNoRows(err) {
		return false, nil // not found when it is read
	}
	return claim, err
}

// CustomerParcelPhoto answers a photo to a customer: only of their own
// parcels, boxes and claims (理赔) at the store the photo is of. A parcel
// nobody's yet shows none: its label has someone else's name, phone and
// tracking number (docs/SECURITY_DESIGN.md SEC-4).
func (a *App) CustomerParcelPhoto(ctx context.Context, phone string, photoID int64, small bool) (File, error) {
	return a.photoBy(ctx, errNoParcelPhoto, small, "", `SELECT %s FROM parcel_photos p
		LEFT JOIN parcels k ON k.id = p.parcel_id
		LEFT JOIN parcel_boxes x ON x.id = p.box_id LEFT JOIN parcel_shipments s ON s.order_id = x.order_id
		LEFT JOIN parcel_claims c ON c.id = p.claim_id LEFT JOIN parcel_shipments cs ON cs.order_id = c.order_id
		WHERE p.id=$1 AND p.kind <> 'claim' AND EXISTS (SELECT 1 FROM store_members m
			WHERE m.id = COALESCE(k.member_id, s.member_id, cs.member_id) AND m.branch_id = p.branch_id AND m.phone=$2)`,
		photoID, phone)
}

// SetParcelLevel puts a member on one of the store's levels by its number,
// or on none (0): their next quote's freight is at its price (JY13); a quote
// given already holds (JY9).
func (a *App) SetParcelLevel(ctx context.Context, branchID, memberID int64, level int, actor Actor) error {
	set, err := parcelSettings(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	if level != 0 && set.level(level) == nil {
		return ErrValidation("choose one of the store's member levels")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE store_members SET parcel_level=$3, updated_at=now() WHERE id=$1 AND branch_id=$2`, memberID, branchID, level)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		name := ""
		if l := set.level(level); l != nil {
			name = l.Name
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.level", map[string]any{"member": memberID, "level": level, "name": name})
	})
}

// SetParcelCOD lets a member pay when their boxes come, or stops it (Q9).
func (a *App) SetParcelCOD(ctx context.Context, branchID, memberID int64, on bool, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE store_members SET parcel_cod=$3, updated_at=now() WHERE id=$1 AND branch_id=$2`, memberID, branchID, on)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.cod", map[string]any{"member": memberID, "on": on})
	})
}
