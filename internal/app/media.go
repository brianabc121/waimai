package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Promotional media: the pictures, GIFs and short videos that play at the top
// of the customer's store page. A store without any shows nothing there.

const (
	MediaMaxPerStore = 8
	MediaImageMax    = 2 << 20
	MediaGIFMax      = 8 << 20
	MediaVideoMax    = 20 << 20
)

// Crop is the part of the picture to show, in fractions of its width and height.
type Crop struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

func (c Crop) valid() bool {
	const eps = 1e-3
	return c.X >= 0 && c.Y >= 0 && c.W >= 0.02 && c.H >= 0.02 && c.X+c.W <= 1+eps && c.Y+c.H <= 1+eps
}

// Media is one promotional picture, GIF or video.
type Media struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"` // image, gif or video
	URL       string `json:"url"`
	PosterURL string `json:"poster_url"` // empty when there is none
	Title     string `json:"title"`
	// TitleTr is the title in the customer's language, when it differs.
	TitleTr   string  `json:"title_tr,omitempty"`
	Crop      Crop    `json:"crop"`
	TrimStart float64 `json:"trim_start"`
	TrimEnd   float64 `json:"trim_end"`
	// The rest is for the merchant only.
	Active    bool      `json:"active"`
	Size      int       `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// MediaInput is what the merchant sets on a medium besides the file itself.
type MediaInput struct {
	Title     *string  `json:"title"`
	Crop      *Crop    `json:"crop"`
	TrimStart *float64 `json:"trim_start"`
	TrimEnd   *float64 `json:"trim_end"`
	Active    *bool    `json:"active"`
}

func (in *MediaInput) check() error {
	if in.Title != nil {
		*in.Title = strings.TrimSpace(*in.Title)
		if utf8.RuneCountInString(*in.Title) > 40 {
			return ErrValidation("the title is at most 40 characters")
		}
	}
	if in.Crop != nil && !in.Crop.valid() {
		return ErrValidation("the crop does not fit in the picture")
	}
	s, e := 0.0, 0.0
	if in.TrimStart != nil {
		s = *in.TrimStart
	}
	if in.TrimEnd != nil {
		e = *in.TrimEnd
	}
	if s < 0 || e < 0 || s > 3600 || e > 3600 || (in.TrimStart != nil && in.TrimEnd != nil && !trimFits(s, e)) {
		return ErrValidation("the part of the video to play is not valid")
	}
	return nil
}

var errTrim = ErrValidation("the part of the video to play is not valid")

// trimFits: the part of a video that plays ends at least half a second
// after it starts; an end of 0 is the end of the video. Checked on what is
// kept, a field left out taking its saved value (review 5b80f72 B29-10).
func trimFits(start, end float64) bool {
	return end == 0 || end-start >= 0.5
}

// sniffMedia tells what a file is from its first bytes; what the browser
// claims it to be is not trusted.
func sniffMedia(b []byte) (kind, mime string) {
	switch {
	case len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image", "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image", "image/png"
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image", "image/webp"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "gif", "image/gif"
	case bytes.HasPrefix(b, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "video", "video/webm"
	case bytes.HasPrefix(b, []byte("%PDF-")):
		return "doc", "application/pdf"
	case len(b) > 12 && string(b[4:8]) == "ftyp":
		if strings.HasPrefix(string(b[8:12]), "qt") {
			return "video", "video/quicktime"
		}
		if isoVideo(b) {
			return "video", "video/mp4"
		}
	}
	return "", ""
}

// isoNotVideo are the brands of ISO files that are pictures or sound: an
// iPhone's HEIC photo, an AVIF, an M4A. They carry MP4 brands among the
// others, so they are told by their own first (review 5b80f72 B29-2).
var isoNotVideo = map[string]bool{"heic": true, "heix": true, "heim": true, "heis": true, "hevc": true, "hevx": true,
	"mif1": true, "msf1": true, "miaf": true, "avif": true, "avis": true, "M4A ": true, "M4B ": true, "M4P ": true,
	"F4A ": true, "F4B ": true, "crx ": true}

// isoVideoBrands are the brands of MP4 videos phones, cameras and editors write.
var isoVideoBrands = map[string]bool{"isom": true, "iso2": true, "iso3": true, "iso4": true, "iso5": true, "iso6": true,
	"mp41": true, "mp42": true, "mp71": true, "avc1": true, "M4V ": true, "M4VH": true, "M4VP": true, "f4v ": true,
	"3gp4": true, "3gp5": true, "3gp6": true, "3gp7": true, "3gp8": true, "3gp9": true, "3g2a": true, "3g2b": true, "3g2c": true,
	"3ge6": true, "3ge7": true, "3gg6": true, "dash": true, "MSNV": true, "XAVC": true, "mmp4": true, "NDAS": true, "kddi": true}

// isoVideo: the ftyp box of b names a video brand, as its own or among
// those it is compatible with, and its own is not a picture's or sound's.
func isoVideo(b []byte) bool {
	major := string(b[8:12])
	if isoNotVideo[major] {
		return false
	}
	if isoVideoBrands[major] {
		return true
	}
	// the box: its size, "ftyp", the major brand, a version, the compatible brands
	size := int(binary.BigEndian.Uint32(b[:4]))
	if size > len(b) {
		size = len(b)
	}
	for i := 16; i+4 <= size; i += 4 {
		if isoVideoBrands[string(b[i:i+4])] {
			return true
		}
	}
	return false
}

var errMediaFull = Err(http.StatusConflict, "MEDIA_FULL", "a store can have at most 8 promotional pictures and videos")

// mediaKindOf is what a file of a type is shown as.
var mediaKindOf = map[string]string{"image/jpeg": "image", "image/png": "image", "image/webp": "image", "image/gif": "gif",
	"video/mp4": "video", "video/webm": "video", "video/quicktime": "video"}

var mediaLimit = map[string]int{"image": MediaImageMax, "gif": MediaGIFMax, "video": MediaVideoMax}

const mediaCols = `id, kind, token, (poster IS NOT NULL OR poster_object IS NOT NULL), title, crop_x, crop_y, crop_w, crop_h, trim_start, trim_end, active, size, created_at`

func scanMedia(row pgx.Row) (*Media, error) {
	var m Media
	var token string
	var poster bool
	err := row.Scan(&m.ID, &m.Kind, &token, &poster, &m.Title, &m.Crop.X, &m.Crop.Y, &m.Crop.W, &m.Crop.H,
		&m.TrimStart, &m.TrimEnd, &m.Active, &m.Size, &m.CreatedAt)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.URL = "/api/v1/media/" + token
	if poster {
		m.PosterURL = m.URL + "/poster"
	}
	return &m, nil
}

// listMedia: activeOnly, what guests see, which a store with 店铺装修 off
// shows none of (F31 of docs/MERCHANT_FEATURES_DESIGN.md).
func listMedia(ctx context.Context, q Querier, branchID int64, activeOnly bool) ([]Media, error) {
	rows, err := q.Query(ctx, `SELECT `+mediaCols+` FROM store_media WHERE branch_id=$1 AND purpose='carousel'
		AND (NOT $2 OR active AND feature_on($1, 'decor')) ORDER BY sort, id`, branchID, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Media{}
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *m)
	}
	return list, rows.Err()
}

// ListMedia returns everything the merchant uploaded, hidden ones included.
func (a *App) ListMedia(ctx context.Context, branchID int64) ([]Media, error) {
	return listMedia(ctx, a.DB, branchID, false)
}

// AddMedia stores an uploaded picture, GIF or video at the end of the list.
func (a *App) AddMedia(ctx context.Context, branchID int64, up Upload, in MediaInput) (*Media, error) {
	return a.addMedia(ctx, branchID, up, in, "carousel")
}

// AddPostVideo keeps the video of a post (docs/FEED_PLAZA_DESIGN.md §5.2):
// stored as promotional media are, but not one of the store page's.
func (a *App) AddPostVideo(ctx context.Context, branchID int64, up Upload) (*Media, error) {
	if err := a.mayPostVideo(ctx, branchID); err != nil {
		return nil, err
	}
	return a.addMedia(ctx, branchID, up, MediaInput{}, "post")
}

// SetPostVideoPoster keeps the still picture of a post's video.
func (a *App) SetPostVideoPoster(ctx context.Context, branchID, id int64, up Upload) (*Media, error) {
	return a.setPoster(ctx, branchID, id, up, "post")
}

func (a *App) addMedia(ctx context.Context, branchID int64, up Upload, in MediaInput, purpose string) (*Media, error) {
	mime := ""
	if up.Token == "" {
		var kind string
		if kind, mime = sniffMedia(up.Data); kind == "" || kind == "doc" || (purpose == "post" && kind != "video") {
			if purpose == "post" {
				return nil, ErrValidation("upload an MP4, MOV or WebM video")
			}
			return nil, ErrValidation("upload a JPEG, PNG, WebP or GIF picture, or an MP4, MOV or WebM video")
		}
		if len(up.Data) > mediaLimit[kind] {
			return nil, Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
		}
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	// Before the file is given its place: a store that is full keeps nothing more.
	if purpose == "carousel" {
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM store_media WHERE branch_id=$1 AND purpose='carousel'`, branchID).Scan(&n); err != nil {
			return nil, err
		}
		if n >= MediaMaxPerStore {
			return nil, errMediaFull
		}
	}
	// a file sent to the store is looked at before it is given its place:
	// one refused afterwards would be left there (review 58fcf7d L30)
	if up.Token != "" && purpose == "post" {
		if u, err := a.uploadOf(ctx, up.By, up.Token); err == nil && mediaKindOf[u.mime] != "video" {
			return nil, ErrValidation("upload an MP4, MOV or WebM video")
		}
	}
	f, err := a.place(ctx, "media", branchID, up, mime)
	if err != nil {
		return nil, err
	}
	kind := mediaKindOf[f.Mime]
	if purpose == "post" && kind != "video" {
		return nil, ErrValidation("upload an MP4, MOV or WebM video")
	}
	crop := Crop{0, 0, 1, 1}
	if in.Crop != nil {
		crop = *in.Crop
	}
	title, start, end := "", 0.0, 0.0
	if in.Title != nil {
		title = *in.Title
	}
	if kind == "video" {
		if in.TrimStart != nil {
			start = *in.TrimStart
		}
		if in.TrimEnd != nil {
			end = *in.TrimEnd
		}
		if !trimFits(start, end) {
			return nil, errTrim
		}
	}
	tok := make([]byte, 12)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	var out *Media
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// One store's uploads are counted one at a time.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM store_media WHERE branch_id=$1 AND purpose=$2`, branchID, purpose).Scan(&n); err != nil {
			return err
		}
		if purpose == "carousel" && n >= MediaMaxPerStore {
			return errMediaFull
		}
		if f.Object == nil {
			if err := checkNewStoreUpload(ctx, tx, branchID, int64(f.Size)); err != nil {
				return err
			}
		}
		var err error
		out, err = scanMedia(tx.QueryRow(ctx, `INSERT INTO store_media
			(branch_id, token, kind, mime, content, size, title, crop_x, crop_y, crop_w, crop_h, trim_start, trim_end, sort, object, purpose)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,
				(SELECT coalesce(max(sort), -1) + 1 FROM store_media WHERE branch_id=$1), $14, $15)
			RETURNING `+mediaCols, branchID, hex.EncodeToString(tok), kind, f.Mime, f.Data, f.Size, title,
			crop.X, crop.Y, crop.W, crop.H, start, end, f.Object, purpose))
		return err
	})
	return out, err
}

// UpdateMedia changes the title, the crop, the part of a video that plays, or
// whether customers see it. Fields left out stay as they are.
func (a *App) UpdateMedia(ctx context.Context, branchID, id int64, in MediaInput) (*Media, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	var x, y, w, h *float64
	if in.Crop != nil {
		x, y, w, h = &in.Crop.X, &in.Crop.Y, &in.Crop.W, &in.Crop.H
	}
	var out *Media
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.TrimStart != nil || in.TrimEnd != nil {
			var start, end float64
			err := tx.QueryRow(ctx, `SELECT trim_start, trim_end FROM store_media WHERE id=$1 AND branch_id=$2 AND purpose='carousel' FOR UPDATE`,
				id, branchID).Scan(&start, &end)
			if isNoRows(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if in.TrimStart != nil {
				start = *in.TrimStart
			}
			if in.TrimEnd != nil {
				end = *in.TrimEnd
			}
			if !trimFits(start, end) {
				return errTrim
			}
		}
		var err error
		out, err = scanMedia(tx.QueryRow(ctx, `UPDATE store_media SET title=coalesce($3, title),
			crop_x=coalesce($4, crop_x), crop_y=coalesce($5, crop_y), crop_w=coalesce($6, crop_w), crop_h=coalesce($7, crop_h),
			trim_start=coalesce($8, trim_start), trim_end=coalesce($9, trim_end), active=coalesce($10, active)
			WHERE id=$1 AND branch_id=$2 AND purpose='carousel' RETURNING `+mediaCols, id, branchID, in.Title, x, y, w, h, in.TrimStart, in.TrimEnd, in.Active))
		return err
	})
	return out, err
}

// SetMediaPoster keeps the still picture shown before a video plays.
func (a *App) SetMediaPoster(ctx context.Context, branchID, id int64, up Upload) (*Media, error) {
	return a.setPoster(ctx, branchID, id, up, "carousel")
}

func (a *App) setPoster(ctx context.Context, branchID, id int64, up Upload, purpose string) (*Media, error) {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return nil, ErrValidation("the cover must be a JPEG of at most 600 KB")
	}
	// the video is there before its cover is kept (L30)
	var there bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_media WHERE id=$1 AND branch_id=$2 AND purpose=$3)`,
		id, branchID, purpose).Scan(&there); err != nil {
		return nil, err
	} else if !there {
		return nil, ErrNotFound
	}
	f, err := a.place(ctx, "poster", branchID, up, jpegOnly)
	if err != nil {
		return nil, err
	}
	return scanMedia(a.DB.QueryRow(ctx, `UPDATE store_media SET poster=$3, poster_object=$4 WHERE id=$1 AND branch_id=$2 AND purpose=$5
		RETURNING `+mediaCols, id, branchID, f.Data, f.Object, purpose))
}

func (a *App) DeleteMedia(ctx context.Context, branchID, id int64) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM store_media WHERE id=$1 AND branch_id=$2 AND purpose='carousel'`, id, branchID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ReorderMedia puts the store's media in the order of ids; any left out
// follow in their old order.
func (a *App) ReorderMedia(ctx context.Context, branchID int64, ids []int64) ([]Media, error) {
	_, err := a.DB.Exec(ctx, `UPDATE store_media m SET sort = o.pos FROM (
			SELECT id, row_number() OVER (ORDER BY coalesce(array_position($2::bigint[], id), 2147483647), sort, id) AS pos
			FROM store_media WHERE branch_id=$1 AND purpose='carousel') o
		WHERE m.id = o.id`, branchID, ids)
	if err != nil {
		return nil, err
	}
	return a.ListMedia(ctx, branchID)
}

// MediaFile is a stored file that is read from the database a piece at a
// time, so that a browser can ask for any part of a video.
type MediaFile struct {
	// URL is where the file is read from when the object store has it;
	// nothing else of the MediaFile is of use then.
	URL     string
	Mime    string
	Size    int64
	Created time.Time
	ctx     context.Context
	q       Querier
	token   string
	pos     int64
	// table holds the file: store_media unless it says otherwise (rider_media, chat_media)
	table string
	// sealed: a file of a conversation, opened a piece at a time (file_seal.go)
	sealed *sealedReader
}

// OpenMedia finds a file by the token in its address.
func (a *App) OpenMedia(ctx context.Context, token string) (*MediaFile, error) {
	f := &MediaFile{ctx: ctx, q: a.DB, token: token}
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT mime, size, created_at, object FROM store_media WHERE token=$1`, token).Scan(&f.Mime, &f.Size, &f.Created, &object)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil || object == nil {
		return f, err
	}
	// moved, with its bytes still here: an administrator may have switched back
	var here bool
	if err := a.DB.QueryRow(ctx, `SELECT content IS NOT NULL FROM store_media WHERE token=$1`, token).Scan(&here); err != nil {
		return nil, err
	}
	if here && a.readMovedFromDB(ctx) {
		return f, nil
	}
	at, err := a.fileOf(ctx, nil, object)
	f.URL = at.URL
	return f, err
}

func (f *MediaFile) Read(p []byte) (int, error) {
	if f.sealed != nil {
		return f.sealed.Read(p)
	}
	// nothing asked, nothing read: not the end of the file (review 5b80f72 B29-13)
	if len(p) == 0 {
		return 0, nil
	}
	if f.pos >= f.Size {
		return 0, io.EOF
	}
	n := min(int64(len(p)), f.Size-f.pos, 1<<20)
	var chunk []byte
	table := "store_media"
	if f.table == "rider_media" || f.table == "chat_media" {
		table = f.table
	}
	if err := f.q.QueryRow(f.ctx, `SELECT substring(content FROM $2::int FOR $3::int) FROM `+table+` WHERE token=$1`,
		f.token, f.pos+1, n).Scan(&chunk); err != nil {
		return 0, err
	}
	if len(chunk) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	copy(p, chunk)
	f.pos += int64(len(chunk))
	return len(chunk), nil
}

func (f *MediaFile) Seek(offset int64, whence int) (int64, error) {
	if f.sealed != nil {
		return f.sealed.Seek(offset, whence)
	}
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += f.pos
	case io.SeekEnd:
		offset += f.Size
	default:
		return 0, ErrValidation("seek from where?")
	}
	if offset < 0 {
		return 0, ErrValidation("seek before the start")
	}
	f.pos = offset
	return offset, nil
}

// MediaPoster returns the still picture of a video.
func (a *App) MediaPoster(ctx context.Context, token string) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT poster, poster_object FROM store_media
		WHERE token=$1 AND (poster IS NOT NULL OR poster_object IS NOT NULL)`, token)
}

// ---- pictures of dishes, the logo and the cover ----

// ImageMaxBytes caps an uploaded picture; the browser crops and shrinks it first.
const ImageMaxBytes = 1 << 20

const imagePath = "/api/v1/images/"

// AddImage stores a cropped JPEG and returns the address a dish or a template
// can use for it.
func (a *App) AddImage(ctx context.Context, actor UploadActor, branchID int64, image []byte) (string, error) {
	if store := a.uploadStore(); store != nil {
		return a.putImage(ctx, store, actor, branchID, image)
	}
	if !isJPEG(image, ImageMaxBytes) {
		return "", ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	if err := checkNewStoreUpload(ctx, a.DB, branchID, int64(len(image))); err != nil {
		return "", err
	}
	tok := make([]byte, 12)
	if _, err := rand.Read(tok); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tok)
	tag, err := a.DB.Exec(ctx, `INSERT INTO store_images (branch_id, token, content)
		SELECT id, $2, $3 FROM branches WHERE id=$1 AND deleted_at IS NULL`, branchID, token, image)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", ErrNotFound
	}
	a.makeSmallNow(ctx, token, image)
	return imagePath + token, nil
}

// Image returns an uploaded picture by the token in its address.
func (a *App) Image(ctx context.Context, token string) (File, error) {
	return a.fileBy(ctx, ErrNotFound, imageByToken, token)
}

// imageByToken: a store's picture, or a customer's of a post (§8.2), or one of the news.
const imageByToken = `SELECT content, object FROM store_images WHERE token=$1
	UNION ALL SELECT image, object FROM post_photos WHERE token=$1
	UNION ALL SELECT image, object FROM news_images WHERE token=$1 LIMIT 1`

// purgeUnusedImages is part of the daily clean-up: pictures kept in the
// database that nothing listed in imageRefs (uploads.go) points at any more,
// a week after upload.
var purgeUnusedImages = `DELETE FROM store_images i WHERE i.created_at < now() - interval '7 days'
	AND NOT EXISTS (SELECT 1 FROM (` + usedImageTokens + `) t WHERE t.token = i.token)`
