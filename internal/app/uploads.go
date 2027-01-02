package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // pictures are checked by decoding their header
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// Uploads to an object store (docs/OBJECT_STORAGE_DESIGN.md). The browser
// asks for a ticket, PUTs the file straight to the store with it, and says
// it is done; only then is the file looked at and given its place. The keys
// of the store never leave this server: a ticket lets its holder put one
// file of one type and size at one place for a few minutes, nothing else.

// uploadKind is one use of an uploaded file.
type uploadKind struct {
	bucket storage.Bucket
	max    int64 // the largest file of any type
	mimes  []string
	ttl    time.Duration // how long the ticket is good for
	actors []string      // who may ask for a ticket
	branch bool          // the file belongs to a store
}

const (
	jpegOnly  = "image/jpeg"
	photoTTL  = 5 * time.Minute
	privateIn = "f/" // private files are kept under f/<kind>/
)

var uploadKinds = map[string]uploadKind{
	// pictures of goods, the logo and the cover of a store or a brand: the
	// browser has cropped and shrunk them to a JPEG
	"image": {storage.Public, ImageMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff", "admin"}, true},
	// promotional pictures, GIFs and videos of the store page, and a video's still
	"media": {storage.Public, MediaVideoMax, []string{"image/jpeg", "image/png", "image/webp", "image/gif", "video/mp4", "video/webm", "video/quicktime"},
		15 * time.Minute, []string{"staff"}, true},
	"poster": {storage.Public, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, true},
	// banners of the marketplace
	"banner": {storage.Public, ImageMaxBytes, []string{jpegOnly}, photoTTL, []string{"admin"}, false},
	// pictures sent in a conversation: read through an address that is good
	// for a few minutes, by those who may see the conversation
	"chat":    {storage.Private, ImageMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff", "customer"}, false},
	"support": {storage.Private, ImageMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff", "customer", "admin"}, false},
	// a video of a store's chat or the support, and its still: made of its
	// pieces by this server (videos_chat.go), never through a ticket
	"chat_video": {storage.Private, ChatVideoFileMax, []string{"video/mp4", jpegOnly}, photoTTL, nil, false},
	// a voice message of a store's chat or the support: recorded, turned
	// into an M4A and sealed by this server (chat_media.go)
	"chat_voice": {storage.Private, RiderVoiceMaxBytes, []string{"audio/mp4"}, photoTTL, nil, false},
	// the pictures, voice messages and videos of the conversation of an order
	// with its rider (rider_chat.go), and a video's still: sealed by this
	// server, never through a ticket
	"rider_media": {storage.Private, ChatVideoFileMax, []string{jpegOnly, "audio/mp4", "video/mp4"}, photoTTL, nil, false},
	// the rider's photo at the door, the customer's photo of their door, their own picture
	"proof":  {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"rider"}, false},
	"door":   {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"customer"}, false},
	"avatar": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"customer"}, false},
	// a customer's pictures of a post in the plaza: public, as the stores' are
	"post_photo": {storage.Public, ImageMaxBytes, []string{jpegOnly}, photoTTL, []string{"customer"}, false},
	// a service's photos before and after (docs/BOOKING_DESIGN.md §10.1) and
	// the photo of a store's licence (SERVICE_DESIGN §9): the store's alone
	"svc_photo": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, true},
	"licence":   {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, true},
	// the papers of a home sent to the platform (docs/HOMES_DESIGN.md FY59):
	// sealed by this server, never through a ticket
	"house_doc": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, nil, false},
	// the photos of parcels and boxes the warehouse takes (docs/PARCEL_DESIGN.md
	// §5.3), and the photo of an order a customer claims a parcel with (§4.9)
	"parcel_photo": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, true},
	"parcel_claim": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"customer"}, false},
	// the photos staff take when they do a step of a daily checklist, the
	// watermark burnt in by the phone (docs/CHECKLIST_DESIGN.md §8), and the
	// owner's picture of how it should look (§6.3)
	"checklist_photo": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"rider"}, false},
	"checklist_ref":   {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, true},
	// a photo with a staff request: a doctor's note, a screenshot
	// (docs/STAFF_REQUEST_DESIGN.md §14)
	"staff_proof": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"rider"}, false},
	// the photos of a waste (docs/INVENTORY_DESIGN.md §11): from the back
	// office (a ticket of the store) or the workbench
	"stock_photo": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff", "rider"}, false},
	// a receipt with an expense claim (§7.2): the photo is a must
	"staff_receipt": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"rider"}, false},
	// a photo of what happened, with a warning (§8.2): put in the back office
	"staff_action": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, true},
	// a merchant's photo of a transfer of platform fees, and the picture of
	// the code of an account the platform is paid on
	// (docs/PLATFORM_FEE_DESIGN.md §4.7)
	"fee_proof": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, false},
	"fee_qr":    {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"admin"}, false},
	// a person's photo of a transfer for their 个人推广金
	// (docs/LISTING_ADS_DESIGN.md TG94)
	"tgc_proof": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"customer"}, false},
	// the code a store is paid by transfer with, of one of its online ways,
	// and a customer's screenshot of a transfer to it (a 商家拼单 paid first,
	// docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ43, SJ45)
	"pay_code":  {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"staff"}, true},
	"pay_proof": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"customer"}, false},
	// the pictures of the news: covers, pictures of the text, editors' own
	// (docs/NEWS_DESIGN.md §4.4); the platform's administrators and the news
	// editors ("editor") put them
	"news": {storage.Public, ImageMaxBytes, []string{jpegOnly}, photoTTL, []string{"admin", "editor"}, false},
	// the picture of a source's signed licence (§6.5): private, read by the desk only
	"news_doc": {storage.Private, ProofMaxBytes, []string{jpegOnly}, photoTTL, []string{"admin", "editor"}, false},
	// the files of a sticker the server made, and the file the platform
	// uploaded for it (stickers_files.go): put by this server only, never
	// through a ticket
	"sticker":      {storage.Public, StickerGIFMaxBytes, []string{"image/webp", "image/gif"}, photoTTL, nil, false},
	"sticker_orig": {storage.Private, StickerGIFMaxBytes, []string{"image/gif", "image/png", "image/apng", "image/jpeg", "image/webp", "video/mp4"}, photoTTL, nil, false},
	// the pictures, videos and PDFs of training manuals (docs/TRAINING_DESIGN.md
	// §12): the store's alone, read by those who may read the manual. A video
	// or a PDF is turned by this server into what is shown (training_out).
	"training_image": {storage.Private, TrainingImageMax, []string{"image/jpeg", "image/png", "image/webp", "image/gif"}, photoTTL, []string{"staff"}, true},
	"training_video": {storage.Private, media.TrainingVideoMaxBytes, []string{"video/mp4", "video/webm", "video/quicktime"}, time.Hour, []string{"staff"}, true},
	"training_doc":   {storage.Private, media.TrainingPDFMaxBytes, []string{"application/pdf"}, 30 * time.Minute, []string{"staff"}, true},
	// a post's video as this server made it (videos_make.go), its cover, and
	// the sheets of frames the platform looks at: put by this server only
	"video":        {storage.Public, 2 << 30, []string{"video/mp4"}, photoTTL, nil, false},
	"video_poster": {storage.Public, 2 << 20, []string{jpegOnly}, photoTTL, nil, false},
	"video_sheet":  {storage.Private, 2 << 20, []string{jpegOnly}, photoTTL, nil, false},
	"training_out": {storage.Private, 1 << 30, []string{"video/mp4", jpegOnly}, photoTTL, nil, false},
	// the small copy of a public picture (image_small.go): put by this server only
	"small": {storage.Public, ImageMaxBytes, []string{jpegOnly}, photoTTL, nil, false},
}

// maxOf is the largest file of a type the kind takes.
func (k uploadKind) maxOf(mime string) int64 {
	if k.max == MediaVideoMax {
		kind := "video"
		switch mime {
		case "image/gif":
			kind = "gif"
		case "image/jpeg", "image/png", "image/webp":
			kind = "image"
		}
		return int64(mediaLimit[kind])
	}
	return k.max
}

func (k uploadKind) allows(mime string) bool {
	for _, m := range k.mimes {
		if m == mime {
			return true
		}
	}
	return false
}

// objectKey is where a file of the kind is kept. Public files are all under p/:
// the address of a picture is worked out from its token alone.
func objectKey(kind string, k uploadKind, token, mime string) string {
	if kind == "sticker" {
		return "st/" + token + mimeExt[mime]
	}
	if k.bucket == storage.Public {
		return "p/" + token + mimeExt[mime]
	}
	return privateIn + kind + "/" + token + mimeExt[mime]
}

// Limits on asking for tickets (docs/OBJECT_STORAGE_DESIGN.md Q9).
const (
	uploadsPerActorHour   = 300
	uploadsPendingMax     = 20
	uploadsPerBranchDay   = 2000
	uploadBytesPerBranch  = 5 << 30
	uploadMaxPixels       = 4096
	uploadPendingKeep     = 24 * time.Hour
	uploadUnusedKeepDays  = 7 // checked but never used by anything
	uploadReplacedKeepDay = 1 // was in use, is not any more
	// PrivateTrashDays: photos of people's doors and conversations do not
	// wait a month to be gone (design Q11).
	PrivateTrashDays   = 7
	uploadCacheControl = "public, max-age=31536000, immutable"
)

var mimeExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/apng": ".png", "image/webp": ".webp", "image/gif": ".gif",
	"video/mp4": ".mp4", "video/webm": ".webm", "video/quicktime": ".mov", "application/pdf": ".pdf", sealedMime: ".bin"}

// UploadActor is who uploads: staff (a merchant's user), admin, customer or rider.
type UploadActor struct {
	Type string
	ID   int64
	// Branch, when set, is the store whose permission let the actor finish
	// the upload: one started for another store is not found (review
	// 58fcf7d L2).
	Branch int64
}

// UploadTicket answers a request to upload.
type UploadTicket struct {
	// Mode is "direct" (PUT the file to URL with Headers, then complete) or
	// "proxy" (send the file to this server, as before).
	Mode      string            `json:"mode"`
	Token     string            `json:"token,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresIn int               `json:"expires_in,omitempty"`
}

// objects is the object store, nil when none is set up. It serves and
// cleans the files it holds even while new files go to the database.
func (a *App) objects() storage.Store {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Objects
}

// uploadStore is where new files go: the object store, or nil for the database.
func (a *App) uploadStore() storage.Store {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if !a.objectsOn {
		return nil
	}
	return a.Objects
}

func (a *App) uploadDirect() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.objectsOn && a.Objects != nil && (a.effective == nil || !strings.EqualFold(a.effective.UploadDirect, "off"))
}

// CDNImages answers the public address of every picture kept in the object
// store, for pages customers read: "" when there is no object store, else
// the prefix that <token>.jpg follows.
func (a *App) CDNImages() string {
	if s := a.objects(); s != nil {
		return s.PublicURL("p/")
	}
	return ""
}

func tmpKey(token string) string { return storage.TmpPrefix + token }

func trashKey(u *uploadRow) string { return storage.TrashPrefix + string(u.bucket) + "/" + u.key }

func newUploadToken() string { return hex.EncodeToString(randomBytes(16)) }

var errUploadLimit = Err(http.StatusTooManyRequests, "UPLOAD_LIMIT", "too many uploads, try again later")

// BeginUpload gives out a ticket for one file. Whether actor may upload for
// the branch is the caller's to check; branchID is 0 for a file that belongs
// to no store.
func (a *App) BeginUpload(ctx context.Context, actor UploadActor, branchID int64, kind, mime string, size int64) (*UploadTicket, error) {
	k, ok := uploadKinds[kind]
	if !ok {
		return nil, ErrValidation("unknown kind of upload")
	}
	allowed := false
	for _, t := range k.actors {
		allowed = allowed || t == actor.Type
	}
	if !allowed || (k.branch && branchID == 0) {
		return nil, ErrValidation("this kind of file is not uploaded here")
	}
	store := a.uploadStore()
	// the files of conversations are sealed here before they are kept (file_seal.go)
	if store == nil || !a.uploadDirect() || sealedUploadKinds[kind] {
		return &UploadTicket{Mode: "proxy"}, nil
	}
	if !k.allows(mime) {
		return nil, ErrValidation("this type of file is not accepted here")
	}
	if size <= 0 || size > k.maxOf(mime) {
		return nil, Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
	}
	token := newUploadToken()
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the tickets of one store, and of one person, are counted one at a time
		if branchID != 0 {
			tag, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, branchID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('upload:' || $1::text || ':' || ($2::bigint)::text))`, actor.Type, actor.ID); err != nil {
			return err
		}
		var hour, pending, day int
		var dayBytes int64
		if err := tx.QueryRow(ctx, `SELECT
				count(*) FILTER (WHERE actor_type=$1 AND actor_id=$2 AND created_at > now() - interval '1 hour'),
				count(*) FILTER (WHERE actor_type=$1 AND actor_id=$2 AND state='pending' AND created_at > now() - interval '1 hour'),
				count(*) FILTER (WHERE branch_id=$3 AND actor_type <> 'move'),
				coalesce(sum(size) FILTER (WHERE branch_id=$3 AND actor_type <> 'move'), 0)
			FROM uploads WHERE created_at > now() - interval '1 day' AND ((actor_type=$1 AND actor_id=$2) OR branch_id=$3)`,
			actor.Type, actor.ID, branchID).Scan(&hour, &pending, &day, &dayBytes); err != nil {
			return err
		}
		if hour >= uploadsPerActorHour || pending >= uploadsPendingMax || day >= uploadsPerBranchDay || dayBytes+size > uploadBytesPerBranch {
			return errUploadLimit
		}
		// a new store keeps at most its total (docs/MERCHANT_SIGNUP_DESIGN.md §8.2):
		// its own files, not what customers send it (review 58fcf7d M20)
		if actor.Type != "customer" {
			if err := checkNewStoreUpload(ctx, tx, branchID, size); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, branch_id, actor_type, actor_id, direct, state)
			VALUES ($1,$2,$3,$4,$5,$6,nullif($7,0),$8,$9,true,'pending')`,
			token, kind, string(k.bucket), objectKey(kind, k, token, mime), mime, size, branchID, actor.Type, actor.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	// What was just uploaded waits in the private bucket: nothing unchecked
	// is ever served under the public domain.
	url, headers, err := store.PresignPut(ctx, storage.Private, tmpKey(token), mime, size, k.ttl)
	if err != nil {
		return nil, wrap("presign upload", err)
	}
	return &UploadTicket{Mode: "direct", Token: token, URL: url, Headers: headers, ExpiresIn: int(k.ttl.Seconds())}, nil
}

type uploadRow struct {
	id         int64
	token      string
	kind       string
	bucket     storage.Bucket
	key        string
	mime       string
	size       int64
	state      string
	actorType  string
	actorID    *int64
	rejectedBy string
	branchID   *int64
}

const uploadCols = `id, token, kind, bucket, key, mime, size, state, actor_type, actor_id, reject_reason, branch_id`

func scanUpload(row pgx.Row) (*uploadRow, error) {
	var u uploadRow
	var bucket string
	err := row.Scan(&u.id, &u.token, &u.kind, &bucket, &u.key, &u.mime, &u.size, &u.state, &u.actorType, &u.actorID, &u.rejectedBy, &u.branchID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	u.bucket = storage.Bucket(bucket)
	return &u, err
}

func errUploadRejected(reason string) *Error {
	return Err(http.StatusUnprocessableEntity, "UPLOAD_REJECTED", "the uploaded file was not accepted: "+reason)
}

// uploadHead is how much of a file that is not a JPEG is read to tell what it is.
const uploadHead = 64

// checkUploaded says what is wrong with the bytes of an upload, "" if nothing.
// What the browser said the file is counts for nothing here. Of a JPEG body
// is the whole file; of anything else its first bytes are enough.
func checkUploaded(u *uploadRow, body []byte) string {
	k := uploadKinds[u.kind]
	if !k.allows(u.mime) || u.size > k.maxOf(u.mime) {
		return "this type of file is not accepted"
	}
	if u.mime != jpegOnly {
		if _, mime := sniffMedia(body); mime != u.mime {
			return "the file is not what it was said to be"
		}
		return ""
	}
	if int64(len(body)) != u.size {
		return "its size is not the size asked for"
	}
	if !isJPEG(body, int(k.maxOf(u.mime))) {
		return "it is not a JPEG picture"
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return "the picture cannot be read"
	}
	if cfg.Width > uploadMaxPixels || cfg.Height > uploadMaxPixels || cfg.Width < 1 || cfg.Height < 1 {
		return fmt.Sprintf("the picture is larger than %d pixels", uploadMaxPixels)
	}
	return ""
}

func cacheOf(b storage.Bucket) string {
	if b == storage.Public {
		return uploadCacheControl
	}
	return ""
}

// finishUpload looks at a file the browser sent to the store, and copies it
// to its place. A file that is in place already is left alone. Calls for
// one upload go one at a time: one sent again while the first is still at it
// (its answer slow or lost) waits for it and answers the same, instead of
// finding the file already moved (review 58fcf7d M13).
func (a *App) finishUpload(ctx context.Context, store storage.Store, u *uploadRow) error {
	var refused error
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT state, reject_reason FROM uploads WHERE id=$1 FOR UPDATE`, u.id).Scan(&u.state, &u.rejectedBy); err != nil {
			return err
		}
		switch u.state {
		case "ready":
			return nil
		case "rejected":
			refused = errUploadRejected(u.rejectedBy)
			return nil
		case "pending":
		default:
			return Err(http.StatusGone, "UPLOAD_EXPIRED", "this upload has expired, upload the file again")
		}
		info, err := store.Head(ctx, storage.Private, tmpKey(u.token))
		if errors.Is(err, storage.ErrNotFound) {
			// placed by a call that stopped before it could say so
			if placed, err := store.Head(ctx, u.bucket, u.key); err == nil && placed.Size == u.size {
				_, err := tx.Exec(ctx, `UPDATE uploads SET state='ready', confirmed_at=now() WHERE id=$1`, u.id)
				return err
			}
			return Err(http.StatusConflict, "UPLOAD_MISSING", "the file has not arrived yet")
		}
		if err != nil {
			return wrap("look at upload", err)
		}
		reason := ""
		if info.Size != u.size {
			reason = "its size is not the size asked for"
		} else {
			read := int64(uploadHead)
			if u.mime == jpegOnly {
				read = u.size + 1
			}
			// the version looked at is the version checked and the version
			// placed: a file put again meanwhile is refused (codex review
			// 979ad91 M9)
			body, err := store.Get(ctx, storage.Private, tmpKey(u.token), read, info.ETag)
			if errors.Is(err, storage.ErrChanged) {
				reason = "the file changed while it was checked"
			} else if err != nil {
				return wrap("read upload", err)
			} else {
				reason = checkUploaded(u, body)
			}
		}
		if reason == "" {
			// The type and the caching of the copy are set here, not taken from the browser.
			err := store.Copy(ctx, storage.Private, tmpKey(u.token), u.bucket, u.key, u.mime, cacheOf(u.bucket), info.ETag)
			if errors.Is(err, storage.ErrChanged) {
				reason = "the file changed while it was checked"
			} else if err != nil {
				return wrap("place upload", err)
			}
		}
		if reason != "" {
			if err := store.Delete(ctx, storage.Private, tmpKey(u.token)); err != nil {
				return wrap("delete rejected upload", err)
			}
			if _, err := tx.Exec(ctx, `UPDATE uploads SET state='rejected', reject_reason=$2 WHERE id=$1`, u.id, reason); err != nil {
				return err
			}
			refused = errUploadRejected(reason)
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE uploads SET state='ready', confirmed_at=now() WHERE id=$1`, u.id)
		return err
	})
	if err != nil {
		return err
	}
	if refused != nil {
		return refused
	}
	// Left behind, the store's own rule removes it within a day.
	_ = store.Delete(ctx, storage.Private, tmpKey(u.token))
	return nil
}

// uploadOf finds the upload a ticket was given out for, to the one it was given to.
func (a *App) uploadOf(ctx context.Context, actor UploadActor, token string) (*uploadRow, error) {
	u, err := scanUpload(a.DB.QueryRow(ctx, `SELECT `+uploadCols+` FROM uploads WHERE token=$1`, token))
	if err != nil {
		return nil, err
	}
	if u.actorType != actor.Type || u.actorID == nil || *u.actorID != actor.ID {
		return nil, ErrNotFound
	}
	if actor.Branch != 0 && (u.branchID == nil || *u.branchID != actor.Branch) {
		return nil, ErrNotFound
	}
	return u, nil
}

// CompleteUpload is called when the browser has sent a picture of goods or
// of a store to the object store. The file is checked and copied to its
// place; the answer is the address to save on a product or a store. Calling
// it again answers the same.
func (a *App) CompleteUpload(ctx context.Context, actor UploadActor, token string) (string, error) {
	store := a.objects()
	if store == nil {
		return "", ErrNotFound
	}
	u, err := a.uploadOf(ctx, actor, token)
	if err != nil {
		return "", err
	}
	if u.kind != "image" {
		return "", ErrNotFound
	}
	if err := a.finishUpload(ctx, store, u); err != nil {
		return "", err
	}
	a.makeSmallNow(ctx, u.token, nil)
	return imagePath + u.token, nil
}

// putObject stores a file that came through this server in the object store,
// and answers its token. The bytes have been checked by the caller.
func (a *App) putObject(ctx context.Context, store storage.Store, kind string, actor UploadActor, branchID int64, mime string, body []byte) (string, error) {
	k := uploadKinds[kind]
	token := newUploadToken()
	key := objectKey(kind, k, token, mime)
	by := actor.Type
	if by == "" {
		by = "system"
	}
	// a customer's file is not the store's; a file the move copies from the
	// database is counted there already (review 5b80f72 B29-1)
	// The files of the conversation of an order with its rider are not the
	// store's either: they are not counted when kept in the database.
	if actor.Type != "customer" && actor.Type != "move" && kind != "rider_media" {
		if err := checkNewStoreUpload(ctx, a.DB, branchID, int64(len(body))); err != nil {
			return "", err
		}
	}
	// The row first: a file without a row would be found only by the weekly
	// comparison; a row without a file expires by itself.
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, branch_id, actor_type, actor_id, direct, state)
		VALUES ($1,$2,$3,$4,$5,$6,nullif($7,0),$8,nullif($9,0),false,'pending') RETURNING id`,
		token, kind, string(k.bucket), key, mime, len(body), branchID, by, actor.ID).Scan(&id); err != nil {
		return "", err
	}
	if err := store.Put(ctx, k.bucket, key, mime, cacheOf(k.bucket), body); err != nil {
		return "", wrap("store file", err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE uploads SET state='ready', confirmed_at=now() WHERE id=$1`, id); err != nil {
		return "", err
	}
	return token, nil
}

// putImage stores a picture that came through this server in the object store.
func (a *App) putImage(ctx context.Context, store storage.Store, actor UploadActor, branchID int64, body []byte) (string, error) {
	u := &uploadRow{kind: "image", mime: jpegOnly, size: int64(len(body))}
	if reason := checkUploaded(u, body); reason != "" {
		return "", ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	var exists bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL)`, branchID).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		return "", ErrNotFound
	}
	token, err := a.putObject(ctx, store, "image", actor, branchID, jpegOnly, body)
	if err != nil {
		return "", err
	}
	a.makeSmallNow(ctx, token, body)
	return imagePath + token, nil
}

// ---- files other than pictures of goods ----

// Upload is a file on its way in: its bytes, when it came through this
// server, or the token of the ticket the browser put it in the object store
// with. By is who sends it.
type Upload struct {
	Data  []byte
	Token string
	By    UploadActor
}

// placed is where an incoming file ended up: Data to keep in the database,
// or Object, the token of its row in uploads.
type placed struct {
	Data   []byte
	Object *string
	Mime   string
	Size   int
}

// place decides where an incoming file of a kind is kept. Bytes that came
// through this server have been checked by the caller, who says their type;
// a file the browser sent to the store is checked here.
func (a *App) place(ctx context.Context, kind string, branchID int64, up Upload, mime string) (*placed, error) {
	if up.Token != "" {
		store := a.objects()
		if store == nil {
			return nil, ErrNotFound
		}
		u, err := a.uploadOf(ctx, up.By, up.Token)
		if err != nil {
			return nil, err
		}
		if u.kind != kind || (u.branchID != nil && *u.branchID != branchID) {
			return nil, ErrNotFound
		}
		if err := a.finishUpload(ctx, store, u); err != nil {
			return nil, err
		}
		return &placed{Object: &u.token, Mime: u.mime, Size: int(u.size)}, nil
	}
	store := a.uploadStore()
	if store == nil {
		return &placed{Data: up.Data, Mime: mime, Size: len(up.Data)}, nil
	}
	token, err := a.putObject(ctx, store, kind, up.By, branchID, mime, up.Data)
	if err != nil {
		return nil, err
	}
	return &placed{Object: &token, Mime: mime, Size: len(up.Data)}, nil
}

// File is a stored file on its way out: its bytes, when the database holds
// them, or the address to read it from. The address of a private file is
// good for a few minutes.
type File struct {
	Data []byte
	URL  string
	// of a photo staff took (staff_photos.go): its small copy; one that no
	// browser is to keep
	Small, Fresh bool
}

// privateReadTTL is how long the address of a private file is good for.
const privateReadTTL = 5 * time.Minute

// fileOf answers a file from what its row holds.
func (a *App) fileOf(ctx context.Context, data []byte, object *string) (File, error) {
	// a file that was moved and still has its bytes here: from the store,
	// unless an administrator switched back
	if object == nil || (data != nil && a.readMovedFromDB(ctx)) {
		return File{Data: data}, nil
	}
	store := a.objects()
	if store == nil {
		return File{}, ErrNotFound
	}
	var bucket, key string
	err := a.DB.QueryRow(ctx, `SELECT bucket, key FROM uploads WHERE token=$1 AND state='ready'`, *object).Scan(&bucket, &key)
	if isNoRows(err) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	if storage.Bucket(bucket) == storage.Public {
		return File{URL: store.PublicURL(key)}, nil
	}
	url, err := store.PresignGet(ctx, storage.Private, key, privateReadTTL)
	return File{URL: url}, wrap("presign read", err)
}

// fileBy runs a query that answers the bytes and the object of one file.
func (a *App) fileBy(ctx context.Context, missing error, query string, args ...any) (File, error) {
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, query, args...).Scan(&data, &object)
	if isNoRows(err) {
		return File{}, missing
	}
	if err != nil {
		return File{}, err
	}
	return a.fileOf(ctx, data, object)
}

// ImageLocation answers where a picture kept in the object store is read
// from, for the address /api/v1/images/<token>.
func (a *App) ImageLocation(ctx context.Context, token string) (string, error) {
	store := a.objects()
	if store == nil {
		return "", ErrNotFound
	}
	var key string
	err := a.DB.QueryRow(ctx, `SELECT key FROM uploads WHERE token=$1 AND state='ready' AND bucket='public'`, token).Scan(&key)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return store.PublicURL(key), nil
}

// ---- who uses a file ----

// objectRefs lists every column that holds the token of a file in the object
// store. Like imageRefs below, the clean-up is built from it, and
// TestImageRefsComplete fails when the schema has such a column that is not here.
var objectRefs = [][2]string{
	{"store_images", "object"},
	{"store_media", "object"},
	{"store_media", "poster_object"},
	{"mall_banners", "object"},
	{"chat_images", "object"},
	{"chat_images", "small_object"},
	{"chat_group_images", "object"},
	{"chat_group_images", "small_object"},
	{"support_images", "object"},
	{"support_images", "small_object"},
	{"chat_media", "object"},
	{"chat_media", "poster_object"},
	{"telegram_files", "object"},
	{"telegram_files", "small_object"},
	{"rider_media", "object"},
	{"rider_media", "poster_object"},
	{"rider_media", "small_object"},
	{"delivery_proofs", "object"},
	{"customer_address_photos", "object"},
	{"house_check_files", "object"},
	{"customer_avatars", "object"},
	{"post_photos", "object"},
	{"sticker_files", "object"},
	{"sticker_originals", "object"},
	{"news_images", "object"},
	{"news_licenses", "file_object"},
	{"service_record_photos", "object"},
	{"branch_licences", "photo_object"},
	{"parcel_photos", "object"},
	{"parcel_photos", "small_object"},
	{"training_files", "object"},
	{"training_files", "src_object"},
	{"checklist_photos", "object"},
	{"checklist_photos", "small_object"},
	{"checklist_refs", "object"},
	{"checklist_refs", "small_object"},
	{"staff_request_files", "object"},
	{"stock_photos", "object"},
	{"stock_photos", "small_object"},
	{"staff_receipts", "object"},
	{"staff_receipts", "small_object"},
	{"staff_action_files", "object"},
	{"fee_files", "object"},
	{"store_pay_files", "object"},
	{"videos", "object"},
	{"videos", "poster_object"},
	{"videos", "small_object"},
	{"video_sheets", "object"},
	{"image_smalls", "object"},
	{"image_smalls", "mid_object"},
}

// imageRefs lists every column that can hold the address of an uploaded
// picture. Both clean-ups (the pictures in the database and the files in the
// object store) are built from it, and TestImageRefsComplete fails when the
// schema has a column that looks like one and is not here: a picture in use
// through a forgotten column would be deleted (code review M13).
var imageRefs = [][2]string{
	{"menu_items", "image_url"},
	{"menu_items", "photos"},
	{"hq_items", "image_url"}, // a head office good not handed down yet
	{"hq_items", "photos"},
	{"hq_publish_items", "spec"}, // a version to go back to (退回上一版)
	{"brands", "logo_url"},
	{"brands", "cover_url"},
	{"chain_brands", "logo_url"}, // the head office's brand, copied to every outlet
	{"chain_brands", "cover_url"},
	{"brand_items", "image_url"},
	{"hq_brand_items", "image_url"}, // a head office brand menu's draft
	{"chain_brands", "menu_live"},   // the brand menu as handed down, for outlets opened later
	{"branches", "logo_url"},        // the store's own (docs/STORE_THEME_DESIGN.md Q5)
	{"branches", "cover_url"},
	{"pay_channels", "icon_url"},
	{"delivery_platforms", "logo_url"},
	{"posts", "media"},
	{"hire_posts", "photos"},
	{"market_listings", "photos"},
	{"house_listings", "photos"}, // a home's pictures and plans (docs/HOMES_DESIGN.md)
	{"house_listings", "plans"},
	{"house_listings", "renders"}, // a presale's drawings (FY60)
	{"meetups", "photos"},         // a meetup's cover and pictures (docs/MEETUP_DESIGN.md)
	{"yp_entries", "photos"},      // a directory entry's pictures (docs/YELLOW_PAGES_DESIGN.md)
	{"yp_entries", "logo"},        // a store's entry: the store's logo and cover, copied
	{"yp_entries", "cover"},
	{"deal_messages", "data"},
	{"news_articles", "cover"},
	{"news_articles", "body"},
	{"news_articles", "pending"}, // a published news's 修改稿 (docs/NEWS_DESK_DESIGN.md §11.1)
	{"news_versions", "cover"},   // a version to bring back (§11.2)
	{"news_versions", "body"},
	{"news_editors", "avatar"},
	{"news_topics", "cover"},
	{"service_staff", "photo"},
	// a customer's cover: one of their own post photos (docs/PROFILE_MOMENTS_DESIGN.md
	// §6.2), which the post photos' clean-up in moderation.go keeps too
	{"community_profiles", "cover"},
}

// usedImageTokens is a query of the token of every picture in use, once per
// use. An address is /api/v1/images/<token>, or the CDN's /p/<token>.jpg.
var usedImageTokens = func() string {
	var parts []string
	for _, r := range imageRefs {
		parts = append(parts, fmt.Sprintf(
			`SELECT (regexp_matches(%s::text, '(?:%s|/p/)([0-9a-f]{16,64})', 'g'))[1] AS token FROM %s WHERE %s IS NOT NULL`,
			r[1], imagePath, r[0], r[1]))
	}
	for _, r := range objectRefs {
		parts = append(parts, fmt.Sprintf(`SELECT %s AS token FROM %s WHERE %s IS NOT NULL`, r[1], r[0], r[1]))
	}
	return strings.Join(parts, "\n UNION ALL ")
}()

// CleanUploads is the part of the clean-up that looks after the object
// store. It is safe to run at any time and any number of times.
func (a *App) CleanUploads(ctx context.Context) error {
	store := a.objects()
	if store == nil {
		return nil
	}
	// One worker at a time: two at once would each move the same file to the
	// trash, and the one that lost would empty the other's (review 2e50bcc M04).
	conn, err := a.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('upload_clean'))`).Scan(&mine); err != nil || !mine {
		return err
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtext('upload_clean'))`) }()
	// 1. Tickets nobody used, and files nobody reported.
	rows, err := a.uploadsWhere(ctx, `state='pending' AND created_at < now() - make_interval(secs => $1)`, uploadPendingKeep.Seconds())
	if err != nil {
		return err
	}
	run := uploadRun{kind: "clean"}
	defer func() { a.noteRun(ctx, run) }()
	// A file the store fails on is left for the next day: the others go on,
	// and the first failure is answered at the end (review 5b80f72 B29-5).
	var failed error
	note := func(what string, id int64, err error) {
		log.Printf("clean uploads: %s %d: %v", what, id, err)
		if failed == nil {
			failed = err
		}
	}
	for _, u := range rows {
		done, err := a.expireUpload(ctx, store, u)
		if err != nil {
			note("expire", u.id, err)
			continue
		}
		if done {
			run.expired++
		}
	}
	// 2. Count the uses of every file.
	if _, err := a.DB.Exec(ctx, `WITH used AS (SELECT token, count(*) AS n FROM (`+usedImageTokens+`) t GROUP BY token)
		UPDATE uploads u SET refs = coalesce(used.n, 0), refs_at = now(),
			used_at = CASE WHEN used.n > 0 THEN now() ELSE u.used_at END
		FROM uploads u2 LEFT JOIN used ON used.token = u2.token
		WHERE u.id = u2.id AND u2.state = 'ready'`); err != nil {
		return wrap("count uses of uploads", err)
	}
	// 3. Files nothing uses go to the trash: a week after upload if they were
	// never used, a day after their last use otherwise.
	rows, err = a.uploadsWhere(ctx, `state='ready' AND refs = 0 AND refs_at IS NOT NULL AND (
		(used_at IS NULL AND confirmed_at < now() - make_interval(days => $1)) OR
		(used_at IS NOT NULL AND used_at < now() - make_interval(days => $2)))`, uploadUnusedKeepDays, uploadReplacedKeepDay)
	if err != nil {
		return err
	}
	for _, u := range rows {
		done, err := a.trashUpload(ctx, store, u)
		if err != nil {
			note("trash", u.id, err)
		}
		if done {
			run.trashed++
		}
	}
	// 3b. Files in the trash whose original the store did not delete then:
	// a public one would still be read where it was.
	rows, err = a.uploadsWhere(ctx, `state='trashed' AND orig_left`)
	if err != nil {
		return err
	}
	for _, u := range rows {
		if err := a.dropOriginal(ctx, store, u); err != nil {
			note("delete original", u.id, err)
		}
	}
	// 4. The trash is emptied after 30 days (the store's own rule does the
	// same), of private files after 7; not before the original is gone.
	rows, err = a.uploadsWhere(ctx, `state='trashed' AND NOT orig_left AND trashed_at < now() - make_interval(days =>
		CASE WHEN bucket='private' THEN $2::int ELSE $1::int END)`, storage.TrashDays, PrivateTrashDays)
	if err != nil {
		return err
	}
	for _, u := range rows {
		if err := store.Delete(ctx, storage.Private, trashKey(u)); err != nil {
			note("empty trash", u.id, wrap("empty trash", err))
			continue
		}
		if _, err := a.DB.Exec(ctx, `UPDATE uploads SET state='deleted', deleted_at=now() WHERE id=$1 AND state='trashed'`, u.id); err != nil {
			return err
		}
		run.deleted++
	}
	// 5. Once a week the buckets are compared with what is written down.
	var due bool
	if err := a.DB.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM upload_runs WHERE kind='reconcile' AND at > now() - interval '7 days')`).Scan(&due); err != nil {
		return err
	}
	if due {
		if _, err := a.ReconcileUploads(ctx); err != nil {
			return err
		}
	}
	return failed
}

// expireUpload takes a ticket nobody used away, with its row locked: a
// browser that reports the file at the same moment (finishUpload) holds the
// row while it puts the file in place, so either it is ready by then and
// stays, or it finds the ticket expired (review 5b80f72 B29-6).
func (a *App) expireUpload(ctx context.Context, store storage.Store, u *uploadRow) (bool, error) {
	done := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM uploads WHERE id=$1 FOR UPDATE`, u.id).Scan(&state); err != nil || state != "pending" {
			return err
		}
		if err := store.Delete(ctx, storage.Private, tmpKey(u.token)); err != nil {
			return wrap("delete unreported upload", err)
		}
		// A file that came through this server may be in place already.
		if err := store.Delete(ctx, u.bucket, u.key); err != nil {
			return wrap("delete unreported upload", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE uploads SET state='expired' WHERE id=$1`, u.id); err != nil {
			return err
		}
		done = true
		return nil
	})
	return done, err
}

func (a *App) uploadsWhere(ctx context.Context, where string, args ...any) ([]*uploadRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+uploadCols+` FROM uploads WHERE `+where+` ORDER BY id LIMIT 5000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*uploadRow
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// trashUpload moves a file out of sight, to trash/ in the private bucket,
// where it can be brought back from for 30 days. The uses are counted once
// more first, in the same statement that marks the row, so a file put to use
// since the count stays.
func (a *App) trashUpload(ctx context.Context, store storage.Store, u *uploadRow) (bool, error) {
	if err := store.Copy(ctx, u.bucket, u.key, storage.Private, trashKey(u), u.mime, "", ""); err != nil && !errors.Is(err, storage.ErrNotFound) {
		return false, wrap("trash upload", err)
	}
	// orig_left until the original is deleted: a store that fails on it
	// gets asked again the next day (review 5b80f72 B29-5)
	tag, err := a.DB.Exec(ctx, `UPDATE uploads SET state='trashed', trashed_at=now(), orig_left=true WHERE id=$1 AND state='ready'
		AND NOT EXISTS (SELECT 1 FROM (`+usedImageTokens+`) t WHERE t.token = $2)`, u.id, u.token)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		// Put to use since (still ready): the copy goes. Already in the trash
		// (someone else got there first): that copy is the one to keep.
		var state string
		if err := a.DB.QueryRow(ctx, `SELECT state FROM uploads WHERE id=$1`, u.id).Scan(&state); err != nil {
			return false, err
		}
		if state != "ready" {
			return false, nil
		}
		return false, store.Delete(ctx, storage.Private, trashKey(u))
	}
	return true, a.dropOriginal(ctx, store, u)
}

// dropOriginal deletes the original of a file in the trash. It goes only
// while the row still says trashed, with the row locked: a restore at the
// same moment locks it too, so it waits for this or came first and this
// leaves the file (codex review 08d6ec0 M08).
func (a *App) dropOriginal(ctx context.Context, store storage.Store, u *uploadRow) error {
	gone := false
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM uploads WHERE id=$1 FOR UPDATE`, u.id).Scan(&state); err != nil || state != "trashed" {
			return err
		}
		if err := store.Delete(ctx, u.bucket, u.key); err != nil {
			return err
		}
		gone = true
		_, err := tx.Exec(ctx, `UPDATE uploads SET orig_left=false WHERE id=$1`, u.id)
		return err
	}); err != nil {
		return wrap("trash upload", err)
	}
	if gone && u.bucket == storage.Public {
		a.purgeCDN(ctx, store.PublicURL(u.key))
	}
	return nil
}

// RestoreUpload brings a file back from the trash.
func (a *App) RestoreUpload(ctx context.Context, id int64) error {
	store := a.objects()
	if store == nil {
		return ErrNotFound
	}
	// the row locked while the file is copied back: the cleaning that put
	// it in the trash deletes the original only with it locked (trashUpload)
	var u *uploadRow
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = scanUpload(tx.QueryRow(ctx, `SELECT `+uploadCols+` FROM uploads WHERE id=$1 AND state='trashed' FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if err := store.Copy(ctx, storage.Private, trashKey(u), u.bucket, u.key, u.mime, cacheOf(u.bucket), ""); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				return Err(http.StatusGone, "UPLOAD_GONE", "the file is no longer in the trash")
			}
			return wrap("restore upload", err)
		}
		// used_at: it gets a day to be put to use again
		_, err = tx.Exec(ctx, `UPDATE uploads SET state='ready', trashed_at=NULL, used_at=now(), refs_at=NULL, orig_left=false WHERE id=$1`, u.id)
		return err
	})
	if err != nil {
		return err
	}
	// The file is back: a copy left in the trash is only space, which the
	// weekly comparison finds (review 5b80f72 B29-8).
	if err := store.Delete(ctx, storage.Private, trashKey(u)); err != nil {
		log.Printf("restore upload %d: the copy in the trash stays: %v", u.id, err)
	}
	return nil
}

// ImageRefColumns lists the columns that can hold the address of an uploaded
// picture, as "table.column".
func ImageRefColumns() []string {
	var out []string
	for _, r := range append(append([][2]string{}, imageRefs...), objectRefs...) {
		out = append(out, r[0]+"."+r[1])
	}
	return out
}
