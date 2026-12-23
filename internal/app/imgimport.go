package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Importing goods from pictures of a price list
// (docs/MENU_IMAGE_IMPORT_DESIGN.md): the merchant uploads pictures, a
// background job reads each one, the rows are compared with the store's
// catalogue, and nothing is written until the merchant confirms. A confirmed
// import is written in one transaction and can be taken back for a week.

const (
	imageImportMaxImages    = 20
	imageImportMaxBytes     = 5 << 20
	imageImportMaxEdge      = 2576 // the largest picture the model reads at full size
	imageImportMaxRows      = 2000
	imageImportMaxPerImage  = 300
	imageImportUndoWindow   = 7 * 24 * time.Hour
	defaultVisionDailyLimit = 60
	imageReadTries          = 3
)

// ImportOwner is whose picture import it is: a store's own (HQ 0), or the
// head office's goods' (docs/CHAIN_DESIGN.md §24.9). The head office's are
// kept with its first store (Branch), as its pictures and sheets are, and
// read that store's allowance; a store never sees them.
type ImportOwner struct {
	Branch int64
	HQ     int64
}

// StoreImports is a store's own picture imports.
func StoreImports(branchID int64) ImportOwner { return ImportOwner{Branch: branchID} }

// HQImports is the head office's picture imports, for someone who may
// change its goods.
func (a *App) HQImports(ctx context.Context, s *HQScope) (ImportOwner, error) {
	if !s.Can(PermHQItems) {
		return ImportOwner{}, errHQForbidden
	}
	store, err := a.HQMediaStore(ctx, s.MerchantID)
	return ImportOwner{Branch: store, HQ: s.MerchantID}, err
}

// match is the condition on menu_imports (as alias m, "" for none) that
// the import is the owner's, with the owner as parameter $n; arg is that
// parameter. The head office's are found by the head office alone, so that
// they stay its own when its first store closes.
func (o ImportOwner) match(m string, n int) string {
	if m != "" {
		m += "."
	}
	if o.HQ != 0 {
		return fmt.Sprintf("%shq_merchant_id=$%d", m, n)
	}
	return fmt.Sprintf("%sbranch_id=$%d AND %shq_merchant_id IS NULL", m, n, m)
}

func (o ImportOwner) arg() int64 {
	if o.HQ != 0 {
		return o.HQ
	}
	return o.Branch
}

// hqID is the head office for the column, nil for a store's own.
func (o ImportOwner) hqID() *int64 {
	if o.HQ == 0 {
		return nil
	}
	return &o.HQ
}

// ImportImage is one uploaded picture and how its reading went.
type ImportImage struct {
	ID           int64  `json:"id"`
	Seq          int    `json:"seq"`
	Filename     string `json:"filename"`
	MediaType    string `json:"media_type"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Status       string `json:"status"` // queued, reading, done, failed
	Error        string `json:"error"`
	ItemCount    int    `json:"item_count"`
	Cached       bool   `json:"cached"`
	PriceChecked bool   `json:"price_checked"`
}

// ImportNote is something printed on a picture that is not an item.
type ImportNote struct {
	ImageID  int64  `json:"image_id"`
	Category string `json:"category,omitempty"`
	Text     string `json:"text"`
}

// ImportNotes are the remarks for whole categories and the other printed
// information (minimum order, phone) of an import's pictures.
type ImportNotes struct {
	Category []ImportNote `json:"category"`
	Other    []ImportNote `json:"other"`
}

// UndoResult says what taking an import back does (or did).
type UndoResult struct {
	Removed          int      `json:"removed"`         // new items still untouched: taken out
	KeptItems        int      `json:"kept_items"`      // new items published, edited or sold: left alone
	PricesRestored   int      `json:"prices_restored"` // prices put back
	PricesKept       int      `json:"prices_kept"`     // prices changed again since: left alone
	CategoriesRemove int      `json:"categories_removed"`
	Kept             []string `json:"kept"` // names of what was left alone
}

// ImageImport is a picture import with everything the review page shows.
type ImageImport struct {
	ID           int64         `json:"id"`
	Status       string        `json:"status"` // parsed (being reviewed), applied, undone, cancelled
	CreatedAt    time.Time     `json:"created_at"`
	AppliedAt    *time.Time    `json:"applied_at"`
	UndoneAt     *time.Time    `json:"undone_at"`
	CanUndo      bool          `json:"can_undo"`
	Uploader     string        `json:"uploader"`
	CreatedCount int           `json:"created_count"`
	UpdatedCount int           `json:"updated_count"`
	Images       []ImportImage `json:"images"`
	Rows         []ImageRow    `json:"rows"`
	Notes        ImportNotes   `json:"notes"`
	Plan         ImportPlan    `json:"plan"`
	UndoResult   *UndoResult   `json:"undo_result"`
	// Reading: pictures still waiting for or in the reader.
	Reading int `json:"reading"`
}

// VisionStatus tells the page whether pictures can be read and how many are
// left for the store today.
type VisionStatus struct {
	Enabled   bool `json:"enabled"`
	Limit     int  `json:"limit"`
	Used      int  `json:"used"`
	MaxImages int  `json:"max_images"`
	MaxEdge   int  `json:"max_edge"`
	PDF       bool `json:"pdf"`
}

// ImageImportStatus is the store's allowance for picture imports (the head
// office's is its first store's).
func (a *App) ImageImportStatus(ctx context.Context, own ImportOwner) (*VisionStatus, error) {
	branchID := own.Branch
	r := a.menuReader()
	limit, err := a.visionLimitFor(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	s := &VisionStatus{Enabled: r != nil, Limit: limit, MaxImages: imageImportMaxImages,
		MaxEdge: imageImportMaxEdge, PDF: readsPDF(r)}
	err = a.DB.QueryRow(ctx, visionUsedSQL, branchID).Scan(&s.Used)
	return s, err
}

// visionUsedSQL is how many readings a store's last day took: every picture
// not answered from an earlier reading, and every second try, also one
// waiting to be read. Shown, checked on a new picture and on a try again
// alike (review 58fcf7d L48). The readings of pictures that were taken out
// of their import again count too (menu_vision_spent; review 5b80f72 B11-2:
// a picture read and taken out freed its place, and the day had no end).
const visionUsedSQL = `SELECT count(*) + COALESCE(sum(GREATEST(attempts - 1, 0)), 0)
		+ count(*) FILTER (WHERE status = 'queued' AND attempts > 0)
		+ (SELECT COALESCE(sum(readings), 0) FROM menu_vision_spent WHERE branch_id=$1 AND spent_at > now() - interval '24 hours')
	FROM menu_import_images WHERE branch_id=$1 AND NOT cached AND created_at > now() - interval '24 hours'`

// PurgeVisionSpent drops the readings counted for pictures taken out of
// their import that no day counts any more (the last 24 hours do, two days
// are kept). Nothing dropped them: a row for each picture ever taken out
// stayed for good (review 21f1e0c B09…B12a-12).
func (a *App) PurgeVisionSpent(ctx context.Context) (int, error) {
	tag, err := a.DB.Exec(ctx, `DELETE FROM menu_vision_spent WHERE spent_at < now() - interval '2 days'`)
	return int(tag.RowsAffected()), err
}

// lockVision queues a store's new pictures and tries again, so that two at
// once do not both find the last reading of the day.
func lockVision(ctx context.Context, tx pgx.Tx, branchID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('vision:' || $1::bigint, 0))`, branchID)
	return err
}

// CreateImageImport starts a picture import. Nothing is read yet.
func (a *App) CreateImageImport(ctx context.Context, own ImportOwner, actor Actor) (int64, error) {
	if a.menuReader() == nil {
		return 0, Err(http.StatusServiceUnavailable, "VISION_OFF", "reading pictures is not set up")
	}
	var id int64
	// An administrator's import is shown as the platform's; who it was is
	// kept for the usage page.
	var uploader *int64
	if actor.ID != 0 && (actor.Type == "staff" || actor.Type == "admin") {
		uploader = &actor.ID
	}
	name := ""
	if actor.Type == "admin" {
		name = "platform"
	}
	err := a.DB.QueryRow(ctx, `INSERT INTO menu_imports (branch_id, hq_merchant_id, uploaded_by, filename, status, kind, uploader)
		SELECT b.id, $4, $2, '', 'parsed', 'image', CASE WHEN $3 <> '' THEN $3 ELSE COALESCE((SELECT display_name FROM users WHERE id = $2), '') END
		FROM branches b WHERE b.id = $1 AND b.deleted_at IS NULL RETURNING id`, own.Branch, uploader, name, own.hqID()).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// sniffImage says what an upload is and, for a picture, how large.
func sniffImage(content []byte) (mediaType string, w, h int, err error) {
	switch {
	case bytes.HasPrefix(content, []byte("%PDF-")):
		return "application/pdf", 0, 0, nil
	case len(content) > 3 && content[0] == 0xFF && content[1] == 0xD8 && content[2] == 0xFF:
		mediaType = "image/jpeg"
	case bytes.HasPrefix(content, []byte("\x89PNG\r\n\x1a\n")):
		mediaType = "image/png"
	default:
		return "", 0, 0, ErrValidation("the file must be a JPEG or PNG picture or a PDF")
	}
	cfg, _, derr := image.DecodeConfig(bytes.NewReader(content))
	if derr != nil {
		return "", 0, 0, ErrValidation("the picture cannot be opened")
	}
	return mediaType, cfg.Width, cfg.Height, nil
}

// AddImportImage stores one picture of an import and queues it for reading.
// Every picture is read on its own: one that fails does not hold up the rest.
func (a *App) AddImportImage(ctx context.Context, own ImportOwner, importID int64, filename string, content []byte) (*ImportImage, error) {
	if a.menuReader() == nil {
		return nil, Err(http.StatusServiceUnavailable, "VISION_OFF", "reading pictures is not set up")
	}
	filename = strings.TrimSpace(filename)
	if filename == "" || len(filename) > 200 || !utf8.ValidString(filename) {
		filename = "picture"
	}
	if len(content) == 0 {
		return nil, ErrValidation("the file is empty")
	}
	if len(content) > imageImportMaxBytes {
		return nil, Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is larger than 5 MB")
	}
	mediaType, w, h, err := sniffImage(content)
	if err != nil {
		return nil, err
	}
	if mediaType == "application/pdf" && !readsPDF(a.menuReader()) {
		return nil, ErrValidation("the model service in use takes JPEG and PNG pictures only, no PDF")
	}
	if w > imageImportMaxEdge || h > imageImportMaxEdge {
		return nil, ErrValidation(fmt.Sprintf("the picture must be at most %d pixels on its long side", imageImportMaxEdge))
	}
	sum := sha256.Sum256(content)
	img := &ImportImage{Filename: filename, MediaType: mediaType, Width: w, Height: h, Status: "queued"}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var branchID int64 // the store the import is kept with
		err := tx.QueryRow(ctx, `SELECT status, branch_id FROM menu_imports WHERE id=$1 AND `+own.match("", 2)+` AND kind='image' FOR UPDATE`,
			importID, own.arg()).Scan(&status, &branchID)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "parsed" {
			return ErrInvalidState("this import is finished (status: " + status + ")")
		}
		var n, used int
		if err := tx.QueryRow(ctx, `SELECT count(*), COALESCE(max(seq), 0) FROM menu_import_images WHERE import_id=$1`, importID).
			Scan(&n, &img.Seq); err != nil {
			return err
		}
		if n >= imageImportMaxImages {
			return ErrD(http.StatusConflict, "TOO_MANY_IMAGES", "an import takes at most 20 pictures", map[string]any{"max": imageImportMaxImages})
		}
		// The same picture read for this store in the last day is not read again.
		var again bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_import_images WHERE branch_id=$1 AND sha256=$2
			AND status='done' AND result IS NOT NULL AND finished_at > now() - interval '24 hours')`,
			branchID, hex.EncodeToString(sum[:])).Scan(&again); err != nil {
			return err
		}
		if !again {
			if err := lockVision(ctx, tx, branchID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, visionUsedSQL, branchID).Scan(&used); err != nil {
				return err
			}
			limit, err := a.visionLimitFor(ctx, tx, branchID)
			if err != nil {
				return err
			}
			if used >= limit {
				return ErrD(http.StatusTooManyRequests, "VISION_LIMIT", "today's pictures are used up", map[string]any{"limit": limit})
			}
		}
		img.Seq++
		img.Cached = again
		if err := tx.QueryRow(ctx, `INSERT INTO menu_import_images (import_id, branch_id, seq, filename, media_type, content,
			sha256, width, height, cached) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
			importID, branchID, img.Seq, filename, mediaType, content, hex.EncodeToString(sum[:]), w, h, again).Scan(&img.ID); err != nil {
			return err
		}
		return enqueue(ctx, tx, "menu_image_read", map[string]int64{"id": img.ID})
	})
	if err != nil {
		return nil, err
	}
	return img, nil
}

// ImportImageContent returns a picture of an import for the review page.
func (a *App) ImportImageContent(ctx context.Context, own ImportOwner, importID, imageID int64) ([]byte, string, error) {
	var content []byte
	var mediaType string
	err := a.DB.QueryRow(ctx, `SELECT g.content, g.media_type FROM menu_import_images g JOIN menu_imports m ON m.id = g.import_id
		WHERE g.id=$1 AND g.import_id=$2 AND `+own.match("m", 3), imageID, importID, own.arg()).Scan(&content, &mediaType)
	if isNoRows(err) || (err == nil && content == nil) {
		return nil, "", ErrNotFound
	}
	return content, mediaType, err
}

// ---- reading ----

// readImportImage is the background job for one picture. The model is called
// outside any transaction; a failure that may pass is tried again at once a
// few times, and after that the picture is marked failed for the merchant to
// retry, so that one bad picture never blocks the others.
func (a *App) readImportImage(ctx context.Context, imageID int64) error {
	var in MenuReadInput
	var importID, branchID int64
	var hq *int64 // the head office's goods' import
	var sum string
	var cached bool
	var uploadedBy *int64
	var uploader, uploaderName string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status, importStatus string
		err := tx.QueryRow(ctx, `SELECT g.import_id, g.branch_id, g.status, g.content, g.media_type, g.filename, g.sha256, g.cached,
				m.status, b.currency, b.menu_lang, m.uploaded_by, m.uploader, COALESCE(u.display_name, ''), m.hq_merchant_id
			FROM menu_import_images g JOIN menu_imports m ON m.id = g.import_id JOIN branches b ON b.id = g.branch_id
			LEFT JOIN users u ON u.id = m.uploaded_by
			WHERE g.id=$1 FOR UPDATE OF g`, imageID).
			Scan(&importID, &branchID, &status, &in.Image, &in.MediaType, &in.Filename, &sum, &cached, &importStatus, &in.Currency, &in.Lang,
				&uploadedBy, &uploader, &uploaderName, &hq)
		if isNoRows(err) {
			importID = 0
			return nil
		} else if err != nil {
			return err
		}
		if (status != "queued" && status != "reading") || importStatus != "parsed" || in.Image == nil {
			importID = 0 // removed, finished or already read: nothing to do
			return nil
		}
		catSQL, catOf := `SELECT name FROM menu_categories WHERE branch_id=$1 AND NOT archived ORDER BY sort, id`, branchID
		if hq != nil {
			// the head office's categories, and its goods' currency
			catSQL, catOf = `SELECT name FROM hq_categories WHERE merchant_id=$1 AND NOT archived ORDER BY sort, id`, *hq
			if in.Currency, err = hqCurrency(ctx, tx, *hq); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, catSQL, catOf)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return err
			}
			in.Categories = append(in.Categories, n)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE menu_import_images SET status='reading', attempts=attempts+1, started_at=now() WHERE id=$1`, imageID)
		return err
	})
	if err != nil || importID == 0 {
		return err
	}
	var res *MenuReadResult
	failed := ""
	if cached {
		var raw []byte
		err := a.DB.QueryRow(ctx, `SELECT result FROM menu_import_images WHERE branch_id=$1 AND sha256=$2 AND status='done'
			AND result IS NOT NULL AND id <> $3 ORDER BY id DESC LIMIT 1`, branchID, sum, imageID).Scan(&raw)
		if err == nil {
			res = &MenuReadResult{}
			if json.Unmarshal(raw, res) != nil {
				res = nil
			}
		}
	}
	if res == nil {
		reader := a.menuReader()
		if reader == nil {
			failed = "off"
		} else {
			cached = false
			// the tokens are put down against the store, the import and who uploaded it
			use := AIUse{Feature: "menu_image_read", BranchID: branchID, ActorKind: "staff", ActorName: uploaderName,
				RefKind: "menu_import", RefID: importID, RefItemID: imageID, Detail: in.Filename}
			if uploadedBy != nil {
				use.ActorID = *uploadedBy
			} else {
				use.ActorKind = "system"
			}
			if uploader == "platform" {
				use.ActorKind = "admin"
			}
			uctx := withAIUse(ctx, use)
			for try := 1; ; try++ {
				rctx, cancel := context.WithTimeout(withAITry(uctx, try), 5*time.Minute)
				res, err = reader.Read(rctx, in)
				cancel()
				if err == nil {
					break
				}
				var re *readError
				if !errors.As(err, &re) {
					re = &readError{Code: "service", Transient: true, Err: err}
				}
				if ctx.Err() != nil {
					return ctx.Err() // the worker is stopping: the job runs again
				}
				if !re.Transient || try >= imageReadTries {
					failed = re.Code
					log.Printf("menu image %d: %v", imageID, err)
					break
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(a.readBackoff(try)):
				}
			}
		}
	}
	checked := false
	var unchecked map[int]bool
	if failed == "" && res.Kind == "price_list" && len(res.Items) > 0 && in.MediaType != "application/pdf" {
		if pc := a.priceChecker(); pc != nil {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			text, cerr := pc.Text(cctx, in.Image)
			cancel()
			if cerr == nil {
				checked, unchecked = true, pricesNotIn(res.Items, text)
			} else {
				log.Printf("menu image %d: price check: %v", imageID, cerr)
			}
		}
	}
	own := ImportOwner{Branch: branchID}
	if hq != nil {
		own.HQ = *hq
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var raw, notesRaw []byte
		err := tx.QueryRow(ctx, `SELECT status, rows, notes FROM menu_imports WHERE id=$1 FOR UPDATE`, importID).Scan(&status, &raw, &notesRaw)
		if err != nil {
			return err
		}
		var imgStatus string
		var w, h int
		err = tx.QueryRow(ctx, `SELECT status, width, height FROM menu_import_images WHERE id=$1 FOR UPDATE`, imageID).Scan(&imgStatus, &w, &h)
		if isNoRows(err) || (err == nil && (imgStatus != "reading" || status != "parsed")) {
			return nil // taken out while it was being read
		} else if err != nil {
			return err
		}
		if failed == "" {
			switch {
			case res.Kind == "unreadable":
				failed = "unreadable"
			case res.Kind == "not_price_list":
				failed = "not_price_list"
			case len(res.Items) == 0:
				failed = "no_items"
			}
		}
		if failed != "" {
			_, err := tx.Exec(ctx, `UPDATE menu_import_images SET status='failed', error=$2, finished_at=now(),
				model=$3, input_tokens=$4, output_tokens=$5 WHERE id=$1`, imageID, failed, modelOf(res), tokensIn(res), tokensOut(res))
			if err != nil {
				return err
			}
			return own.changed(ctx, tx)
		}
		var rows []ImageRow
		if err := json.Unmarshal(raw, &rows); err != nil {
			return err
		}
		var notes ImportNotes
		_ = json.Unmarshal(notesRaw, &notes)
		if len(res.Items) > imageImportMaxPerImage {
			res.Items = res.Items[:imageImportMaxPerImage]
		}
		fresh := rowsFromRead(res, imageID, w, h, unchecked)
		rows = mergeRows(rows, fresh)
		if len(rows) > imageImportMaxRows {
			rows = rows[:imageImportMaxRows]
		}
		for _, n := range res.CategoryNotes {
			if t := firstRunes(strings.TrimSpace(n.Text), 300); t != "" {
				notes.Category = append(notes.Category, ImportNote{ImageID: imageID, Category: firstRunes(strings.TrimSpace(n.Category), 60), Text: t})
			}
		}
		for _, o := range res.Other {
			if t := firstRunes(strings.TrimSpace(o), 300); t != "" && len(notes.Other) < 200 {
				notes.Other = append(notes.Other, ImportNote{ImageID: imageID, Text: t})
			}
		}
		if err := saveImageRows(ctx, tx, own, importID, rows, &notes); err != nil {
			return err
		}
		keep, _ := json.Marshal(res)
		if _, err := tx.Exec(ctx, `UPDATE menu_import_images SET status='done', error='', finished_at=now(), model=$2,
			input_tokens=$3, output_tokens=$4, item_count=$5, result=$6, cached=$7, price_checked=$8 WHERE id=$1`,
			imageID, modelOf(res), tokensIn(res), tokensOut(res), len(res.Items), keep, cached, checked); err != nil {
			return err
		}
		return own.changed(ctx, tx)
	})
}

// changed tells a store's pages that its imports moved; the head office's
// pages ask again on their own.
func (o ImportOwner) changed(ctx context.Context, tx pgx.Tx) error {
	if o.HQ != 0 {
		return nil
	}
	return branchChanged(ctx, tx, o.Branch)
}

func (a *App) readBackoff(try int) time.Duration {
	if a.ReadBackoff > 0 {
		return a.ReadBackoff
	}
	return time.Duration(try*try) * 2 * time.Second
}

func modelOf(r *MenuReadResult) string {
	if r == nil {
		return ""
	}
	return r.Model
}

func tokensIn(r *MenuReadResult) int {
	if r == nil {
		return 0
	}
	return r.InputTokens
}

func tokensOut(r *MenuReadResult) int {
	if r == nil {
		return 0
	}
	return r.OutputTokens
}

// rowsFromRead turns what the model returned into rows. Prices are worked
// out here, from the text as printed, never by the model.
func rowsFromRead(res *MenuReadResult, imageID int64, w, h int, unchecked map[int]bool) []ImageRow {
	out := make([]ImageRow, 0, len(res.Items))
	for i, it := range res.Items {
		r := ImageRow{ImageID: imageID, Images: []int64{imageID},
			Code: firstRunes(normCode(it.Code), 40), Category: firstRunes(strings.TrimSpace(it.Category), 60),
			Name: firstRunes(strings.TrimSpace(it.Name), 200), NameAlt: firstRunes(strings.TrimSpace(it.NameAlt), 200),
			Description: firstRunes(strings.TrimSpace(it.Description), 500), PriceText: firstRunes(strings.TrimSpace(it.PriceText), 40),
			VariantGroup: firstRunes(strings.TrimSpace(it.VariantGroup), 40), Variants: []ImageVariant{}, Unsure: []string{},
			PriceUnchecked: unchecked[i]}
		for _, u := range it.Unsure {
			switch u {
			case "name", "price", "code", "category", "variants":
				r.Unsure = append(r.Unsure, u)
			}
		}
		if len(it.Box) == 4 && w > 0 && h > 0 {
			b := [4]int{it.Box[0], it.Box[1], it.Box[2], it.Box[3]}
			if b[0] >= 0 && b[1] >= 0 && b[2] > b[0] && b[3] > b[1] && b[2] <= w && b[3] <= h {
				r.Box = b
			}
		}
		vs := it.Variants
		if len(vs) > 12 {
			vs = vs[:12]
		}
		switch {
		case len(vs) == 1:
			// One size is just the item's price.
			r.PriceText = firstRunes(strings.TrimSpace(vs[0].PriceText), 40)
		case len(vs) > 1:
			for _, v := range vs {
				iv := ImageVariant{Name: firstRunes(strings.TrimSpace(v.Name), 40), PriceText: firstRunes(strings.TrimSpace(v.PriceText), 40)}
				if p, ok := parseMenuPrice(iv.PriceText); ok {
					iv.Price = &p
				}
				r.Variants = append(r.Variants, iv)
			}
		}
		if len(r.Variants) == 0 {
			if p, ok := parseMenuPrice(r.PriceText); ok {
				r.Price = &p
			}
		}
		out = append(out, r)
	}
	return out
}

// loadCatalogue reads the store's items and category names as they are now:
// the head office's goods for its import, "published" meaning handed down.
func loadCatalogue(ctx context.Context, q Querier, own ImportOwner) ([]catItem, map[string]int64, error) {
	catSQL := `SELECT id, name FROM menu_categories WHERE branch_id=$1 AND NOT archived ORDER BY id DESC`
	itemSQL := `SELECT i.id, i.name, i.name_en, i.code, c.name, i.price, i.published
		FROM menu_items i JOIN menu_categories c ON c.id = i.category_id
		WHERE i.branch_id=$1 AND NOT i.archived ORDER BY i.id`
	if own.HQ != 0 {
		catSQL = `SELECT id, name FROM hq_categories WHERE merchant_id=$1 AND NOT archived ORDER BY id DESC`
		itemSQL = `SELECT i.id, i.name, i.name_en, i.code, c.name, i.price, i.published_at IS NOT NULL
			FROM hq_items i JOIN hq_categories c ON c.id = i.category_id
			WHERE i.merchant_id=$1 AND NOT i.archived ORDER BY i.id`
	}
	cats := map[string]int64{}
	rows, err := q.Query(ctx, catSQL, own.arg())
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, nil, err
		}
		cats[name] = id // the oldest wins when names repeat
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = q.Query(ctx, itemSQL, own.arg())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	items := []catItem{}
	for rows.Next() {
		var it catItem
		if err := rows.Scan(&it.ID, &it.Name, &it.NameEn, &it.Code, &it.Category, &it.Price, &it.Published); err != nil {
			return nil, nil, err
		}
		items = append(items, it)
	}
	return items, cats, rows.Err()
}

func catNames(cats map[string]int64) map[string]bool {
	out := make(map[string]bool, len(cats))
	for n := range cats {
		out[n] = true
	}
	return out
}

// saveImageRows compares the rows with the catalogue as it is now and stores them.
func saveImageRows(ctx context.Context, tx pgx.Tx, own ImportOwner, importID int64, rows []ImageRow, notes *ImportNotes) error {
	items, cats, err := loadCatalogue(ctx, tx, own)
	if err != nil {
		return err
	}
	classifyRows(rows, items, catNames(cats))
	return storeImageRows(ctx, tx, importID, rows, notes)
}

func storeImageRows(ctx context.Context, tx pgx.Tx, importID int64, rows []ImageRow, notes *ImportNotes) error {
	if rows == nil {
		rows = []ImageRow{}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	bad := 0
	for i := range rows {
		if rows[i].Status == "fix" {
			bad++
		}
	}
	if notes == nil {
		_, err = tx.Exec(ctx, `UPDATE menu_imports SET rows=$2, total_rows=$3, valid_rows=$4, error_rows=$5 WHERE id=$1`,
			importID, b, len(rows), len(rows)-bad, bad)
		return err
	}
	if notes.Category == nil {
		notes.Category = []ImportNote{}
	}
	if notes.Other == nil {
		notes.Other = []ImportNote{}
	}
	nb, _ := json.Marshal(notes)
	_, err = tx.Exec(ctx, `UPDATE menu_imports SET rows=$2, total_rows=$3, valid_rows=$4, error_rows=$5, notes=$6 WHERE id=$1`,
		importID, b, len(rows), len(rows)-bad, bad, nb)
	return err
}

// ---- the review page ----

// GetImageImport returns a picture import with its pictures and rows.
func (a *App) GetImageImport(ctx context.Context, own ImportOwner, id int64) (*ImageImport, error) {
	return getImageImport(ctx, a.DB, own, id)
}

func getImageImport(ctx context.Context, q Querier, own ImportOwner, id int64) (*ImageImport, error) {
	m := &ImageImport{Images: []ImportImage{}, Rows: []ImageRow{}}
	var rows, notes, undoRes []byte
	err := q.QueryRow(ctx, `SELECT id, status, created_at, applied_at, undone_at, uploader, created_count, price_count,
			rows, notes, undo_result
		FROM menu_imports WHERE id=$1 AND `+own.match("", 2)+` AND kind='image'`, id, own.arg()).
		Scan(&m.ID, &m.Status, &m.CreatedAt, &m.AppliedAt, &m.UndoneAt, &m.Uploader, &m.CreatedCount, &m.UpdatedCount,
			&rows, &notes, &undoRes)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rows, &m.Rows); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(notes, &m.Notes)
	if m.Notes.Category == nil {
		m.Notes.Category = []ImportNote{}
	}
	if m.Notes.Other == nil {
		m.Notes.Other = []ImportNote{}
	}
	if undoRes != nil {
		m.UndoResult = &UndoResult{}
		_ = json.Unmarshal(undoRes, m.UndoResult)
	}
	m.Plan = planRows(m.Rows)
	m.CanUndo = m.Status == "applied" && m.AppliedAt != nil && time.Since(*m.AppliedAt) < imageImportUndoWindow
	irows, err := q.Query(ctx, `SELECT id, seq, filename, media_type, width, height, status, error, item_count, cached, price_checked
		FROM menu_import_images WHERE import_id=$1 ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	defer irows.Close()
	for irows.Next() {
		var g ImportImage
		if err := irows.Scan(&g.ID, &g.Seq, &g.Filename, &g.MediaType, &g.Width, &g.Height, &g.Status, &g.Error,
			&g.ItemCount, &g.Cached, &g.PriceChecked); err != nil {
			return nil, err
		}
		if g.Status == "queued" || g.Status == "reading" {
			m.Reading++
		}
		m.Images = append(m.Images, g)
	}
	return m, irows.Err()
}

// lockImageImport locks an import under review and returns its rows and
// notes, and the store it is kept with (whose allowance it reads).
func lockImageImport(ctx context.Context, tx pgx.Tx, own ImportOwner, id int64) ([]ImageRow, *ImportNotes, int64, error) {
	var status string
	var raw, notesRaw []byte
	var branchID int64
	err := tx.QueryRow(ctx, `SELECT status, rows, notes, branch_id FROM menu_imports WHERE id=$1 AND `+own.match("", 2)+` AND kind='image' FOR UPDATE`,
		id, own.arg()).Scan(&status, &raw, &notesRaw, &branchID)
	if isNoRows(err) {
		return nil, nil, 0, ErrNotFound
	} else if err != nil {
		return nil, nil, 0, err
	}
	if status != "parsed" {
		return nil, nil, 0, ErrInvalidState("this import is finished (status: " + status + ")")
	}
	var rows []ImageRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, nil, 0, err
	}
	notes := &ImportNotes{}
	_ = json.Unmarshal(notesRaw, notes)
	return rows, notes, branchID, nil
}

// RetryImportImage reads a failed picture again. It counts toward the day's allowance.
func (a *App) RetryImportImage(ctx context.Context, own ImportOwner, importID, imageID int64) error {
	if a.menuReader() == nil {
		return Err(http.StatusServiceUnavailable, "VISION_OFF", "reading pictures is not set up")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, _, branchID, err := lockImageImport(ctx, tx, own, importID)
		if err != nil {
			return err
		}
		if err := lockVision(ctx, tx, branchID); err != nil {
			return err
		}
		var used int
		if err := tx.QueryRow(ctx, visionUsedSQL, branchID).Scan(&used); err != nil {
			return err
		}
		limit, err := a.visionLimitFor(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if used >= limit {
			return ErrD(http.StatusTooManyRequests, "VISION_LIMIT", "today's pictures are used up", map[string]any{"limit": limit})
		}
		tag, err := tx.Exec(ctx, `UPDATE menu_import_images SET status='queued', error='', cached=false
			WHERE id=$1 AND import_id=$2 AND status='failed' AND content IS NOT NULL`, imageID, importID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("this picture cannot be read again")
		}
		if err := enqueue(ctx, tx, "menu_image_read", map[string]int64{"id": imageID}); err != nil {
			return err
		}
		return own.changed(ctx, tx)
	})
}

// RemoveImportImage takes a picture out of an import, with the rows that
// were only on it.
func (a *App) RemoveImportImage(ctx context.Context, own ImportOwner, importID, imageID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		rows, notes, _, err := lockImageImport(ctx, tx, own, importID)
		if err != nil {
			return err
		}
		// what the picture cost stays in the day's count: every time the
		// reader was called for it (none for one answered from an earlier
		// reading, or taken out before it was read)
		var branchID int64
		var readings int
		var added time.Time
		err = tx.QueryRow(ctx, `DELETE FROM menu_import_images WHERE id=$1 AND import_id=$2
			RETURNING branch_id, CASE WHEN cached THEN 0 ELSE attempts END, created_at`, imageID, importID).Scan(&branchID, &readings, &added)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if readings > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO menu_vision_spent (branch_id, readings, spent_at) VALUES ($1,$2,$3)`,
				branchID, readings, added); err != nil {
				return err
			}
		}
		kept := rows[:0]
		for _, r := range rows {
			others := []int64{}
			for _, g := range r.Images {
				if g != imageID {
					others = append(others, g)
				}
			}
			if !r.Manual && len(others) == 0 {
				continue
			}
			if r.ImageID == imageID {
				r.ImageID, r.Box = 0, [4]int{}
				if len(others) > 0 {
					r.ImageID = others[0]
				}
			}
			r.Images = others
			kept = append(kept, r)
		}
		notes.Category = dropNotes(notes.Category, imageID)
		notes.Other = dropNotes(notes.Other, imageID)
		if err := saveImageRows(ctx, tx, own, importID, kept, notes); err != nil {
			return err
		}
		return own.changed(ctx, tx)
	})
}

func dropNotes(list []ImportNote, imageID int64) []ImportNote {
	out := []ImportNote{}
	for _, n := range list {
		if n.ImageID != imageID {
			out = append(out, n)
		}
	}
	return out
}

// RowEdit changes one row; a nil field is left as it is.
type RowEdit struct {
	ID           int            `json:"id"`
	Code         *string        `json:"code"`
	Category     *string        `json:"category"`
	Name         *string        `json:"name"`
	Description  *string        `json:"description"`
	PriceText    *string        `json:"price_text"`
	VariantGroup *string        `json:"variant_group"`
	Variants     *[]ReadVariant `json:"variants"`
	Decision     *string        `json:"decision"`
	SetCode      *bool          `json:"set_code"`
}

// RowsPatch is what the review page saves: edits, rows added by hand, rows
// taken out, and rows with sizes split into one row per size.
type RowsPatch struct {
	Edit   []RowEdit `json:"edit"`
	Add    []RowEdit `json:"add"`
	Remove []int     `json:"remove"`
	Split  []int     `json:"split"`
}

func setPrices(r *ImageRow, text *string, variants *[]ReadVariant) {
	if variants != nil {
		r.Variants = []ImageVariant{}
		vs := *variants
		if len(vs) > 12 {
			vs = vs[:12]
		}
		if len(vs) >= 2 {
			for _, v := range vs {
				iv := ImageVariant{Name: firstRunes(strings.TrimSpace(v.Name), 40), PriceText: firstRunes(strings.TrimSpace(v.PriceText), 40)}
				if p, ok := parseMenuPrice(iv.PriceText); ok {
					iv.Price = &p
				}
				r.Variants = append(r.Variants, iv)
			}
		} else if len(vs) == 1 && text == nil {
			t := vs[0].PriceText
			text = &t
		}
	}
	if text != nil {
		r.PriceText = firstRunes(strings.TrimSpace(*text), 40)
		r.Price = nil
		if p, ok := parseMenuPrice(r.PriceText); ok {
			r.Price = &p
		}
		r.PriceUnchecked = false
	}
}

func applyEdit(r *ImageRow, e RowEdit) {
	if e.Code != nil {
		r.Code = firstRunes(normCode(*e.Code), 40)
	}
	if e.Category != nil {
		r.Category = firstRunes(strings.TrimSpace(*e.Category), 60)
	}
	if e.Name != nil {
		r.Name = firstRunes(strings.TrimSpace(*e.Name), 200)
	}
	if e.Description != nil {
		r.Description = firstRunes(strings.TrimSpace(*e.Description), 500)
	}
	if e.VariantGroup != nil {
		r.VariantGroup = firstRunes(strings.TrimSpace(*e.VariantGroup), 40)
	}
	setPrices(r, e.PriceText, e.Variants)
	if e.Decision != nil {
		switch *e.Decision {
		case "create", "update", "skip":
			r.Decision, r.Chosen = *e.Decision, true
		case "":
			r.Decision, r.Chosen = "", false
		}
	}
	if e.SetCode != nil {
		r.SetCode = *e.SetCode
		if r.SetCode && (e.Decision == nil || *e.Decision == "") {
			r.Decision, r.Chosen = "update", true
		}
	}
}

// SaveImportRows saves what the merchant changed on the review page and
// compares every row with the catalogue again.
func (a *App) SaveImportRows(ctx context.Context, own ImportOwner, id int64, p RowsPatch) (*ImageImport, error) {
	var out *ImageImport
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		rows, _, _, err := lockImageImport(ctx, tx, own, id)
		if err != nil {
			return err
		}
		remove := map[int]bool{}
		for _, rid := range p.Remove {
			remove[rid] = true
		}
		split := map[int]bool{}
		for _, rid := range p.Split {
			split[rid] = true
		}
		edits := map[int]RowEdit{}
		for _, e := range p.Edit {
			edits[e.ID] = e
		}
		next := 1
		for _, r := range rows {
			if r.ID >= next {
				next = r.ID + 1
			}
		}
		kept := make([]ImageRow, 0, len(rows))
		for _, r := range rows {
			if remove[r.ID] {
				continue
			}
			if e, ok := edits[r.ID]; ok {
				applyEdit(&r, e)
			}
			r.Changed = false
			if split[r.ID] && len(r.Variants) >= 2 {
				// One row per size: 珍珠奶茶（中）, 珍珠奶茶（大）. The code stays on the first.
				for i, v := range r.Variants {
					one := r
					one.ID, one.Variants, one.VariantGroup = next, []ImageVariant{}, ""
					next++
					one.Name = r.Name + "（" + v.Name + "）"
					one.NameAlt = ""
					one.PriceText, one.Price = v.PriceText, v.Price
					one.Decision, one.Chosen, one.SetCode = "", false, false
					if i > 0 {
						one.Code = ""
					}
					kept = append(kept, one)
				}
				continue
			}
			kept = append(kept, r)
		}
		for _, e := range p.Add {
			r := ImageRow{ID: next, Manual: true, Images: []int64{}, Variants: []ImageVariant{}, Unsure: []string{}}
			next++
			applyEdit(&r, e)
			kept = append(kept, r)
		}
		if len(kept) > imageImportMaxRows {
			return ErrValidation("too many rows")
		}
		if err := saveImageRows(ctx, tx, own, id, kept, nil); err != nil {
			return err
		}
		out, err = getImageImport(ctx, tx, own, id)
		return err
	})
	return out, err
}

// CancelImageImport gives an import up. Its pictures go at once.
func (a *App) CancelImageImport(ctx context.Context, own ImportOwner, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, _, _, err := lockImageImport(ctx, tx, own, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE menu_imports SET status='cancelled' WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE menu_import_images SET content=NULL,
			status = CASE WHEN status IN ('queued', 'reading') THEN 'failed' ELSE status END WHERE import_id=$1`, id); err != nil {
			return err
		}
		return own.changed(ctx, tx)
	})
}

// ---- writing ----

// importChange is one existing item an import changed, kept so that the
// import can be taken back.
type importChange struct {
	ItemID       int64  `json:"item_id"`
	Name         string `json:"name"`
	OldPrice     int64  `json:"old_price"`
	NewPrice     int64  `json:"new_price"`
	OldCode      string `json:"old_code"`
	NewCode      string `json:"new_code"`
	PriceChanged bool   `json:"price_changed"`
	CodeChanged  bool   `json:"code_changed"`
}

type importUndo struct {
	Items      []int64        `json:"items"`
	Categories []int64        `json:"categories"`
	Changes    []importChange `json:"changes"`
	// Published: the new items were put on sale by the import itself.
	Published bool `json:"published"`
}

// rowFingerprint is what the merchant saw of a row's comparison; when it is
// different at the moment of writing, the catalogue changed in between.
func rowFingerprint(r *ImageRow) string {
	s := r.Status + "|" + strings.Join(r.Reasons, ",")
	if r.Match != nil {
		s += fmt.Sprintf("|%d|%d|%s", r.Match.ItemID, r.Match.Price, r.Match.Code)
	}
	return s
}

// latinName: the second printed name is kept as the English name only when
// it is written in Latin letters.
func latinName(s string) string {
	for _, r := range s {
		if r > 0x24F {
			return ""
		}
	}
	return s
}

// ApplyImageImport writes a reviewed import: new items (drafts unless
// publish), and on matched items only the price and, when asked, the code.
// It is all or nothing. The rows are compared with the catalogue once more
// first; if that changes what the merchant saw, nothing is written and the
// import comes back with those rows marked.
func (a *App) ApplyImageImport(ctx context.Context, own ImportOwner, id int64, publish bool, actor Actor) (*ImageImport, error) {
	moved := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := saleMarkAs(ctx, tx, actor, "image_import"); err != nil {
			return err
		}
		if own.HQ != 0 {
			if err := lockHQ(ctx, tx, own.HQ); err != nil {
				return err
			}
		}
		rows, _, branchID, err := lockImageImport(ctx, tx, own, id)
		if err != nil {
			return err
		}
		var reading int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM menu_import_images WHERE import_id=$1 AND status IN ('queued','reading')`, id).
			Scan(&reading); err != nil {
			return err
		}
		if reading > 0 {
			return Err(http.StatusConflict, "IMPORT_READING", "some pictures are still being read")
		}
		seen := make(map[int]string, len(rows))
		for i := range rows {
			seen[rows[i].ID] = rowFingerprint(&rows[i])
			rows[i].Changed = false
		}
		items, cats, err := loadCatalogue(ctx, tx, own)
		if err != nil {
			return err
		}
		classifyRows(rows, items, catNames(cats))
		for i := range rows {
			if rowFingerprint(&rows[i]) != seen[rows[i].ID] {
				rows[i].Changed, moved = true, true
			}
		}
		if moved {
			return storeImageRows(ctx, tx, id, rows, nil)
		}
		plan := planRows(rows)
		if plan.Blocked > 0 {
			return ErrD(http.StatusUnprocessableEntity, "IMPORT_BLOCKED", "some rows still need a decision", map[string]any{"rows": plan.Blocked})
		}
		if plan.Create+plan.UpdatePrice+plan.UpdateCode == 0 {
			return ErrValidation("there is nothing to import")
		}
		if own.HQ != 0 {
			return applyHQImageRows(ctx, tx, own.HQ, id, rows, cats, actor.ID)
		}
		// the head office's goods change at the head office; a store that
		// sells only those adds none of its own (docs/CHAIN_DESIGN.md §7.3, Q6)
		if plan.Create > 0 {
			if err := storeItemFree(ctx, tx, branchID, 0); err != nil {
				return err
			}
		}
		// only the rows that would change a good: a head office's good
		// matched by a row skipped or made new is no reason to refuse the
		// rest, and all of them are named at once (review 5b80f72 B11-1)
		var matched []int64
		for _, r := range rows {
			if r.Match != nil && r.Decision == "update" {
				matched = append(matched, r.Match.ItemID)
			}
		}
		hqRows, err := tx.Query(ctx, `SELECT name FROM menu_items WHERE id = ANY($1) AND hq_item_id IS NOT NULL ORDER BY name`, matched)
		if err != nil {
			return err
		}
		hqNames, err := pgx.CollectRows(hqRows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(hqNames) > 0 {
			return errHQItem(strings.Join(hqNames, "、"))
		}
		byID := make(map[int64]catItem, len(items))
		for _, it := range items {
			byID[it.ID] = it
		}
		undo := importUndo{Items: []int64{}, Categories: []int64{}, Changes: []importChange{}, Published: publish}
		created, priced := 0, 0
		for i := range rows {
			r := &rows[i]
			base := r.base()
			switch r.Decision {
			case "create":
				catID, ok := cats[r.Category]
				if !ok {
					if err := tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, sort)
						VALUES ($1, $2, (SELECT COALESCE(max(sort), -1) + 1 FROM menu_categories WHERE branch_id=$1))
						RETURNING id`, branchID, r.Category).Scan(&catID); err != nil {
						return err
					}
					cats[r.Category] = catID
					undo.Categories = append(undo.Categories, catID)
				}
				var itemID int64
				if err := tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, description, price,
						published, code, import_id, sort)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9, (SELECT COALESCE(max(sort), -1) + 1 FROM menu_items WHERE category_id=$2))
					RETURNING id`, branchID, catID, r.Name, latinName(r.NameAlt), r.Description, *base, publish, r.Code, id).
					Scan(&itemID); err != nil {
					return err
				}
				if specs := r.specs(); len(specs) > 0 {
					if err := writeGroups(ctx, tx, itemID, specs); err != nil {
						return err
					}
				}
				undo.Items = append(undo.Items, itemID)
				created++
			case "update":
				it := byID[r.Match.ItemID]
				ch := importChange{ItemID: it.ID, Name: it.Name, OldPrice: it.Price, NewPrice: *base, OldCode: it.Code, NewCode: it.Code}
				ch.PriceChanged = ch.OldPrice != ch.NewPrice
				if r.SetCode {
					ch.NewCode, ch.CodeChanged = r.Code, true
				}
				if !ch.PriceChanged && !ch.CodeChanged {
					continue
				}
				tag, err := tx.Exec(ctx, `UPDATE menu_items SET price=$3, code=$4, updated_at=now()
					WHERE id=$1 AND branch_id=$2 AND NOT archived`, it.ID, branchID, ch.NewPrice, ch.NewCode)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return ErrInvalidState("an item of the store changed while importing; please try again")
				}
				undo.Changes = append(undo.Changes, ch)
				if ch.PriceChanged {
					priced++
				}
			}
		}
		// No two items of a store share a code: checked on what was written.
		var dup string
		err = tx.QueryRow(ctx, `SELECT upper(code) FROM menu_items WHERE branch_id=$1 AND NOT archived AND code <> ''
			GROUP BY upper(code) HAVING count(*) > 1 AND bool_or(import_id = $2 OR id = ANY($3)) LIMIT 1`,
			branchID, id, changedIDs(undo.Changes)).Scan(&dup)
		if err == nil {
			return ErrD(http.StatusConflict, "CODE_TAKEN", "two items would share a code", map[string]any{"code": dup})
		} else if !isNoRows(err) {
			return err
		}
		ub, _ := json.Marshal(undo)
		rb, _ := json.Marshal(rows)
		if _, err := tx.Exec(ctx, `UPDATE menu_imports SET status='applied', applied_at=now(), rows=$2, undo=$3,
			created_count=$4, updated_count=$5, price_count=$6 WHERE id=$1`, id, rb, ub, created, len(undo.Changes), priced); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "menu.image_imported", map[string]any{"import_id": id,
			"created": created, "price_changes": undo.Changes, "new_categories": len(undo.Categories), "published": publish}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	m, err := a.GetImageImport(ctx, own, id)
	if err != nil {
		return nil, err
	}
	if moved {
		return m, ErrD(http.StatusConflict, "CATALOG_CHANGED", "the store's items changed; please check the marked rows", m)
	}
	return m, nil
}

func changedIDs(list []importChange) []int64 {
	out := make([]int64, 0, len(list))
	for _, c := range list {
		out = append(out, c.ItemID)
	}
	return out
}

// ---- taking an import back ----

// undoImport works out, and when write is set carries out, taking an import
// back: new items nobody touched go, prices nobody changed again return, and
// everything else is left alone and named.
func undoImport(ctx context.Context, tx pgx.Tx, own ImportOwner, id int64, write bool) (*UndoResult, error) {
	var status string
	var applied *time.Time
	var raw []byte
	var branchID int64
	err := tx.QueryRow(ctx, `SELECT status, applied_at, undo, branch_id FROM menu_imports WHERE id=$1 AND `+own.match("", 2)+` AND kind='image' FOR UPDATE`,
		id, own.arg()).Scan(&status, &applied, &raw, &branchID)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if status != "applied" || applied == nil || raw == nil {
		return nil, ErrInvalidState("this import cannot be taken back (status: " + status + ")")
	}
	if time.Since(*applied) >= imageImportUndoWindow {
		return nil, Err(http.StatusConflict, "UNDO_EXPIRED", "an import can be taken back for 7 days")
	}
	var u importUndo
	if err := json.Unmarshal(raw, &u); err != nil {
		return nil, err
	}
	if own.HQ != 0 {
		return undoHQImport(ctx, tx, own.HQ, *applied, u, write)
	}
	res := &UndoResult{Kept: []string{}}
	gone := []int64{}
	for _, itemID := range u.Items {
		var name string
		var published, archived, edited, sold bool
		err := tx.QueryRow(ctx, `SELECT name, published, archived, updated_at > $2,
				EXISTS (SELECT 1 FROM order_items oi WHERE oi.item_id = i.id)
			FROM menu_items i WHERE id=$1 AND branch_id=$3 FOR UPDATE`, itemID, *applied, branchID).
			Scan(&name, &published, &archived, &edited, &sold)
		if isNoRows(err) || (err == nil && archived) {
			continue // already taken out by hand
		} else if err != nil {
			return nil, err
		}
		// Published at the import is how the merchant asked for it; published
		// since, edited or sold means somebody is using the item.
		if (published && !u.Published) || edited || sold {
			res.KeptItems++
			res.Kept = append(res.Kept, name)
			continue
		}
		res.Removed++
		gone = append(gone, itemID)
		if write {
			if _, err := tx.Exec(ctx, `UPDATE menu_items SET archived=true, archived_at=now(), updated_at=now() WHERE id=$1`, itemID); err != nil {
				return nil, err
			}
		}
	}
	for _, ch := range u.Changes {
		var name, code string
		var price int64
		var archived bool
		err := tx.QueryRow(ctx, `SELECT name, price, code, archived FROM menu_items WHERE id=$1 AND branch_id=$2 FOR UPDATE`,
			ch.ItemID, branchID).Scan(&name, &price, &code, &archived)
		if isNoRows(err) || (err == nil && archived) {
			continue
		} else if err != nil {
			return nil, err
		}
		newPrice, newCode := price, code
		if ch.PriceChanged {
			if price == ch.NewPrice {
				newPrice = ch.OldPrice
				res.PricesRestored++
			} else {
				res.PricesKept++
				res.Kept = append(res.Kept, name)
			}
		}
		if ch.CodeChanged && code == ch.NewCode {
			// The old code returns unless another item took it meanwhile.
			var taken bool
			if ch.OldCode != "" {
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_items WHERE branch_id=$1 AND upper(code)=upper($2)
					AND id<>$3 AND NOT archived)`, branchID, ch.OldCode, ch.ItemID).Scan(&taken); err != nil {
					return nil, err
				}
			}
			if !taken {
				newCode = ch.OldCode
			}
		}
		if write && (newPrice != price || newCode != code) {
			if _, err := tx.Exec(ctx, `UPDATE menu_items SET price=$2, code=$3, updated_at=now() WHERE id=$1`,
				ch.ItemID, newPrice, newCode); err != nil {
				return nil, err
			}
		}
	}
	for _, catID := range u.Categories {
		var left int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE category_id=$1 AND NOT archived AND NOT (id = ANY($2))`,
			catID, gone).Scan(&left); err != nil {
			return nil, err
		}
		if left == 0 {
			res.CategoriesRemove++
			if write {
				if _, err := tx.Exec(ctx, `UPDATE menu_categories SET archived=true WHERE id=$1 AND branch_id=$2`, catID, branchID); err != nil {
					return nil, err
				}
			}
		}
	}
	return res, nil
}

// UndoImagePreview says what taking the import back would do, without doing it.
func (a *App) UndoImagePreview(ctx context.Context, own ImportOwner, id int64) (*UndoResult, error) {
	var res *UndoResult
	err := a.inTx(ctx, func(tx pgx.Tx) (err error) {
		res, err = undoImport(ctx, tx, own, id, false)
		return err
	})
	return res, err
}

// UndoImageImport takes an applied import back. Orders are never touched:
// they carry their own prices.
func (a *App) UndoImageImport(ctx context.Context, own ImportOwner, id int64, actor Actor) (*ImageImport, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := saleMarkAs(ctx, tx, actor, "image_import"); err != nil {
			return err
		}
		if own.HQ != 0 {
			if err := lockHQ(ctx, tx, own.HQ); err != nil {
				return err
			}
		}
		res, err := undoImport(ctx, tx, own, id, true)
		if err != nil {
			return err
		}
		rb, _ := json.Marshal(res)
		var by *int64
		if actor.ID != 0 && actor.Type == "staff" {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE menu_imports SET status='undone', undone_at=now(), undone_by=$2, undo_result=$3 WHERE id=$1`,
			id, by, rb); err != nil {
			return err
		}
		if own.HQ != 0 {
			return hqLog(ctx, tx, own.HQ, actor.ID, "items.image_import_undone", map[string]any{"import_id": id, "result": res})
		}
		if err := audit(ctx, tx, own.Branch, 0, actor, "menu.image_import_undone", map[string]any{"import_id": id, "result": res}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, own.Branch)
	})
	if err != nil {
		return nil, err
	}
	return a.GetImageImport(ctx, own, id)
}

// ---- the history both kinds of import share ----

// ImportRecord is one line of the import history.
type ImportRecord struct {
	ID           int64      `json:"id"`
	Kind         string     `json:"kind"` // excel, image
	Filename     string     `json:"filename"`
	Images       int        `json:"images"`
	Status       string     `json:"status"`
	Error        string     `json:"error"`
	TotalRows    int        `json:"total_rows"`
	ValidRows    int        `json:"valid_rows"`
	CreatedCount int        `json:"created_count"`
	UpdatedCount int        `json:"updated_count"`
	PriceCount   int        `json:"price_count"`
	Uploader     string     `json:"uploader"`
	CreatedAt    time.Time  `json:"created_at"`
	AppliedAt    *time.Time `json:"applied_at"`
	CanUndo      bool       `json:"can_undo"`
	Reading      int        `json:"reading"`
	Failed       int        `json:"failed"`
}

// ImportHistory lists the store's recent imports of both kinds. A picture
// import nothing was uploaded to is left out.
func (a *App) ImportHistory(ctx context.Context, own ImportOwner) ([]ImportRecord, error) {
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.kind, m.filename, m.status, m.error, m.total_rows, m.valid_rows, m.created_count,
			m.updated_count, m.price_count,
			CASE WHEN m.uploader <> '' THEN m.uploader ELSE COALESCE((SELECT display_name FROM users WHERE id = m.uploaded_by), '') END,
			m.created_at, m.applied_at, g.n, g.reading, g.failed
		FROM menu_imports m, LATERAL (SELECT count(*) AS n, count(*) FILTER (WHERE status IN ('queued','reading')) AS reading,
			count(*) FILTER (WHERE status = 'failed') AS failed FROM menu_import_images WHERE import_id = m.id) g
		WHERE `+own.match("m", 1)+` AND (m.kind = 'excel' OR g.n > 0 OR m.status IN ('applied', 'undone'))
		ORDER BY m.id DESC LIMIT 50`, own.arg())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ImportRecord{}
	for rows.Next() {
		var r ImportRecord
		if err := rows.Scan(&r.ID, &r.Kind, &r.Filename, &r.Status, &r.Error, &r.TotalRows, &r.ValidRows, &r.CreatedCount,
			&r.UpdatedCount, &r.PriceCount, &r.Uploader, &r.CreatedAt, &r.AppliedAt, &r.Images, &r.Reading, &r.Failed); err != nil {
			return nil, err
		}
		r.CanUndo = r.Kind == "image" && r.Status == "applied" && r.AppliedAt != nil && time.Since(*r.AppliedAt) < imageImportUndoWindow
		out = append(out, r)
	}
	return out, rows.Err()
}

// imageImportCleanup: pictures go 30 days after their import ended, and an
// import nobody confirmed for 30 days is given up.
var imageImportCleanup = []string{
	`UPDATE menu_imports SET status='cancelled' WHERE kind='image' AND status='parsed' AND created_at < now() - interval '30 days'`,
	`UPDATE menu_import_images g SET content=NULL FROM menu_imports m WHERE m.id = g.import_id AND g.content IS NOT NULL
		AND ((m.status IN ('applied', 'undone') AND COALESCE(m.undone_at, m.applied_at) < now() - interval '30 days')
			OR m.status = 'cancelled')`,
	// a picture a stopped worker left half read is queued again by its job; one whose job is gone is failed
	`UPDATE menu_import_images SET status='failed', error='service' WHERE status IN ('queued', 'reading')
		AND created_at < now() - interval '1 day'`,
}
