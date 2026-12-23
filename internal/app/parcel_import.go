package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

// Excel imports for parcels (快递集运第四批, docs/PARCEL_DESIGN.md §5.6, §5.9,
// §19): the records of a warehouse that is not the store's own (a partner
// warehouse sends a sheet of what it took in: tracking number, mark, weight,
// sides, shelf, a link to its photo), and the steps of batches that went on
// an upstream line (a sheet of batch number, time, step, note). Both are read
// first and shown row by row (what each row becomes, or why it cannot be
// taken), then applied: a row that went wrong does not stop the others.

const parcelImportMax = 1000

// ParcelImportRow is one row of an imported sheet: what it says, and what it
// becomes or why not.
type ParcelImportRow struct {
	Row int `json:"row"` // the sheet's row number
	// the warehouse's sheet
	Tracking  string `json:"tracking,omitempty"`
	Mark      string `json:"mark,omitempty"`
	Courier   string `json:"courier,omitempty"`
	WeightG   int64  `json:"weight_g,omitempty"`
	L         int    `json:"l,omitempty"`
	W         int    `json:"w,omitempty"`
	H         int    `json:"h,omitempty"`
	Shelf     string `json:"shelf,omitempty"`
	PhotoLink string `json:"photo_link,omitempty"`
	// the steps' sheet
	Batch string     `json:"batch,omitempty"`
	At    *time.Time `json:"at,omitempty"`
	Node  string     `json:"node,omitempty"`
	Note  string     `json:"note,omitempty"`
	// Result: in (taken in for a member: forecast, or by the mark), unknown
	// (taken in without a name), update (in already: weight, sides and
	// shelf corrected), step (a batch's step), error.
	Result string `json:"result"`
	Who    string `json:"who,omitempty"`
	// Code says why a row cannot be taken (rowErrors), Error in words.
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

// rowErrors are why a row of an import cannot be taken.
var rowErrors = map[string]string{
	"weight":        "weight: kilograms, such as 2.5",
	"photo":         "the photo link is not a web address",
	"sides":         "sides: like 40×30×20 (cm), all three or none",
	"same":          "the same tracking number as a row above",
	"tracking":      "a tracking number is 6 to 40 letters and digits",
	"mark":          "no member of the store has this mark",
	"mark_mismatch": "this parcel was forecast by another member: check the label",
	"other_member":  "this parcel is in already as another member's: check the label",
	"gone":          "this parcel is packed or gone already",
	"warehouse":     "this parcel is in another warehouse of the store",
	"batch":         "no batch of the store has this number",
	"loading":       "the batch has not been sent off",
	"step":          "step: took off, sailed, at the port, in customs, cleared customs, at the destination or note",
	"note":          "the note is too long",
	"time":          "time: like 2026-12-04 10:30",
	"time_range":    "the time is in the future or more than six months ago",
}

// fail marks a row as not taken, for a reason of rowErrors, or for an error
// met when it was applied (code other).
func (r *ParcelImportRow) fail(code string, err error) {
	r.Result, r.Code = "error", code
	if err != nil {
		r.Error = errText(err)
		if e, ok := err.(*Error); ok && e.Code == "BAD_TRACKING" {
			r.Code = "tracking"
		}
	} else {
		r.Error = rowErrors[code]
	}
}

// ParcelImport is a sheet read (Done false) or applied (Done true).
type ParcelImport struct {
	Rows   []ParcelImportRow `json:"rows"`
	Counts map[string]int    `json:"counts"`
	Done   bool              `json:"done"`
}

func (r *ParcelImport) count() {
	r.Counts = map[string]int{}
	for _, x := range r.Rows {
		r.Counts[x.Result]++
	}
}

// the columns, by the header words a sheet may use (normHeader)
var parcelInboundCols = map[string][]string{
	"tracking": {"快递单号", "单号", "国内单号", "运单号", "tracking", "tracking no", "tracking number"},
	"mark":     {"唛头", "会员号", "mark"},
	"courier":  {"快递公司", "快递", "courier"},
	"kg":       {"重量", "重量kg", "实重", "weight", "weight kg", "kg"},
	"lwh":      {"长宽高", "尺寸", "size", "lwh", "dimensions"},
	"l":        {"长", "length"},
	"w":        {"宽", "width"},
	"h":        {"高", "height"},
	"shelf":    {"库位", "货架", "shelf"},
	"photo":    {"照片链接", "照片", "图片链接", "photo", "photo link", "photo url"},
}

var parcelStepCols = map[string][]string{
	"batch": {"批次号", "批次", "batch", "batch no"},
	"at":    {"时间", "日期时间", "time", "date"},
	"node":  {"节点", "状态", "轨迹节点", "step", "node", "status"},
	"note":  {"说明", "备注", "描述", "note", "description"},
}

// the steps' words, as a person writes them
var parcelStepWords = map[string]string{
	"已起飞": "flight", "起飞": "flight", "航班起飞": "flight", "took off": "flight", "flight": "flight",
	"已开船": "sailed", "开船": "sailed", "sailed": "sailed",
	"到港": "port", "已到港": "port", "at the port": "port", "port": "port",
	"清关中": "customs", "清关": "customs", "in customs": "customs", "customs": "customs",
	"已清关": "cleared", "清关完成": "cleared", "cleared customs": "cleared", "cleared": "cleared",
	"到达目的地": "dest", "到达目的国": "dest", "目的地": "dest", "at the destination": "dest", "dest": "dest",
	"说明": "note", "备注": "note", "note": "note",
}

// readSheet reads the first sheet of a workbook (in the media worker) into
// rows of cells with the header's columns found: col names the column of
// each key.
func (a *App) readSheet(ctx context.Context, content []byte, cols map[string][]string, need ...string) (rows [][]string, lines []int, col map[string]int, err error) {
	sheet, err := a.sheetRows(ctx, content, true)
	if err != nil {
		return nil, nil, nil, err
	}
	names := map[string]string{}
	for key, list := range cols {
		for _, n := range list {
			names[normHeader(n)] = key
		}
	}
	line := 0
	for _, cells := range sheet {
		line++
		if col == nil {
			found := map[string]int{}
			for i, c := range cells {
				// the whole cell, else one of its words ("快递单号 Tracking")
				for _, w := range append([]string{c}, strings.Fields(c)...) {
					if k, ok := names[normHeader(w)]; ok {
						if _, dup := found[k]; !dup {
							found[k] = i
						}
						break
					}
				}
			}
			ok := true
			for _, k := range need {
				if _, has := found[k]; !has {
					ok = false
				}
			}
			if ok {
				col = found
			} else if line >= 10 {
				break
			}
			continue
		}
		empty := true
		for _, c := range cells {
			if strings.TrimSpace(c) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		if len(rows) >= parcelImportMax {
			return nil, nil, nil, ErrValidation(fmt.Sprintf("at most %d rows at a time", parcelImportMax))
		}
		rows, lines = append(rows, cells), append(lines, line)
	}
	if col == nil {
		return nil, nil, nil, Err(http.StatusUnprocessableEntity, "NO_HEADER", "the first rows have no header with the columns needed: "+strings.Join(need, ", "))
	}
	return rows, lines, col, nil
}

func cellOf(cells []string, col map[string]int, key string) string {
	i, ok := col[key]
	if !ok || i >= len(cells) {
		return ""
	}
	return strings.TrimSpace(cells[i])
}

// sideNumbers reads "40×30×20", "40*30*20" or "40 30 20" (centimetres, up).
func sideNumbers(s string) (int, int, int, bool) {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '×' || r == 'x' || r == 'X' || r == '*' || r == ' ' || r == '/' })
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	var out [3]int
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(p), "cm"), 64)
		if err != nil || v <= 0 {
			return 0, 0, 0, false
		}
		out[i] = int(v + 0.999999)
	}
	return out[0], out[1], out[2], true
}

func sideOne(s string) (int, bool) {
	if s == "" {
		return 0, true
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(s), "cm"), 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return int(v + 0.999999), true
}

// gramsOf reads a weight in kilograms ("2.5", "2.5kg") or grams ("2500g").
func gramsOf(s string) (int64, bool) {
	s = strings.ToLower(strings.ReplaceAll(s, " ", ""))
	mul := 1000.0
	switch {
	case strings.HasSuffix(s, "kg"):
		s = strings.TrimSuffix(s, "kg")
	case strings.HasSuffix(s, "g"):
		s, mul = strings.TrimSuffix(s, "g"), 1
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return int64(v*mul + 0.5), true
}

func validPhotoLink(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && len(s) <= 500
}

// ImportInbound reads (apply false) or applies a warehouse's sheet of
// parcels taken in, into warehouseID (0: the store's first; someone kept to
// a warehouse: theirs; kept to several: the one of them named). Each row is taken in as at the desk (TakeIn):
// forecast, the mark, or without a name; a partner sees the marks only.
func (a *App) ImportInbound(ctx context.Context, branchID int64, sc ParcelScope, warehouseID int64, content []byte, apply bool,
	actor Actor) (*ParcelImport, error) {
	// someone kept to one warehouse: theirs. Kept to several, the one named
	// has to be one of them: a sheet with none named (or another's) went
	// into the first of their post without a word, and the parcels were not
	// on the list of the warehouse they came to (review 21f1e0c B12b…B16-11)
	switch {
	case len(sc.WarehouseIDs) == 1:
		warehouseID = sc.WarehouseIDs[0]
	case len(sc.WarehouseIDs) > 1 && !slices.Contains(sc.WarehouseIDs, warehouseID):
		return nil, ErrValidation("choose one of your warehouses")
	}
	cells, lines, col, err := a.readSheet(ctx, content, parcelInboundCols, "tracking", "kg")
	if err != nil {
		return nil, err
	}
	out := &ParcelImport{Rows: make([]ParcelImportRow, 0, len(cells))}
	seen := map[string]int{}
	ins := make([]InboundInput, len(cells))
	for i, c := range cells {
		r := ParcelImportRow{Row: lines[i], Tracking: cleanTracking(cellOf(c, col, "tracking")), Mark: cellOf(c, col, "mark"),
			Courier: cellOf(c, col, "courier"), Shelf: cellOf(c, col, "shelf"), PhotoLink: cellOf(c, col, "photo")}
		g, ok := gramsOf(cellOf(c, col, "kg"))
		r.WeightG = g
		switch {
		case !ok:
			r.fail("weight", nil)
		case !validPhotoLink(r.PhotoLink):
			r.fail("photo", nil)
		}
		if r.Result == "" {
			if s := cellOf(c, col, "lwh"); s != "" {
				if r.L, r.W, r.H, ok = sideNumbers(s); !ok {
					r.fail("sides", nil)
				}
			} else {
				l, ok1 := sideOne(cellOf(c, col, "l"))
				w, ok2 := sideOne(cellOf(c, col, "w"))
				h, ok3 := sideOne(cellOf(c, col, "h"))
				if !ok1 || !ok2 || !ok3 {
					r.fail("sides", nil)
				}
				r.L, r.W, r.H = l, w, h
			}
		}
		if r.Result == "" {
			if n, dup := seen[r.Tracking]; dup && r.Tracking != "" {
				r.fail("same", nil)
				r.Error = fmt.Sprintf("the same tracking number as row %d", n)
			} else {
				seen[r.Tracking] = r.Row
			}
		}
		ins[i] = InboundInput{Tracking: r.Tracking, Courier: r.Courier, WarehouseID: warehouseID, Mark: r.Mark, WeightG: r.WeightG,
			L: r.L, W: r.W, H: r.H, Shelf: r.Shelf, Keep: sc.WarehouseIDs}
		if r.Result == "" {
			probe := ins[i]
			if err := probe.clean(); err != nil {
				r.fail("other", err)
			}
		}
		out.Rows = append(out.Rows, r)
	}
	// what each row becomes, as the desk would see it
	for i := range out.Rows {
		r := &out.Rows[i]
		if r.Result != "" {
			continue
		}
		var member *Member
		if strings.TrimSpace(r.Mark) != "" {
			if member, err = findMark(ctx, a.DB, branchID, r.Mark); err == ErrNotFound {
				r.fail("mark", nil)
				continue
			} else if err != nil {
				return nil, err
			}
		}
		var status string
		var owner, in *int64
		var ownerMark, ownerName string
		err := a.DB.QueryRow(ctx, `SELECT p.status, p.member_id, COALESCE(CASE WHEN br.is_main THEN b.store_code ELSE br.code END
				|| lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0'), ''), COALESCE(m.name, ''), p.warehouse_id
			FROM parcels p LEFT JOIN store_members m ON m.id = p.member_id LEFT JOIN brands br ON br.id = m.brand_id
			LEFT JOIN branches b ON b.id = m.branch_id WHERE p.branch_id=$1 AND p.tracking=$2`, branchID, r.Tracking).
			Scan(&status, &owner, &ownerMark, &ownerName, &in)
		newName := ""
		if member != nil {
			newName = member.Name
		}
		if sc.Partner {
			ownerName, newName = "", ""
		}
		switch {
		case isNoRows(err):
			if member != nil {
				marks, err := marksOf(ctx, a.DB, []int64{member.ID})
				if err != nil {
					return nil, err
				}
				r.Result, r.Who = "in", strings.TrimSpace(marks[member.ID]+" "+newName)
			} else {
				r.Result = "unknown"
			}
		case err != nil:
			return nil, err
		case status != "forecast" && len(sc.WarehouseIDs) > 0 && (in == nil || !sc.InWarehouse(*in)):
			r.fail("warehouse", nil)
		case status == "forecast":
			if member != nil && owner != nil && *owner != member.ID {
				r.fail("mark_mismatch", nil)
			} else {
				r.Result, r.Who = "in", strings.TrimSpace(ownerMark+" "+ownerName)
			}
		case status != "stored" && status != "problem":
			// packed, sent or given out: the desk refuses it (review 5b80f72 B15b-7)
			r.fail("gone", nil)
		case member != nil && owner != nil && *owner != member.ID:
			r.fail("other_member", nil)
		default:
			r.Result, r.Who = "update", strings.TrimSpace(ownerMark+" "+ownerName)
		}
	}
	if apply {
		for i := range out.Rows {
			r := &out.Rows[i]
			if r.Result == "error" {
				continue
			}
			v, err := a.TakeIn(ctx, branchID, ins[i], actor)
			if err != nil {
				r.fail("other", err)
				continue
			}
			if r.PhotoLink != "" {
				if _, err := a.DB.Exec(ctx, `UPDATE parcels SET photo_link=$2 WHERE id=$1`, v.ID, r.PhotoLink); err != nil {
					return nil, err
				}
			}
		}
		out.Done = true
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			return audit(ctx, tx, branchID, 0, actor, "parcel.import_inbound", map[string]any{"rows": len(out.Rows)})
		}); err != nil {
			return nil, err
		}
	}
	out.count()
	return out, nil
}

// errText is an error's words for a row.
func errText(err error) string {
	if e, ok := err.(*Error); ok {
		return e.Message
	}
	return err.Error()
}

// stepTime reads a time from a sheet: an Excel date number or text like
// 2026-12-04 10:30, in the warehouse's time zone.
func stepTime(s string, loc *time.Location) (time.Time, bool) {
	if v, err := strconv.ParseFloat(s, 64); err == nil && v > 20000 && v < 80000 {
		t, err := excelize.ExcelDateToTime(v, false)
		if err != nil {
			return time.Time{}, false
		}
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc), true
	}
	s = strings.ReplaceAll(strings.TrimSpace(s), "/", "-")
	for _, f := range []string{"2006-1-2 15:04:05", "2006-1-2 15:04", "2006-1-2T15:04", "2006-1-2"} {
		if t, err := time.ParseInLocation(f, s, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// ImportBatchSteps reads (apply false) or applies a sheet of batch steps
// (an upstream line's track): each row a step of the batch it names, at the
// time written (the warehouse's clock). Applied, every batch's steps go in
// at once and its customers are told once, of its latest step.
func (a *App) ImportBatchSteps(ctx context.Context, branchID int64, content []byte, apply bool, actor Actor) (*ParcelImport, error) {
	cells, lines, col, err := a.readSheet(ctx, content, parcelStepCols, "batch", "at", "node")
	if err != nil {
		return nil, err
	}
	type batchRow struct {
		id     int64
		status string
		loc    *time.Location
	}
	batches := map[string]*batchRow{}
	out := &ParcelImport{Rows: make([]ParcelImportRow, 0, len(cells))}
	now := time.Now()
	for i, c := range cells {
		r := ParcelImportRow{Row: lines[i], Batch: strings.ToUpper(cellOf(c, col, "batch")), Note: cellOf(c, col, "note")}
		node := strings.ToLower(cellOf(c, col, "node"))
		r.Node = parcelStepWords[node]
		b, ok := batches[r.Batch]
		if !ok && r.Batch != "" {
			b = &batchRow{}
			var tz string
			err := a.DB.QueryRow(ctx, `SELECT pb.id, pb.status, COALESCE(w.timezone, 'Asia/Shanghai') FROM parcel_batches pb
				LEFT JOIN parcel_lines l ON l.id = pb.line_id LEFT JOIN parcel_warehouses w ON w.id = l.warehouse_id
				WHERE pb.branch_id=$1 AND upper(pb.no)=$2`, branchID, r.Batch).Scan(&b.id, &b.status, &tz)
			if isNoRows(err) {
				b = nil
			} else if err != nil {
				return nil, err
			} else if b.loc, err = time.LoadLocation(tz); err != nil {
				b.loc = time.FixedZone("CST", 8*3600)
			}
			batches[r.Batch] = b
		}
		switch {
		case b == nil:
			r.fail("batch", nil)
		case b.status == "loading":
			r.fail("loading", nil)
		case r.Node == "":
			r.fail("step", nil)
		case len([]rune(r.Note)) > 200:
			r.fail("note", nil)
		}
		if r.Result == "" {
			at, ok := stepTime(cellOf(c, col, "at"), b.loc)
			if !ok {
				r.fail("time", nil)
			} else if at.After(now.Add(time.Hour)) || at.Before(now.AddDate(0, -6, 0)) {
				r.fail("time_range", nil)
			} else {
				r.At, r.Result = &at, "step"
				// a step the batch has already is not written twice
				// (review 5b80f72 B15b-6)
				if had, err := stepHad(ctx, a.DB, b.id, &r); err != nil {
					return nil, err
				} else if had {
					r.Result = "had"
				}
			}
		}
		out.Rows = append(out.Rows, r)
	}
	if apply {
		order := []string{}
		for _, r := range out.Rows {
			if r.Result == "step" && !slices.Contains(order, r.Batch) {
				order = append(order, r.Batch)
			}
		}
		for _, no := range order {
			b := batches[no]
			err := a.inTx(ctx, func(tx pgx.Tx) error {
				var status string
				if err := tx.QueryRow(ctx, `SELECT status FROM parcel_batches WHERE id=$1 FOR UPDATE`, b.id).Scan(&status); err != nil {
					return err
				}
				if status == "loading" {
					return ErrInvalidState("send the batch off first")
				}
				var by *int64
				if actor.ID != 0 {
					by = &actor.ID
				}
				// the newest step on the way the batch had before: an older
				// one read in now is not news to its customers (review
				// 5b80f72 B15b-5); the store's own sending off is not a step
				// on the way
				var before *time.Time
				if err := tx.QueryRow(ctx, `SELECT max(at) FROM parcel_events WHERE batch_id=$1 AND node NOT IN ('note', 'departed')`, b.id).Scan(&before); err != nil {
					return err
				}
				var latest *ParcelImportRow
				for i := range out.Rows {
					r := &out.Rows[i]
					if r.Result != "step" || r.Batch != no {
						continue
					}
					if had, err := stepHad(ctx, tx, b.id, r); err != nil {
						return err
					} else if had {
						r.Result = "had"
						continue
					}
					if _, err := tx.Exec(ctx, `INSERT INTO parcel_events (branch_id, batch_id, node, at, note, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
						branchID, b.id, r.Node, *r.At, r.Note, by); err != nil {
						return err
					}
					if r.Node != "note" && (latest == nil || r.At.After(*latest.At)) {
						latest = r
					}
				}
				if latest != nil && (before == nil || latest.At.After(*before)) {
					rows, err := tx.Query(ctx, `SELECT DISTINCT ON (o.customer_phone) o.id FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
						WHERE s.batch_id=$1 AND o.acceptance_status='accepted' ORDER BY o.customer_phone, o.id`, b.id)
					if err != nil {
						return err
					}
					ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
					if err != nil {
						return err
					}
					for _, id := range ids {
						if err := a.notifyCustomer(ctx, tx, id, "parcel_"+latest.Node); err != nil {
							return err
						}
					}
				}
				return audit(ctx, tx, branchID, 0, actor, "parcel.import_steps", map[string]any{"batch": b.id})
			})
			if err != nil {
				for i := range out.Rows {
					if r := &out.Rows[i]; r.Batch == no && r.Result == "step" {
						r.fail("other", err)
					}
				}
			}
		}
		out.Done = true
	}
	out.count()
	return out, nil
}

// stepHad says whether the batch has this step already: the same step at the
// same minute, and for a note the same words.
func stepHad(ctx context.Context, q Querier, batchID int64, r *ParcelImportRow) (bool, error) {
	var had bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM parcel_events WHERE batch_id=$1 AND node=$2
		AND date_trunc('minute', at) = date_trunc('minute', $3::timestamptz) AND ($2 <> 'note' OR note = $4))`,
		batchID, r.Node, *r.At, r.Note).Scan(&had)
	return had, err
}

// ParcelImportTemplate is an empty sheet with the columns of an import:
// inbound (the warehouse's records) or steps (batch steps), headers in
// Chinese and English, one example row.
func ParcelImportTemplate(kind string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	var head, example []any
	switch kind {
	case "inbound":
		head = []any{"快递单号 Tracking", "唛头 Mark", "重量(kg) Weight", "长宽高(cm) Size", "库位 Shelf", "快递公司 Courier", "照片链接 Photo link"}
		example = []any{"SF1234567890", "ABC000123", 2.5, "40×30×20", "A-01", "顺丰", ""}
	case "steps":
		head = []any{"批次号 Batch", "时间 Time", "节点 Step", "说明 Note"}
		example = []any{"B-1", "2026-12-04 10:30", "已起飞", "CZ3091"}
	default:
		return nil, ErrNotFound
	}
	if err := f.SetSheetRow(sheet, "A1", &head); err != nil {
		return nil, err
	}
	if err := f.SetSheetRow(sheet, "A2", &example); err != nil {
		return nil, err
	}
	_ = f.SetColWidth(sheet, "A", "G", 20)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
