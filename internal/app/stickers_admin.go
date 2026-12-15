package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/storage"
	"github.com/jackc/pgx/v5"
)

// The platform's page of stickers and GIFs (docs/STICKER_DESIGN.md §9):
// uploading and checking files, editing them, packs and categories,
// synonyms, the numbers and the words searched in vain. Every change is
// written in the audit log and makes the panels read their data again.

const (
	stickerNameMax    = 30
	stickerTagsMax    = 20
	stickerTagMax     = 20
	stickerEmojisMax  = 10
	stickerBulkMax    = 500
	stickerAdminPage  = 60
	stickerReasonMax  = 300
	stickerFiltersMax = 8
)

// AdminSticker is a sticker as the platform's page shows it.
type AdminSticker struct {
	ID           int64              `json:"id"`
	Kind         string             `json:"kind"`
	Name         string             `json:"name"`
	Meaning      string             `json:"meaning"`
	Status       string             `json:"status"`
	State        string             `json:"state"` // draft, on, scheduled, ended, off, deleted
	Builtin      bool               `json:"builtin,omitempty"`
	PackID       *int64             `json:"pack_id"`
	Cats         []int64            `json:"cats"`
	Tags         []string           `json:"tags"`
	Emojis       []string           `json:"emojis"`
	Langs        []string           `json:"langs"`
	CustomerSend string             `json:"customer_send"`
	StoreSend    string             `json:"store_send"`
	Hot          string             `json:"hot"`
	ShowFrom     *time.Time         `json:"show_from"`
	ShowTo       *time.Time         `json:"show_to"`
	StillMS      int                `json:"still_ms"`
	W            int                `json:"w"`
	H            int                `json:"h"`
	MS           int                `json:"ms"`
	Frames       int                `json:"frames"`
	OrigName     string             `json:"orig_name"`
	OrigMime     string             `json:"orig_mime"`
	OrigSize     int                `json:"orig_size"`
	Sent7        int                `json:"sent_7"`
	Sent7Cust    int                `json:"sent_7_customer"`
	Sent7Store   int                `json:"sent_7_store"`
	SentAll      int                `json:"sent_all"`
	CreatedAt    time.Time          `json:"created_at"`
	DeleteReason string             `json:"delete_reason,omitempty"`
	URL          string             `json:"url,omitempty"`
	Panel        string             `json:"panel,omitempty"`
	Still        string             `json:"still,omitempty"`
	GIF          string             `json:"gif,omitempty"`
	Files        []AdminStickerFile `json:"files,omitempty"`
}

// AdminStickerFile is one of the files made of an upload.
type AdminStickerFile struct {
	Role string `json:"role"`
	Mime string `json:"mime"`
	Size int    `json:"size"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

const adminStickerCols = `s.id, s.kind, s.name, s.meaning, s.status,
	CASE WHEN s.status <> 'on' THEN s.status WHEN s.show_from > now() THEN 'scheduled' WHEN s.show_to <= now() THEN 'ended' ELSE 'on' END,
	s.builtin IS NOT NULL, s.pack_id,
	COALESCE((SELECT array_agg(i.category_id ORDER BY i.category_id) FROM sticker_category_items i WHERE i.sticker_id = s.id), '{}'),
	s.tags, s.emojis, s.langs, s.customer_send, s.store_send, s.hot, s.show_from, s.show_to, s.still_ms,
	s.width, s.height, s.duration_ms, s.frames, s.orig_name, s.orig_mime, s.orig_size,
	COALESCE(d7.c, 0)::int, COALESCE(d7.st, 0)::int, COALESCE(da.n, 0)::int, s.created_at, s.delete_reason`

const adminStickerFrom = ` FROM stickers s
	LEFT JOIN (SELECT sticker_id, sum(n) FILTER (WHERE side = 'customer') AS c, sum(n) FILTER (WHERE side <> 'customer') AS st
		FROM sticker_daily WHERE day > (now() AT TIME ZONE 'UTC')::date - 7 GROUP BY sticker_id) d7 ON d7.sticker_id = s.id
	LEFT JOIN (SELECT sticker_id, sum(n) AS n FROM sticker_daily GROUP BY sticker_id) da ON da.sticker_id = s.id `

func scanAdminSticker(row pgx.Row, extra ...any) (*AdminSticker, error) {
	var s AdminSticker
	dest := []any{&s.ID, &s.Kind, &s.Name, &s.Meaning, &s.Status, &s.State, &s.Builtin, &s.PackID, &s.Cats, &s.Tags, &s.Emojis, &s.Langs,
		&s.CustomerSend, &s.StoreSend, &s.Hot, &s.ShowFrom, &s.ShowTo, &s.StillMS, &s.W, &s.H, &s.MS, &s.Frames, &s.OrigName, &s.OrigMime,
		&s.OrigSize, &s.Sent7Cust, &s.Sent7Store, &s.SentAll, &s.CreatedAt, &s.DeleteReason}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	s.Sent7 = s.Sent7Cust + s.Sent7Store
	return &s, nil
}

// fillAdminStickers puts the addresses of their files on stickers.
func (a *App) fillAdminStickers(ctx context.Context, list []*AdminSticker, files bool) error {
	ids := make([]int64, len(list))
	for i, s := range list {
		ids[i] = s.ID
	}
	urls, err := a.stickerFileURLs(ctx, a.DB, ids)
	if err != nil {
		return err
	}
	for _, s := range list {
		u := urls[s.ID]
		s.URL, s.Panel, s.Still, s.GIF = u["send"], u["panel"], u["still"], u["gif"]
		if s.Panel == "" {
			s.Panel = s.URL
		}
	}
	if !files || len(list) == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT sticker_id, role, mime, size, width, height FROM sticker_files WHERE sticker_id = ANY($1)
		ORDER BY array_position(ARRAY['send','panel','still','gif'], role)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[int64]*AdminSticker{}
	for _, s := range list {
		byID[s.ID] = s
	}
	for rows.Next() {
		var id int64
		var f AdminStickerFile
		if err := rows.Scan(&id, &f.Role, &f.Mime, &f.Size, &f.W, &f.H); err != nil {
			return err
		}
		if s := byID[id]; s != nil {
			s.Files = append(s.Files, f)
		}
	}
	return rows.Err()
}

// StickerAdminFilter narrows the platform's list. Status: all (not
// deleted), draft, on, scheduled, ended, off, deleted. Sort: hot (7 days),
// new, total, order (the order of a pack or category).
type StickerAdminFilter struct {
	Kind     string
	Q        string
	Status   string
	PackID   int64
	CatID    int64
	Customer string // yes, no: customers may send it
	Store    string // member, all
	Sort     string
	Page     int
	// All: every one, without their files' addresses (the sheet)
	All bool
	TZ  string // the sheet's times, the admin's zone; UTC when not given
}

// AdminStickerPage is a page of the platform's list.
type AdminStickerPage struct {
	Items []*AdminSticker `json:"items"`
	Total int             `json:"total"`
	Page  int             `json:"page"`
	Size  int             `json:"size"`
}

// AdminStickers answers the platform's list of stickers or GIFs.
func (a *App) AdminStickers(ctx context.Context, f StickerAdminFilter) (*AdminStickerPage, error) {
	if f.Kind != "static" && f.Kind != "gif" {
		return nil, ErrValidation("kind must be static or gif")
	}
	page := max(f.Page, 1)
	q := stickerNorm(f.Q)
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	order := `COALESCE(d7.c, 0) + COALESCE(d7.st, 0) DESC, s.id DESC`
	switch f.Sort {
	case "new":
		order = `s.created_at DESC, s.id DESC`
	case "total":
		order = `COALESCE(da.n, 0) DESC, s.id DESC`
	case "order":
		order = `s.sort, s.id`
		if f.CatID != 0 {
			order = `(SELECT i.sort FROM sticker_category_items i WHERE i.sticker_id = s.id AND i.category_id = $5), s.id DESC`
		}
	}
	size := stickerAdminPage
	if f.All {
		page, size = 1, stickerSheetMaxExport
	}
	// "顾客可发送" as customerMay has it: a default GIF goes by the setting
	// for GIFs, a default static one by its pack (review 5b80f72 B20-4)
	rows, err := a.DB.Query(ctx, `SELECT `+adminStickerCols+`, count(*) OVER ()`+adminStickerFrom+`
		WHERE s.kind = $1
			AND CASE $2
				WHEN 'all' THEN s.status <> 'deleted'
				WHEN 'draft' THEN s.status = 'draft'
				WHEN 'off' THEN s.status = 'off'
				WHEN 'deleted' THEN s.status = 'deleted'
				WHEN 'on' THEN `+stickerLive+`
				WHEN 'scheduled' THEN s.status = 'on' AND s.show_from > now()
				WHEN 'ended' THEN s.status = 'on' AND s.show_to <= now()
				ELSE s.status <> 'deleted' END
			AND ($3 = '' OR EXISTS (SELECT 1 FROM sticker_terms t WHERE t.sticker_id = s.id AND t.term LIKE '%' || $3 || '%')
				OR s.name ILIKE '%' || $3 || '%' OR s.id::text = $3)
			AND ($4 = 0 OR s.pack_id = $4)
			AND ($5 = 0 OR EXISTS (SELECT 1 FROM sticker_category_items i WHERE i.sticker_id = s.id AND i.category_id = $5))
			AND ($6 = '' OR ($6 = 'yes') = (s.customer_send = 'yes' OR (s.customer_send = 'default' AND CASE WHEN s.kind = 'gif'
				THEN COALESCE((SELECT g.customer_gif FROM sticker_settings g WHERE g.id = 1), true)
				ELSE COALESCE((SELECT p.customer_ok FROM sticker_packs p WHERE p.id = s.pack_id), true) END)))
			AND ($7 = '' OR ($7 = 'member') = (s.store_send = 'member' OR (s.store_send = 'default' AND s.kind = 'gif')))
		ORDER BY `+order+` LIMIT $8 OFFSET $9`,
		f.Kind, f.Status, like, f.PackID, f.CatID, f.Customer, f.Store, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	out := &AdminStickerPage{Items: []*AdminSticker{}, Page: page, Size: size}
	for rows.Next() {
		var total int
		s, err := scanAdminSticker(rows, &total)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out.Total = total
		out.Items = append(out.Items, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if f.All {
		return out, nil
	}
	return out, a.fillAdminStickers(ctx, out.Items, false)
}

// AdminStickerByID answers one sticker with its files.
func (a *App) AdminStickerByID(ctx context.Context, id int64) (*AdminSticker, error) {
	s, err := scanAdminSticker(a.DB.QueryRow(ctx, `SELECT `+adminStickerCols+adminStickerFrom+`WHERE s.id = $1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s, a.fillAdminStickers(ctx, []*AdminSticker{s}, true)
}

// ---- uploading (§9.2) ----

// StickerUpload is what is said with an uploaded file.
type StickerUpload struct {
	Kind     string
	FileName string
	Name     string
	Meaning  string
	Tags     []string
	PackID   int64
	CatIDs   []int64
	// Status: draft, or on when it passed the checks
	Status string
}

// StickerRef names another sticker.
type StickerRef struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Panel string `json:"panel,omitempty"`
	// Like: how alike the two look, 0 to 100
	Like    int  `json:"like,omitempty"`
	Deleted bool `json:"deleted,omitempty"`
}

// StickerUploaded is how an upload went: added, or why not.
type StickerUploaded struct {
	OK       bool               `json:"ok"`
	Sticker  *AdminSticker      `json:"sticker,omitempty"`
	Problems []string           `json:"problems"`
	Dup      *StickerRef        `json:"dup,omitempty"`
	Like     []StickerRef       `json:"like"`
	Mime     string             `json:"mime,omitempty"`
	W        int                `json:"w"`
	H        int                `json:"h"`
	MS       int                `json:"ms"`
	Frames   int                `json:"frames"`
	Size     int                `json:"size"`
	Files    []AdminStickerFile `json:"files"`
}

func cleanStickerWords(in []string, max, each int) ([]string, error) {
	out := []string{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" || slices.Contains(out, t) {
			continue
		}
		if utf8.RuneCountInString(t) > each {
			return nil, ErrValidation(fmt.Sprintf("a word is %d characters at most", each))
		}
		out = append(out, t)
	}
	if len(out) > max {
		return nil, ErrValidation(fmt.Sprintf("%d at most", max))
	}
	return out, nil
}

func checkStickerName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrValidation("the name is required")
	}
	if utf8.RuneCountInString(name) > stickerNameMax {
		return "", ErrValidation("the name is 30 characters at most")
	}
	return name, nil
}

// stickerNameOfFile is a file's name without its extension.
func stickerNameOfFile(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		name = name[:i]
	}
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	r := []rune(name)
	if len(r) > stickerNameMax {
		r = r[:stickerNameMax]
	}
	return strings.TrimSpace(string(r))
}

// AdminUploadSticker checks an uploaded file, makes its files and adds the
// sticker. A file that is the same as one there is not added; one that
// looks like another is, and the other is named.
func (a *App) AdminUploadSticker(ctx context.Context, actor AdminActor, in StickerUpload, body []byte) (*StickerUploaded, error) {
	if in.Kind != "static" && in.Kind != "gif" {
		return nil, ErrValidation("kind must be static or gif")
	}
	if in.Status != "on" {
		in.Status = "draft"
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = stickerNameOfFile(in.FileName)
	}
	name, err := checkStickerName(in.Name)
	if err != nil {
		return nil, err
	}
	meaning := strings.TrimSpace(in.Meaning)
	if utf8.RuneCountInString(meaning) > stickerNameMax {
		return nil, ErrValidation("the meaning is 30 characters at most")
	}
	tags, err := cleanStickerWords(in.Tags, stickerTagsMax, stickerTagMax)
	if err != nil {
		return nil, err
	}
	if in.Kind == "static" {
		if in.PackID == 0 {
			if err := a.DB.QueryRow(ctx, `SELECT id FROM sticker_packs ORDER BY builtin IS NULL, sort, id LIMIT 1`).Scan(&in.PackID); err != nil && !isNoRows(err) {
				return nil, err
			}
		}
		if in.PackID == 0 {
			return nil, ErrValidation("add a pack first")
		}
		in.CatIDs = nil
	} else {
		in.PackID = 0
	}
	m, err := a.makeStickerMedia(ctx, in.Kind, body, 0)
	if err != nil {
		return nil, err
	}
	out := &StickerUploaded{Problems: m.Problems, Like: []StickerRef{}, Mime: m.Mime, W: m.W, H: m.H, MS: m.MS, Frames: m.Frames,
		Size: len(body), Files: []AdminStickerFile{}}
	if out.Problems == nil {
		out.Problems = []string{}
	}
	for _, f := range m.Files {
		out.Files = append(out.Files, AdminStickerFile{f.Role, f.Mime, len(f.Data), f.W, f.H})
	}
	// the same file: never twice; one taken away for its rights: never again
	var dup StickerRef
	var status string
	err = a.DB.QueryRow(ctx, `SELECT id, name, status FROM stickers WHERE sha256 = $1 ORDER BY status = 'deleted', id LIMIT 1`, m.SHA).
		Scan(&dup.ID, &dup.Name, &status)
	if err == nil {
		dup.Deleted = status == "deleted"
		out.Dup = &dup
		if dup.Deleted {
			out.Problems = append(out.Problems, "这个文件被永久删除过（"+dup.Name+"），不能再加 / This file was deleted for good")
		} else {
			out.Problems = append(out.Problems, "已经有了：“"+dup.Name+"” / Already added as "+dup.Name)
		}
	} else if !isNoRows(err) {
		return nil, err
	}
	if len(out.Problems) > 0 {
		return out, nil
	}
	if out.Like, err = a.stickersLike(ctx, in.Kind, m.PHash, 0); err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if in.PackID != 0 {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sticker_packs WHERE id = $1)`, in.PackID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrNotFound
			}
		}
		var pack *int64
		if in.PackID != 0 {
			pack = &in.PackID
		}
		err := tx.QueryRow(ctx, `INSERT INTO stickers (kind, pack_id, name, meaning, tags, status, sort, width, height, duration_ms, frames,
				orig_name, orig_mime, orig_size, sha256, phash, created_by)
			VALUES ($1,$2,$3,$4,$5,$6, COALESCE((SELECT max(sort) + 1 FROM stickers WHERE pack_id = $2), 0),
				$7,$8,$9,$10,$11,$12,$13,$14,$15,NULLIF($16,0)) RETURNING id`,
			in.Kind, pack, name, meaning, tags, in.Status, m.W, m.H, m.MS, m.Frames, stickerNameOfFile(in.FileName), m.Mime, len(body),
			m.SHA, int64(m.PHash), actor.ID).Scan(&id)
		if isUnique(err, "stickers_sha") {
			return Err(http.StatusConflict, "STICKER_DUP", "this file was added at the same time")
		}
		if err != nil {
			return err
		}
		if err := a.keepStickerFiles(ctx, tx, id, m.Files, body, m.Mime, UploadActor{Type: "admin", ID: actor.ID}); err != nil {
			return err
		}
		if err := setStickerCats(ctx, tx, id, in.CatIDs); err != nil {
			return err
		}
		if err := rebuildStickerTerms(ctx, tx, id); err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		if err := a.queueStickerTranslations(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker.add", "sticker", id, map[string]any{"kind": in.Kind, "name": name, "file": in.FileName,
			"size": len(body), "status": in.Status})
	})
	if err != nil {
		return nil, err
	}
	out.OK = true
	if out.Sticker, err = a.AdminStickerByID(ctx, id); err != nil {
		return nil, err
	}
	return out, nil
}

// stickersLike are the stickers of a kind that look like a picture.
func (a *App) stickersLike(ctx context.Context, kind string, phash uint64, not int64) ([]StickerRef, error) {
	out := []StickerRef{}
	if phash == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT id, name, phash FROM stickers WHERE kind = $1 AND phash <> 0 AND status <> 'deleted' AND id <> $2`, kind, not)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r StickerRef
		var h int64
		if err := rows.Scan(&r.ID, &r.Name, &h); err != nil {
			rows.Close()
			return nil, err
		}
		if l := likeness(phash, uint64(h)); l >= 100-stickerLikeBits*100/64 {
			r.Like = l
			out = append(out, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(x, y StickerRef) int { return y.Like - x.Like })
	if len(out) > 3 {
		out = out[:3]
	}
	ids := make([]int64, len(out))
	for i, r := range out {
		ids[i] = r.ID
	}
	urls, err := a.stickerFileURLs(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		u := urls[out[i].ID]
		out[i].Panel = u["panel"]
		if out[i].Panel == "" {
			out[i].Panel = u["send"]
		}
	}
	return out, nil
}

func setStickerCats(ctx context.Context, tx pgx.Tx, id int64, cats []int64) error {
	cats = uniqIDs(cats)
	if _, err := tx.Exec(ctx, `DELETE FROM sticker_category_items WHERE sticker_id = $1 AND NOT (category_id = ANY($2))`, id, cats); err != nil {
		return err
	}
	if len(cats) == 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO sticker_category_items (category_id, sticker_id)
		SELECT c.id, $1 FROM sticker_categories c WHERE c.id = ANY($2) ON CONFLICT DO NOTHING`, id, cats)
	if err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM sticker_categories WHERE id = ANY($1)`, cats).Scan(&n); err != nil {
		return err
	}
	if n != len(cats) {
		return ErrValidation("unknown category")
	}
	_ = tag
	return nil
}

// DiscardSticker takes back a sticker just added that was never sent: it
// is gone as if it had not been uploaded.
func (a *App) AdminDiscardSticker(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `DELETE FROM stickers s WHERE s.id = $1 AND s.builtin IS NULL AND s.status <> 'deleted' AND NOT s.sent_ever
			AND NOT EXISTS (SELECT 1 FROM sticker_daily d WHERE d.sticker_id = s.id) RETURNING name`, id).Scan(&name)
		if isNoRows(err) {
			return ErrInvalidState("only a sticker never sent can be taken back; take it off the shelf instead")
		}
		if err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker.discard", "sticker", id, map[string]any{"name": name})
	})
}

// ---- editing (§9.3) ----

// StickerWindow is when a sticker, a pack or a category shows; nil ends: always.
type StickerWindow struct {
	From *time.Time `json:"from"`
	To   *time.Time `json:"to"`
}

func (w *StickerWindow) check() error {
	if w != nil && w.From != nil && w.To != nil && !w.To.After(*w.From) {
		return ErrValidation("the end must be after the start")
	}
	return nil
}

// StickerEdit changes a sticker; what is left out stays.
type StickerEdit struct {
	Name         *string        `json:"name"`
	Meaning      *string        `json:"meaning"`
	Tags         *[]string      `json:"tags"`
	Emojis       *[]string      `json:"emojis"`
	Langs        *[]string      `json:"langs"`
	PackID       *int64         `json:"pack_id"`
	Cats         *[]int64       `json:"cats"`
	CustomerSend *string        `json:"customer_send"`
	StoreSend    *string        `json:"store_send"`
	Hot          *string        `json:"hot"`
	Status       *string        `json:"status"`
	Show         *StickerWindow `json:"show"`
	StillMS      *int           `json:"still_ms"`
	Sort         *int           `json:"sort"`
}

// AdminEditSticker changes a sticker. A new frame for the still is taken
// from the file that was uploaded.
func (a *App) AdminEditSticker(ctx context.Context, actor AdminActor, id int64, in StickerEdit) (*AdminSticker, error) {
	cur, err := a.AdminStickerByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur.Status == "deleted" {
		return nil, ErrInvalidState("this sticker was deleted for good")
	}
	if in.Name != nil {
		n, err := checkStickerName(*in.Name)
		if err != nil {
			return nil, err
		}
		in.Name = &n
	}
	if in.Meaning != nil {
		m := strings.TrimSpace(*in.Meaning)
		if utf8.RuneCountInString(m) > stickerNameMax {
			return nil, ErrValidation("the meaning is 30 characters at most")
		}
		in.Meaning = &m
	}
	if in.Tags != nil {
		t, err := cleanStickerWords(*in.Tags, stickerTagsMax, stickerTagMax)
		if err != nil {
			return nil, err
		}
		in.Tags = &t
	}
	if in.Emojis != nil {
		e, err := cleanStickerWords(*in.Emojis, stickerEmojisMax, 8)
		if err != nil {
			return nil, err
		}
		in.Emojis = &e
	}
	if in.Langs != nil {
		l := []string{}
		for _, x := range *in.Langs {
			if !IsLang(x) {
				return nil, ErrValidation("unknown language " + x)
			}
			if !slices.Contains(l, x) {
				l = append(l, x)
			}
		}
		in.Langs = &l
	}
	if in.CustomerSend != nil && !slices.Contains([]string{"default", "yes", "no"}, *in.CustomerSend) {
		return nil, ErrValidation("customer_send is default, yes or no")
	}
	if in.StoreSend != nil && !slices.Contains([]string{"default", "member", "all"}, *in.StoreSend) {
		return nil, ErrValidation("store_send is default, member or all")
	}
	if in.Hot != nil && !slices.Contains([]string{"", "pin", "out"}, *in.Hot) {
		return nil, ErrValidation("hot is '', pin or out")
	}
	if in.Status != nil && !slices.Contains([]string{"draft", "on", "off"}, *in.Status) {
		return nil, ErrValidation("status is draft, on or off")
	}
	if err := in.Show.check(); err != nil {
		return nil, err
	}
	if in.PackID != nil && cur.Kind != "static" {
		return nil, ErrValidation("a GIF is in categories, not a pack")
	}
	if in.Cats != nil && cur.Kind != "gif" {
		return nil, ErrValidation("a sticker is in a pack, not categories")
	}
	// a new still: made before the transaction, it takes a while
	var still *stickerMedia
	if in.StillMS != nil && cur.Kind == "gif" && *in.StillMS != cur.StillMS {
		ms := min(max(*in.StillMS, 0), max(cur.MS-1, 0))
		in.StillMS = &ms
		orig, err := a.stickerOriginal(ctx, id)
		if err != nil {
			return nil, err
		}
		if still, err = a.makeStickerMedia(ctx, "gif", orig, ms); err != nil {
			return nil, err
		}
		if len(still.Problems) > 0 {
			return nil, ErrValidation(strings.Join(still.Problems, "; "))
		}
	} else {
		in.StillMS = nil
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		set := func(col string, v any) error {
			_, err := tx.Exec(ctx, `UPDATE stickers SET `+col+` = $2, updated_at = now() WHERE id = $1`, id, v)
			return err
		}
		changes := map[string]any{}
		for col, v := range map[string]any{"name": in.Name, "meaning": in.Meaning, "tags": in.Tags, "emojis": in.Emojis, "langs": in.Langs,
			"pack_id": in.PackID, "customer_send": in.CustomerSend, "store_send": in.StoreSend, "hot": in.Hot, "status": in.Status, "sort": in.Sort} {
			switch p := v.(type) {
			case *string:
				if p == nil {
					continue
				}
				v = *p
			case *[]string:
				if p == nil {
					continue
				}
				v = *p
			case *int64:
				if p == nil {
					continue
				}
				v = *p
			case *int:
				if p == nil {
					continue
				}
				v = *p
			}
			if err := set(col, v); err != nil {
				if col == "pack_id" {
					return ErrValidation("unknown pack")
				}
				return err
			}
			changes[col] = v
		}
		if in.Show != nil {
			if _, err := tx.Exec(ctx, `UPDATE stickers SET show_from = $2, show_to = $3, updated_at = now() WHERE id = $1`,
				id, in.Show.From, in.Show.To); err != nil {
				return err
			}
			changes["show"] = in.Show
		}
		if in.Cats != nil {
			if err := setStickerCats(ctx, tx, id, *in.Cats); err != nil {
				return err
			}
			changes["cats"] = *in.Cats
		}
		if still != nil {
			var files []stickerFile
			for _, f := range still.Files {
				if f.Role == "still" {
					files = append(files, f)
				}
			}
			if err := a.keepStickerFiles(ctx, tx, id, files, nil, "", UploadActor{Type: "admin", ID: actor.ID}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stickers SET still_ms = $2, phash = $3, updated_at = now() WHERE id = $1`,
				id, *in.StillMS, int64(still.PHash)); err != nil {
				return err
			}
			changes["still_ms"] = *in.StillMS
		}
		if len(changes) == 0 {
			return nil
		}
		if err := rebuildStickerTerms(ctx, tx, id); err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		if in.Name != nil || in.Meaning != nil {
			if err := a.queueStickerTranslations(ctx, tx); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "sticker.edit", "sticker", id, changes)
	})
	if err != nil {
		return nil, err
	}
	return a.AdminStickerByID(ctx, id)
}

// stickerOriginal reads the file that was uploaded for a sticker.
func (a *App) stickerOriginal(ctx context.Context, id int64) ([]byte, error) {
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT data, object FROM sticker_originals WHERE sticker_id = $1`, id).Scan(&data, &object)
	if isNoRows(err) {
		return nil, ErrInvalidState("the uploaded file of this sticker is not kept")
	}
	if err != nil {
		return nil, err
	}
	if object == nil || data != nil {
		return data, nil
	}
	store := a.objects()
	if store == nil {
		return nil, ErrNotFound
	}
	var bucket, key string
	if err := a.DB.QueryRow(ctx, `SELECT bucket, key FROM uploads WHERE token = $1 AND state = 'ready'`, *object).Scan(&bucket, &key); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	b, err := store.Get(ctx, storage.Bucket(bucket), key, StickerGIFMaxBytes+1, "")
	return b, wrap("read the uploaded file", err)
}

// StickerBulk is one change to many stickers (§9.1): on, off, add_cat,
// remove_cat, add_tags, remove_tags, who, pack, hot.
type StickerBulk struct {
	IDs          []int64  `json:"ids"`
	Action       string   `json:"action"`
	CatID        int64    `json:"cat_id"`
	PackID       int64    `json:"pack_id"`
	Tags         []string `json:"tags"`
	CustomerSend string   `json:"customer_send"`
	StoreSend    string   `json:"store_send"`
	Hot          string   `json:"hot"`
}

// AdminBulkStickers changes many stickers at once; it answers how many.
func (a *App) AdminBulkStickers(ctx context.Context, actor AdminActor, in StickerBulk) (int, error) {
	ids := uniqIDs(in.IDs)
	if len(ids) == 0 || len(ids) > stickerBulkMax {
		return 0, ErrValidation("choose 1 to 500")
	}
	tags, err := cleanStickerWords(in.Tags, stickerTagsMax, stickerTagMax)
	if err != nil {
		return 0, err
	}
	var sql string
	args := []any{ids}
	switch in.Action {
	case "on", "off":
		sql, args = `UPDATE stickers SET status = $2, updated_at = now() WHERE id = ANY($1) AND status <> 'deleted'`, append(args, in.Action)
	case "add_cat":
		sql, args = `INSERT INTO sticker_category_items (category_id, sticker_id) SELECT c.id, s.id FROM stickers s, sticker_categories c
			WHERE s.id = ANY($1) AND s.kind = 'gif' AND s.status <> 'deleted' AND c.id = $2 ON CONFLICT DO NOTHING`, append(args, in.CatID)
	case "remove_cat":
		sql, args = `DELETE FROM sticker_category_items WHERE sticker_id = ANY($1) AND category_id = $2`, append(args, in.CatID)
	case "add_tags":
		if len(tags) == 0 {
			return 0, ErrValidation("write the tags")
		}
		// The same limit as editing one (stickerTagsMax): a sticker that
		// would pass it is left as it is, so it can still be edited after.
		sql, args = `UPDATE stickers SET tags = tags || ARRAY(SELECT t FROM unnest($2::text[]) t WHERE NOT t = ANY(tags)), updated_at = now()
			WHERE id = ANY($1) AND status <> 'deleted'
			AND cardinality(tags) + (SELECT count(*) FROM unnest($2::text[]) t WHERE NOT t = ANY(tags)) <= $3`, append(args, tags, stickerTagsMax)
	case "remove_tags":
		sql, args = `UPDATE stickers SET tags = COALESCE((SELECT array_agg(t) FROM unnest(tags) t WHERE NOT (t = ANY($2))), '{}'), updated_at = now()
			WHERE id = ANY($1) AND status <> 'deleted'`, append(args, tags)
	case "who":
		if !slices.Contains([]string{"default", "yes", "no"}, in.CustomerSend) || !slices.Contains([]string{"default", "member", "all"}, in.StoreSend) {
			return 0, ErrValidation("who may send it")
		}
		sql, args = `UPDATE stickers SET customer_send = $2, store_send = $3, updated_at = now() WHERE id = ANY($1) AND status <> 'deleted'`,
			append(args, in.CustomerSend, in.StoreSend)
	case "pack":
		sql, args = `UPDATE stickers SET pack_id = (SELECT id FROM sticker_packs WHERE id = $2), updated_at = now()
			WHERE id = ANY($1) AND kind = 'static' AND status <> 'deleted' AND EXISTS (SELECT 1 FROM sticker_packs WHERE id = $2)`, append(args, in.PackID)
	case "hot":
		if !slices.Contains([]string{"", "pin", "out"}, in.Hot) {
			return 0, ErrValidation("hot is '', pin or out")
		}
		sql, args = `UPDATE stickers SET hot = $2, updated_at = now() WHERE id = ANY($1) AND status <> 'deleted'`, append(args, in.Hot)
	default:
		return 0, ErrValidation("unknown action")
	}
	var n int
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		if in.Action == "add_tags" || in.Action == "remove_tags" || in.Action == "add_cat" || in.Action == "remove_cat" {
			for _, id := range ids {
				if err := rebuildStickerTerms(ctx, tx, id); err != nil && !isNoRows(err) {
					return err
				}
			}
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker.bulk", "sticker", 0, in)
	})
	return n, err
}

// AdminDeleteSticker takes a sticker away for good (a complaint about its
// rights, §9.3): its files go (the clean-up empties the bin after 7 days),
// old messages say it is no longer there.
func (a *App) AdminDeleteSticker(ctx context.Context, actor AdminActor, id int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ErrValidation("write the reason")
	}
	if utf8.RuneCountInString(reason) > stickerReasonMax {
		return ErrValidation("the reason is 300 characters at most")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `UPDATE stickers SET status = 'deleted', delete_reason = $2, deleted_at = now(), hot = '', updated_at = now()
			WHERE id = $1 AND status <> 'deleted' RETURNING name`, id, reason).Scan(&name)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM sticker_files WHERE sticker_id = $1`, `DELETE FROM sticker_originals WHERE sticker_id = $1`,
			`DELETE FROM sticker_terms WHERE sticker_id = $1`, `DELETE FROM sticker_category_items WHERE sticker_id = $1`,
			`DELETE FROM sticker_uses WHERE sticker_id = $1`, `DELETE FROM sticker_favs WHERE sticker_id = $1`,
			`UPDATE sticker_packs SET icon_id = NULL WHERE icon_id = $1`, `UPDATE sticker_categories SET cover_id = NULL WHERE cover_id = $1`,
			`DELETE FROM content_translations WHERE branch_id IS NULL AND entity = 'sticker' AND entity_id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, id); err != nil {
				return err
			}
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker.delete", "sticker", id, map[string]any{"name": name, "reason": reason})
	})
}

// ---- packs and categories (§9.4) ----

// AdminStickerPack is a pack of static stickers.
type AdminStickerPack struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Builtin    bool       `json:"builtin,omitempty"`
	IconID     *int64     `json:"icon_id"`
	Icon       string     `json:"icon,omitempty"`
	Sort       int        `json:"sort"`
	Status     string     `json:"status"`
	ShowFrom   *time.Time `json:"show_from"`
	ShowTo     *time.Time `json:"show_to"`
	CustomerOK bool       `json:"customer_ok"`
	Count      int        `json:"count"`
}

// AdminStickerCat is a category of GIFs.
type AdminStickerCat struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	CoverID  *int64     `json:"cover_id"`
	Cover    string     `json:"cover,omitempty"`
	Sort     int        `json:"sort"`
	Status   string     `json:"status"`
	ShowFrom *time.Time `json:"show_from"`
	ShowTo   *time.Time `json:"show_to"`
	Filters  []string   `json:"filters"`
	// Tags: the commonest tags of its GIFs, the filters when none are written
	Tags  []string `json:"tags"`
	Count int      `json:"count"`
}

// AdminStickerGroups answers the packs and the categories.
func (a *App) AdminStickerGroups(ctx context.Context) ([]AdminStickerPack, []AdminStickerCat, error) {
	packs := []AdminStickerPack{}
	rows, err := a.DB.Query(ctx, `SELECT p.id, p.name, p.builtin IS NOT NULL, p.icon_id, p.sort, p.status, p.show_from, p.show_to, p.customer_ok,
			(SELECT count(*) FROM stickers s WHERE s.pack_id = p.id AND s.status <> 'deleted'),
			COALESCE(p.icon_id, (SELECT s.id FROM stickers s WHERE s.pack_id = p.id AND s.status <> 'deleted' ORDER BY s.sort, s.id LIMIT 1), 0)
		FROM sticker_packs p ORDER BY p.sort, p.id`)
	if err != nil {
		return nil, nil, err
	}
	var icons []int64
	for rows.Next() {
		var p AdminStickerPack
		var icon int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Builtin, &p.IconID, &p.Sort, &p.Status, &p.ShowFrom, &p.ShowTo, &p.CustomerOK, &p.Count, &icon); err != nil {
			rows.Close()
			return nil, nil, err
		}
		icons = append(icons, icon)
		packs = append(packs, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	cats := []AdminStickerCat{}
	rows, err = a.DB.Query(ctx, `SELECT c.id, c.name, c.cover_id, c.sort, c.status, c.show_from, c.show_to, c.filters,
			(SELECT count(*) FROM sticker_category_items i JOIN stickers s ON s.id = i.sticker_id WHERE i.category_id = c.id AND s.status <> 'deleted'),
			COALESCE(c.cover_id, (SELECT i.sticker_id FROM sticker_category_items i JOIN stickers s ON s.id = i.sticker_id
				LEFT JOIN sticker_daily d ON d.sticker_id = i.sticker_id AND d.day > (now() AT TIME ZONE 'UTC')::date - 7
				WHERE i.category_id = c.id AND s.status <> 'deleted' GROUP BY i.sticker_id ORDER BY COALESCE(sum(d.n), 0) DESC, i.sticker_id DESC LIMIT 1), 0),
			COALESCE((SELECT array_agg(t ORDER BY n DESC, t) FROM (SELECT t, count(*) AS n FROM sticker_category_items i JOIN stickers s ON s.id = i.sticker_id,
				unnest(s.tags) t WHERE i.category_id = c.id AND s.status <> 'deleted' GROUP BY t ORDER BY n DESC, t LIMIT 5) x), '{}')
		FROM sticker_categories c ORDER BY c.sort, c.id`)
	if err != nil {
		return nil, nil, err
	}
	var covers []int64
	for rows.Next() {
		var c AdminStickerCat
		var cover int64
		if err := rows.Scan(&c.ID, &c.Name, &c.CoverID, &c.Sort, &c.Status, &c.ShowFrom, &c.ShowTo, &c.Filters, &c.Count, &cover, &c.Tags); err != nil {
			rows.Close()
			return nil, nil, err
		}
		covers = append(covers, cover)
		cats = append(cats, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	urls, err := a.stickerFileURLs(ctx, a.DB, uniqIDs(append(append([]int64{}, icons...), covers...)))
	if err != nil {
		return nil, nil, err
	}
	pick := func(id int64) string {
		if u := urls[id]; u != nil {
			if u["still"] != "" {
				return u["still"]
			}
			if u["panel"] != "" {
				return u["panel"]
			}
			return u["send"]
		}
		return ""
	}
	for i := range packs {
		packs[i].Icon = pick(icons[i])
	}
	for i := range cats {
		cats[i].Cover = pick(covers[i])
	}
	return packs, cats, nil
}

// StickerGroupInput is a pack or a category as the platform saves it.
type StickerGroupInput struct {
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Show       *StickerWindow `json:"show"`
	IconID     *int64         `json:"icon_id"` // a pack
	CustomerOK *bool          `json:"customer_ok"`
	CoverID    *int64         `json:"cover_id"` // a category
	Filters    []string       `json:"filters"`
}

func (in *StickerGroupInput) check() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 20 {
		return ErrValidation("the name is required (20 characters at most)")
	}
	// not given: on for a new one, as it was for one changed (review 5b80f72 B20-15)
	if in.Status != "" && in.Status != "on" && in.Status != "off" {
		return ErrValidation("status is on or off")
	}
	if in.Show == nil {
		in.Show = &StickerWindow{}
	}
	return in.Show.check()
}

// AdminSaveStickerPack adds (id 0) or changes a pack.
func (a *App) AdminSaveStickerPack(ctx context.Context, actor AdminActor, id int64, in StickerGroupInput) (int64, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	// customer_ok not given: yes for a new pack, as it was for one changed
	// (review 5b80f72 B20-15)
	ok := in.CustomerOK
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.IconID != nil && *in.IconID != 0 {
			var fits bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stickers WHERE id = $1 AND kind = 'static' AND status <> 'deleted'
				AND ($2 = 0 OR pack_id = $2))`,
				*in.IconID, id).Scan(&fits); err != nil {
				return err
			}
			if !fits {
				return ErrValidation("the icon is one of the pack's stickers")
			}
		} else {
			in.IconID = nil
		}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO sticker_packs (name, status, show_from, show_to, icon_id, customer_ok, sort)
				VALUES ($1, COALESCE(NULLIF($2, ''), 'on'), $3, $4, $5, COALESCE($6::boolean, true), COALESCE((SELECT max(sort) + 1 FROM sticker_packs), 0)) RETURNING id`,
				in.Name, in.Status, in.Show.From, in.Show.To, in.IconID, ok).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE sticker_packs SET name = $2, status = COALESCE(NULLIF($3, ''), status), show_from = $4, show_to = $5, icon_id = $6,
				customer_ok = COALESCE($7::boolean, customer_ok), updated_at = now() WHERE id = $1 RETURNING id`,
				id, in.Name, in.Status, in.Show.From, in.Show.To, in.IconID, ok).Scan(&id)
		}
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		if err := a.queueStickerTranslations(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker_pack.save", "sticker_pack", id, in)
	})
	return id, err
}

// AdminDeleteStickerPack deletes an empty pack; the one the system ships stays.
func (a *App) AdminDeleteStickerPack(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var builtin bool
		var n int
		err := tx.QueryRow(ctx, `SELECT builtin IS NOT NULL, (SELECT count(*) FROM stickers WHERE pack_id = $1 AND status <> 'deleted')
			FROM sticker_packs WHERE id = $1 FOR UPDATE`, id).Scan(&builtin, &n)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if builtin {
			return ErrInvalidState("the pack the system ships can be switched off, not deleted")
		}
		if n > 0 {
			return ErrInvalidState("move its stickers to another pack first")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sticker_packs WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM content_translations WHERE branch_id IS NULL AND entity = 'sticker_pack' AND entity_id = $1`, id); err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker_pack.delete", "sticker_pack", id, nil)
	})
}

// AdminSaveStickerCat adds (id 0) or changes a category.
func (a *App) AdminSaveStickerCat(ctx context.Context, actor AdminActor, id int64, in StickerGroupInput) (int64, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	filters, err := cleanStickerWords(in.Filters, stickerFiltersMax, stickerTagMax)
	if err != nil {
		return 0, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if in.CoverID != nil && *in.CoverID != 0 {
			var fits bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stickers WHERE id = $1 AND kind = 'gif' AND status <> 'deleted')`, *in.CoverID).Scan(&fits); err != nil {
				return err
			}
			if !fits {
				return ErrValidation("the cover is a GIF")
			}
		} else {
			in.CoverID = nil
		}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO sticker_categories (name, status, show_from, show_to, cover_id, filters, sort)
				VALUES ($1, COALESCE(NULLIF($2, ''), 'on'), $3, $4, $5, $6, COALESCE((SELECT max(sort) + 1 FROM sticker_categories), 0)) RETURNING id`,
				in.Name, in.Status, in.Show.From, in.Show.To, in.CoverID, filters).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE sticker_categories SET name = $2, status = COALESCE(NULLIF($3, ''), status), show_from = $4, show_to = $5,
				cover_id = $6, filters = $7, updated_at = now() WHERE id = $1 RETURNING id`,
				id, in.Name, in.Status, in.Show.From, in.Show.To, in.CoverID, filters).Scan(&id)
		}
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// a GIF is also found by the name of its categories
		rows, err := tx.Query(ctx, `SELECT sticker_id FROM sticker_category_items WHERE category_id = $1`, id)
		if err != nil {
			return err
		}
		ids, err := scanIDs(rows)
		if err != nil {
			return err
		}
		for _, sid := range ids {
			if err := rebuildStickerTerms(ctx, tx, sid); err != nil {
				return err
			}
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		if err := a.queueStickerTranslations(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker_cat.save", "sticker_cat", id, in)
	})
	return id, err
}

// AdminDeleteStickerCat deletes a category; its GIFs stay.
func (a *App) AdminDeleteStickerCat(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT sticker_id FROM sticker_category_items WHERE category_id = $1`, id)
		if err != nil {
			return err
		}
		ids, err := scanIDs(rows)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM sticker_categories WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM content_translations WHERE branch_id IS NULL AND entity = 'sticker_cat' AND entity_id = $1`, id); err != nil {
			return err
		}
		for _, sid := range ids {
			if err := rebuildStickerTerms(ctx, tx, sid); err != nil {
				return err
			}
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker_cat.delete", "sticker_cat", id, nil)
	})
}

// AdminSortStickerGroups puts packs ("pack"), categories ("cat") or the
// stickers of a pack ("pack:<id>") in the order given.
func (a *App) AdminSortStickerGroups(ctx context.Context, actor AdminActor, what string, ids []int64) error {
	ids = uniqIDs(ids)
	if len(ids) == 0 || len(ids) > 1000 {
		return ErrValidation("nothing to sort")
	}
	var sql string
	args := []any{ids}
	switch {
	case what == "pack":
		sql = `UPDATE sticker_packs p SET sort = x.n FROM unnest($1::bigint[]) WITH ORDINALITY AS x(id, n) WHERE p.id = x.id`
	case what == "cat":
		sql = `UPDATE sticker_categories c SET sort = x.n FROM unnest($1::bigint[]) WITH ORDINALITY AS x(id, n) WHERE c.id = x.id`
	case strings.HasPrefix(what, "pack:"):
		pack, err := strconv.ParseInt(strings.TrimPrefix(what, "pack:"), 10, 64)
		if err != nil {
			return ErrValidation("which pack")
		}
		sql, args = `UPDATE stickers s SET sort = x.n FROM unnest($1::bigint[]) WITH ORDINALITY AS x(id, n) WHERE s.id = x.id AND s.pack_id = $2`, append(args, pack)
	case strings.HasPrefix(what, "cat:"):
		cat, err := strconv.ParseInt(strings.TrimPrefix(what, "cat:"), 10, 64)
		if err != nil {
			return ErrValidation("which category")
		}
		sql, args = `UPDATE sticker_category_items i SET sort = x.n FROM unnest($1::bigint[]) WITH ORDINALITY AS x(id, n)
			WHERE i.sticker_id = x.id AND i.category_id = $2`, append(args, cat)
	default:
		return ErrValidation("what to sort")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker.sort", "sticker", 0, map[string]any{"what": what, "ids": ids})
	})
}

// ---- synonyms ----

// StickerSynonyms is a group of words searched together.
type StickerSynonyms struct {
	ID    int64    `json:"id"`
	Words []string `json:"words"`
}

// AdminStickerSynonyms lists the groups.
func (a *App) AdminStickerSynonyms(ctx context.Context) ([]StickerSynonyms, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, words FROM sticker_synonyms ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StickerSynonyms{}
	for rows.Next() {
		var s StickerSynonyms
		if err := rows.Scan(&s.ID, &s.Words); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// AdminSaveStickerSynonyms adds (id 0) or changes a group; fewer than two
// words deletes it.
func (a *App) AdminSaveStickerSynonyms(ctx context.Context, actor AdminActor, id int64, words []string) (int64, error) {
	clean, err := cleanStickerWords(words, 20, stickerTagMax)
	if err != nil {
		return 0, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		switch {
		case len(clean) < 2 && id == 0:
			return ErrValidation("a group is two words at least")
		case len(clean) < 2:
			if _, err := tx.Exec(ctx, `DELETE FROM sticker_synonyms WHERE id = $1`, id); err != nil {
				return err
			}
		case id == 0:
			if err := tx.QueryRow(ctx, `INSERT INTO sticker_synonyms (words, updated_by) VALUES ($1, NULLIF($2, 0)) RETURNING id`, clean, actor.ID).Scan(&id); err != nil {
				return err
			}
		default:
			tag, err := tx.Exec(ctx, `UPDATE sticker_synonyms SET words = $2, updated_by = NULLIF($3, 0), updated_at = now() WHERE id = $1`, id, clean, actor.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker_synonyms.save", "sticker_synonyms", id, clean)
	})
	return id, err
}

// ---- numbers and words (§9.5) ----

// StickerStats is the page of numbers.
type StickerStats struct {
	Sent7Static  int           `json:"sent_7_static"`
	Sent7GIF     int           `json:"sent_7_gif"`
	Customers7   int           `json:"customers_7"`
	Stores7      int           `json:"stores_7"`
	MemberStores int           `json:"member_stores"`
	MembersGIF7  int           `json:"members_gif_7"`
	Searches7    int           `json:"searches_7"`
	Picked7      int           `json:"picked_7"`
	Empty7       int           `json:"empty_7"`
	New7         int           `json:"new_7"`
	TopCustomer  []StickerTop  `json:"top_customer"`
	TopStore     []StickerTop  `json:"top_store"`
	Missing      []StickerWord `json:"missing"`
	Common       []StickerWord `json:"common"`
	CustomerGIF  bool          `json:"customer_gif"`
	// AISuggest is the switch of Q18; AIReady says a model can read pictures
	// (the model of "图片识别导入" in the key settings).
	AISuggest bool `json:"ai_suggest"`
	AIReady   bool `json:"ai_ready"`
}

// StickerTop is a sticker of the most sent.
type StickerTop struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Panel string `json:"panel"`
	N     int    `json:"n"`
}

// StickerWord is a word searched in 7 days.
type StickerWord struct {
	Term     string `json:"term"`
	Searches int    `json:"searches"`
	Empty    int    `json:"empty"`
	Picked   int    `json:"picked"`
	Noted    bool   `json:"noted"`
	// Found: what a search of it finds now
	Found int `json:"found"`
}

// AdminStickerStats answers the numbers of 7 days. Counts only: never who
// sent what to whom, nor who searched what.
func (a *App) AdminStickerStats(ctx context.Context) (*StickerStats, error) {
	out := &StickerStats{TopCustomer: []StickerTop{}, TopStore: []StickerTop{}, Missing: []StickerWord{}, Common: []StickerWord{}}
	if err := a.DB.QueryRow(ctx, `SELECT
			COALESCE((SELECT sum(d.n) FROM sticker_daily d JOIN stickers s ON s.id = d.sticker_id WHERE d.day > (now() AT TIME ZONE 'UTC')::date - 7 AND s.kind = 'static'), 0)::int,
			COALESCE((SELECT sum(d.n) FROM sticker_daily d JOIN stickers s ON s.id = d.sticker_id WHERE d.day > (now() AT TIME ZONE 'UTC')::date - 7 AND s.kind = 'gif'), 0)::int,
			(SELECT count(DISTINCT customer_id) FROM sticker_uses WHERE customer_id IS NOT NULL AND last_at > now() - interval '7 days')::int,
			(SELECT count(DISTINCT branch_id) FROM sticker_uses WHERE branch_id IS NOT NULL AND last_at > now() - interval '7 days')::int,
			(SELECT count(DISTINCT branch_id) FROM branch_memberships WHERE starts_at <= now() AND ends_at > now()
				AND (stopped_at IS NULL OR stopped_at > now()))::int,
			(SELECT count(DISTINCT u.branch_id) FROM sticker_uses u JOIN stickers s ON s.id = u.sticker_id
				WHERE u.branch_id IS NOT NULL AND s.kind = 'gif' AND u.last_at > now() - interval '7 days')::int,
			COALESCE((SELECT sum(searches) FROM sticker_search_daily WHERE day > current_date - 7), 0)::int,
			COALESCE((SELECT sum(picked) FROM sticker_search_daily WHERE day > current_date - 7), 0)::int,
			COALESCE((SELECT sum(empty) FROM sticker_search_daily WHERE day > current_date - 7), 0)::int,
			(SELECT count(*) FROM stickers s WHERE s.created_at > now() - interval '7 days' AND `+stickerLive+`)::int`).
		Scan(&out.Sent7Static, &out.Sent7GIF, &out.Customers7, &out.Stores7, &out.MemberStores, &out.MembersGIF7,
			&out.Searches7, &out.Picked7, &out.Empty7, &out.New7); err != nil {
		return nil, err
	}
	set, err := readStickerSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out.CustomerGIF, out.AISuggest, out.AIReady = set.CustomerGIF, set.AISuggest, a.stickerReader() != nil
	top := func(sides []string) ([]StickerTop, error) {
		rows, err := a.DB.Query(ctx, `SELECT s.id, s.kind, s.name, sum(d.n)::int FROM sticker_daily d JOIN stickers s ON s.id = d.sticker_id
			WHERE d.day > (now() AT TIME ZONE 'UTC')::date - 7 AND d.side = ANY($1) AND s.status <> 'deleted' GROUP BY s.id ORDER BY 4 DESC, s.id LIMIT 20`, sides)
		if err != nil {
			return nil, err
		}
		list := []StickerTop{}
		var ids []int64
		for rows.Next() {
			var t StickerTop
			if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.N); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, t.ID)
			list = append(list, t)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		urls, err := a.stickerFileURLs(ctx, a.DB, ids)
		if err != nil {
			return nil, err
		}
		for i := range list {
			u := urls[list[i].ID]
			if list[i].Panel = u["panel"]; list[i].Panel == "" {
				list[i].Panel = u["send"]
			}
		}
		return list, nil
	}
	if out.TopCustomer, err = top([]string{"customer"}); err != nil {
		return nil, err
	}
	if out.TopStore, err = top([]string{"store", "platform"}); err != nil {
		return nil, err
	}
	words := func(where, order string) ([]StickerWord, error) {
		rows, err := a.DB.Query(ctx, `SELECT term, sum(searches)::int, sum(empty)::int, sum(picked)::int, bool_or(noted)
			FROM sticker_search_daily WHERE day > current_date - 7 GROUP BY term `+where+` ORDER BY `+order+`, term LIMIT 30`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		list := []StickerWord{}
		for rows.Next() {
			var w StickerWord
			if err := rows.Scan(&w.Term, &w.Searches, &w.Empty, &w.Picked, &w.Noted); err != nil {
				return nil, err
			}
			list = append(list, w)
		}
		return list, rows.Err()
	}
	if out.Missing, err = words(`HAVING sum(empty) > 0`, `sum(empty) DESC`); err != nil {
		return nil, err
	}
	if out.Common, err = words(`HAVING sum(searches) > 0`, `sum(searches) DESC`); err != nil {
		return nil, err
	}
	// what each word finds now: a word given a sticker since is no longer missing
	side := StickerSide{Kind: "platform"}
	for i := range out.Missing {
		hits, _, err := a.findStickers(ctx, side, out.Missing[i].Term, false)
		if err != nil {
			return nil, err
		}
		out.Missing[i].Found = len(hits)
	}
	return out, nil
}

// AdminNoteStickerWord marks a word searched in vain "noted, a sticker is to
// be found for it", or takes the mark away.
func (a *App) AdminNoteStickerWord(ctx context.Context, actor AdminActor, term string, noted bool) error {
	term = stickerNorm(term)
	if term == "" {
		return ErrValidation("which word")
	}
	if _, err := a.DB.Exec(ctx, `UPDATE sticker_search_daily SET noted = $2 WHERE term = $1`, term, noted); err != nil {
		return err
	}
	return adminAudit(ctx, a.DB, actor, "sticker_word.note", "sticker_word", 0, map[string]any{"term": term, "noted": noted})
}

// AdminSetStickerSettings changes whether customers may send GIFs (Q2).
// StickerSettingsInput changes the platform's sticker settings; what is
// left out stays.
type StickerSettingsInput struct {
	CustomerGIF *bool `json:"customer_gif"`
	AISuggest   *bool `json:"ai_suggest"`
}

func (a *App) AdminSetStickerSettings(ctx context.Context, actor AdminActor, in StickerSettingsInput) error {
	if in.CustomerGIF == nil && in.AISuggest == nil {
		return ErrValidation("nothing to change")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE sticker_settings SET customer_gif = COALESCE($1, customer_gif), ai_suggest = COALESCE($2, ai_suggest),
				updated_by = NULLIF($3, 0), updated_at = now() WHERE id = 1`, in.CustomerGIF, in.AISuggest, actor.ID); err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		what := map[string]any{}
		if in.CustomerGIF != nil {
			what["customer_gif"] = *in.CustomerGIF
		}
		if in.AISuggest != nil {
			what["ai_suggest"] = *in.AISuggest
		}
		return adminAudit(ctx, tx, actor, "sticker.settings", "sticker_settings", 1, what)
	})
}

// ---- translations (§9.3 "多语言") ----

// StickerTranslations are a sticker's, a pack's or a category's names in
// the other languages.
type StickerTranslations struct {
	Fields       []transField  `json:"fields"`
	Translations []Translation `json:"translations"`
	Provider     string        `json:"provider"`
}

var stickerEntities = map[string]string{"sticker": "stickers", "sticker_pack": "sticker_packs", "sticker_cat": "sticker_categories"}

func stickerTransFields(ctx context.Context, q Querier, entity string, id int64) ([]transField, error) {
	table, ok := stickerEntities[entity]
	if !ok {
		return nil, ErrNotFound
	}
	var name, meaning string
	cols := `name, ''`
	if entity == "sticker" {
		cols = `name, meaning`
	}
	if err := q.QueryRow(ctx, `SELECT `+cols+` FROM `+table+` WHERE id = $1`, id).Scan(&name, &meaning); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	out := []transField{{Entity: entity, ID: id, Field: "name", Text: name}}
	if strings.TrimSpace(meaning) != "" && strings.TrimSpace(meaning) != strings.TrimSpace(name) {
		out = append(out, transField{Entity: entity, ID: id, Field: "meaning", Text: meaning})
	}
	return out, nil
}

// AdminStickerTranslations answers the names of one in every language.
func (a *App) AdminStickerTranslations(ctx context.Context, entity string, id int64) (*StickerTranslations, error) {
	fields, err := stickerTransFields(ctx, a.DB, entity, id)
	if err != nil {
		return nil, err
	}
	out := &StickerTranslations{Fields: fields, Translations: []Translation{}}
	if tr := a.translator(); tr != nil {
		out.Provider = tr.Name()
	}
	rows, err := a.DB.Query(ctx, `SELECT entity, entity_id, field, lang, text, status, provider, updated_at
		FROM content_translations WHERE branch_id IS NULL AND entity = $1 AND entity_id = $2 ORDER BY field, lang`, entity, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Translation
		if err := rows.Scan(&t.Entity, &t.EntityID, &t.Field, &t.Lang, &t.Text, &t.Status, &t.Provider, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out.Translations = append(out.Translations, t)
	}
	return out, rows.Err()
}

// AdminSaveStickerTranslations keeps the platform's own translations; ""
// hands one back to the service.
func (a *App) AdminSaveStickerTranslations(ctx context.Context, actor AdminActor, entity string, id int64, edits []TranslationEdit) error {
	if len(edits) > 100 {
		return ErrValidation("too many translations at once")
	}
	fields, err := stickerTransFields(ctx, a.DB, entity, id)
	if err != nil {
		return err
	}
	by := &actor.ID
	if actor.ID == 0 {
		by = nil
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		for _, in := range edits {
			in.Text = strings.TrimSpace(in.Text)
			if !IsLang(in.Lang) || in.Lang == platformLang {
				return ErrValidation("unknown language")
			}
			if utf8.RuneCountInString(in.Text) > 60 {
				return ErrValidation("a translation is 60 characters at most")
			}
			var f *transField
			for i := range fields {
				if fields[i].Field == in.Field {
					f = &fields[i]
				}
			}
			if f == nil {
				return ErrNotFound
			}
			if in.Text == "" {
				if _, err := tx.Exec(ctx, `DELETE FROM content_translations WHERE branch_id IS NULL AND entity = $1 AND entity_id = $2 AND field = $3 AND lang = $4`,
					f.Entity, f.ID, f.Field, in.Lang); err != nil {
					return err
				}
				continue
			}
			if err := upsertTranslation(ctx, tx, nil, *f, in.Lang, in.Text, "human", "", "", by); err != nil {
				return err
			}
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		if err := queueTranslatePlatform(ctx, tx); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "sticker.translations", entity, id, edits)
	})
	if err != nil {
		return err
	}
	if entity == "sticker" {
		return a.syncStickerTrTerms(ctx)
	}
	return nil
}
