package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // the size of a picture made here
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
)

// Pictures, videos and faces of the platform's accounts
// (docs/OPS_API_DESIGN.md YY14, YY35, YY43–YY45): a picture sent here is
// drawn again (its location and whatever else it carried left behind, at
// most 1,600 pixels a side, a JPEG of at most 1 MB); one given as a link is
// fetched only from the sites of a source that may be pulled from; a video
// goes the plaza's long videos' way, as one of the account's, with the
// platform's own day; its converting waits behind the customers' and the
// stores'.

// opsPhotosPerHour: an account's pictures an hour (a customer's are 60)
const opsPhotosPerHour = 300

var (
	errOpsPicture         = Err(http.StatusUnprocessableEntity, "PICTURE_BAD", "not a picture of at most 10 MB (JPEG, PNG, WebP or GIF)")
	errOpsMediaVideoLater = OpenFieldError("publish_at",
		"a post with a video goes out when its video is made: no publish_at, spread or a batch's publish_at")
)

func errOpsMediaNotAllowed(i int, link string) *Error {
	return ErrD(http.StatusUnprocessableEntity, "MEDIA_NOT_ALLOWED",
		"a picture from another site only from the sites of the post's source, registered as one to pull from (YY43)",
		map[string]any{"field": fmt.Sprintf("media[%d]", i), "url": link})
}

// OpsMediaIn is a picture of a post (an address POST /ops/v1/photos gave,
// or a link on a source's site) or its one video (video_id, a cover of the
// account's pictures).
type OpsMediaIn struct {
	URL     string `json:"url,omitempty"`
	VideoID int64  `json:"video_id,omitempty"`
	Cover   string `json:"cover,omitempty"`
}

// cleanMedia checks the pictures and the video of a post as written.
func (in *OpsPostIn) cleanMedia() error {
	if len(in.Media) > postImagesMax {
		return OpenFieldError("media", "at most 9 pictures, or one video")
	}
	videos := 0
	for i := range in.Media {
		m := &in.Media[i]
		m.URL, m.Cover = strings.TrimSpace(m.URL), strings.TrimSpace(m.Cover)
		switch {
		case m.VideoID > 0 && m.URL == "":
			videos++
		case m.VideoID == 0 && m.URL != "" && m.Cover == "" && len(m.URL) <= 1000:
		default:
			return OpenFieldError(fmt.Sprintf("media[%d]", i), `{"url": …} for a picture, {"video_id": …} for the video`)
		}
	}
	if videos > 0 && len(in.Media) > 1 {
		return OpenFieldError("media", "a video alone, with no pictures")
	}
	if videos > 0 && in.PublishAt != nil {
		return errOpsMediaVideoLater
	}
	return nil
}

// opsPicture draws a picture sent or fetched again as a JPEG.
func (a *App) opsPicture(ctx context.Context, body []byte) (*media.Picture, error) {
	draw, cancel := context.WithTimeout(ctx, imageDrawWait)
	defer cancel()
	pic, err := a.media.Picture(draw, body)
	if err != nil {
		if media.AsError(err) != nil || draw.Err() != nil && ctx.Err() == nil {
			return nil, errOpsPicture
		}
		return nil, wrap("an account's picture", err)
	}
	return pic, nil
}

// OpsSavePhoto keeps a picture for an account's posts: POST /ops/v1/photos?as=.
func (a *App) OpsSavePhoto(ctx context.Context, key *OpsKey, accountID int64, body []byte) (*PostPhoto, error) {
	o, _, err := a.opsWriter(ctx, a.DB, key, accountID)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 || len(body) > media.PictureInMax {
		return nil, errOpsPicture
	}
	pic, err := a.opsPicture(ctx, body)
	if err != nil {
		return nil, err
	}
	p, err := a.savePostPhoto(ctx, o.ID, Upload{Data: pic.Data, By: UploadActor{Type: "customer", ID: o.ID}}, pic.W, pic.H, opsPhotosPerHour)
	if err != nil {
		return nil, err
	}
	return p, opsLog(ctx, a.DB, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "photo.upload", Kind: "photo", PlazaID: o.PlazaID,
		Detail: map[string]any{"url": p.URL, "w": p.W, "h": p.H}})
}

// OpsSaveAvatar gives an account its face (YY14: a drawing, an icon or the
// platform's own photograph; never a person's, nor one the AI made of one).
func (a *App) OpsSaveAvatar(ctx context.Context, key *OpsKey, accountID int64, body []byte) (*OpsAccount, error) {
	o, _, err := a.opsWriter(ctx, a.DB, key, accountID)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 || len(body) > media.PictureInMax {
		return nil, errOpsPicture
	}
	pic, err := a.opsPicture(ctx, body)
	if err != nil {
		return nil, err
	}
	data := pic.Data
	if len(data) > ProofMaxBytes {
		small, err := media.Small(ctx, data)
		if err != nil || small == nil || len(small) > ProofMaxBytes {
			return nil, errOpsPicture
		}
		data = small
	}
	if _, err := a.SaveAvatar(ctx, o.ID, &Upload{Data: data, By: UploadActor{Type: "customer", ID: o.ID}}); err != nil {
		return nil, err
	}
	if err := opsLog(ctx, a.DB, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "account.avatar", Kind: "account", ObjectID: o.ID}); err != nil {
		return nil, err
	}
	return a.OpsAccountOf(ctx, key, o.ID)
}

// opsMedia makes the pictures and the video of a post its customer's way:
// the account's own pictures as they are, a link on a source's site
// fetched and kept as one of them (fetch false: only checked, for
// validate_only). tokens are the pictures, as the same ones are found.
func (a *App) opsMedia(ctx context.Context, h *opsPostHook, in []OpsMediaIn, fetch bool) ([]PostPhoto, *PostMedia, []string, error) {
	var photos []PostPhoto
	var tokens []string
	for i, m := range in {
		if m.VideoID > 0 {
			return nil, &PostMedia{T: "video", Video: m.VideoID, Poster: m.Cover}, nil, nil
		}
		if t := postPhotoRe.FindStringSubmatch(m.URL); t != nil {
			var w, hh int
			err := a.DB.QueryRow(ctx, `SELECT w, h FROM post_photos WHERE token=$1 AND customer_id=$2`, t[1], h.account.ID).Scan(&w, &hh)
			if isNoRows(err) {
				return nil, nil, nil, OpenFieldError(fmt.Sprintf("media[%d]", i), "a picture this account sent with POST /ops/v1/photos")
			}
			if err != nil {
				return nil, nil, nil, err
			}
			photos, tokens = append(photos, PostPhoto{URL: m.URL, W: w, H: hh}), append(tokens, t[1])
			continue
		}
		if !h.src.pullsFrom(m.URL, a.ImageLinkLocal) {
			return nil, nil, nil, errOpsMediaNotAllowed(i, m.URL)
		}
		if !fetch {
			photos = append(photos, PostPhoto{URL: m.URL}) // checked only: it counts all the same
			continue
		}
		client := a.imageLinkClient()
		// every hop on the source's own sites: a page of theirs that sends
		// elsewhere had anyone's picture under their name (YY43; review bea0966
		// B54a-16)
		hop := client.CheckRedirect
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if !h.src.pullsFrom(req.URL.String(), a.ImageLinkLocal) {
				return errors.New("redirected away from the source's sites")
			}
			return hop(req, via)
		}
		data, err := a.fetchImageLink(ctx, client, m.URL)
		client.CloseIdleConnections()
		if err != nil {
			return nil, nil, nil, err
		}
		w, hh := 0, 0
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			w, hh = cfg.Width, cfg.Height
		}
		p, err := a.savePostPhoto(ctx, h.account.ID, Upload{Data: data, By: UploadActor{Type: "customer", ID: h.account.ID}}, w, hh, opsPhotosPerHour)
		if err != nil {
			return nil, nil, nil, err
		}
		t := postPhotoRe.FindStringSubmatch(p.URL)
		photos = append(photos, *p)
		if t != nil {
			tokens = append(tokens, t[1])
		}
	}
	return photos, nil, tokens, nil
}

// opsSamePhoto refuses a picture anyone put in the plaza within the year
// (YY42, YY93): the same one, shrunk or saved again.
func opsSamePhoto(ctx context.Context, q Querier, tokens []string) error {
	if len(tokens) == 0 {
		return nil
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT p.id FROM posts p CROSS JOIN LATERAL jsonb_array_elements(p.media) e
		JOIN post_photos o ON o.token = substr(e->>'url', length($3) + 1) AND o.hash IS NOT NULL
		JOIN post_photos m ON m.token = ANY($1) AND m.hash IS NOT NULL AND bit_count((o.hash # m.hash)::bit(64)) <= $2
		WHERE p.created_at > now() - make_interval(days => $4) AND p.status NOT IN ('deleted') AND jsonb_typeof(p.media) = 'array'
			AND left(e->>'url', length($3)) = $3
		ORDER BY p.id DESC LIMIT 1`, tokens, photoSameBits, imagePath, opsSeenDays).Scan(&id)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return errOpsDuplicate("photo", "post", id)
}

// ---- videos (YY44, YY45) ----

// OpsVideoIn is a video written down before its first piece: whose, and
// the file (route copy: already MP4, H.264, AAC, 1080p at most, joined as
// it is; raw: converted here, after the customers' and the stores').
type OpsVideoIn struct {
	As int64 `json:"as"`
	VideoIn
}

func errOpsVideoDay(limit string, mins int) *Error {
	return ErrD(http.StatusTooManyRequests, "VIDEO_DAY_FULL", "the platform's accounts have sent all the video they may today",
		map[string]any{"limit": limit, "max": mins})
}

// opsVideosToday are the minutes of video the accounts sent in the last 24
// hours, and of those converted here.
func opsVideosToday(ctx context.Context, q Querier) (secs, raw float64, err error) {
	err = q.QueryRow(ctx, `SELECT coalesce(sum(v.secs), 0), coalesce(sum(v.secs) FILTER (WHERE v.route = 'raw'), 0)
		FROM videos v JOIN customers c ON c.id = v.actor_id AND c.ops_at IS NOT NULL
		WHERE v.actor_type = 'customer' AND v.use = 'post' AND v.state <> 'failed' AND v.created_at > now() - interval '1 day'`).Scan(&secs, &raw)
	return
}

// OpsBeginVideo writes an account's video down: POST /ops/v1/videos.
func (a *App) OpsBeginVideo(ctx context.Context, key *OpsKey, in OpsVideoIn) (*VideoView, error) {
	o, rules, err := a.opsWriter(ctx, a.DB, key, in.As)
	if err != nil {
		return nil, err
	}
	if in.Route != "copy" && in.Route != "raw" {
		return nil, OpenFieldError("route", "copy (MP4, H.264, AAC, 1080p at most: joined as it is) or raw (converted here)")
	}
	in.PlazaID = o.PlazaID
	v, err := a.beginVideo(ctx, UploadActor{Type: "customer", ID: o.ID}, in.VideoIn, videoBegin{use: "post"}, func(tx pgx.Tx) error {
		if err := lockWriter(ctx, tx, o.ID); err != nil {
			return err
		}
		// the platform's day, one at a time
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_videos'))`)
		return err
	}, func(tx pgx.Tx, r VideoRules) (videoDay, error) {
		w, crules, err := a.mayWrite(ctx, tx, o.ID, "video", 0)
		if err != nil {
			return videoDay{}, err
		}
		p, err := videoPlaza(ctx, tx, o.ID, o.PlazaID)
		if err != nil {
			return videoDay{}, err
		}
		why, until, err := customerVideoWhy(ctx, tx, crules, w, o.ID, p)
		if err != nil {
			return videoDay{}, err
		}
		if why != "" {
			return videoDay{}, errVideoWhy(why, until)
		}
		secs, raw, err := opsVideosToday(ctx, tx)
		if err != nil {
			return videoDay{}, err
		}
		long := in.End - in.Start
		if secs+long > float64(rules.VideoMins*60)+1 {
			return videoDay{}, errOpsVideoDay("video_mins", rules.VideoMins)
		}
		if in.Route == "raw" && raw+long > float64(rules.RenderMins*60)+1 {
			return videoDay{}, errOpsVideoDay("render_mins", rules.RenderMins)
		}
		return videoDay{count: rules.VideoDay, mins: r.MaxMins * rules.VideoDay}, nil
	})
	if err != nil {
		return nil, err
	}
	return v, opsLog(ctx, a.DB, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "video.begin", Kind: "video", ObjectID: v.ID, PlazaID: o.PlazaID,
		Detail: map[string]any{"route": in.Route, "secs": in.End - in.Start}})
}

// OpsVideoActor is who sends a video of an account the key writes as.
func (a *App) OpsVideoActor(ctx context.Context, key *OpsKey, id int64) (UploadActor, error) {
	var accountID int64
	err := a.DB.QueryRow(ctx, `SELECT v.actor_id FROM videos v JOIN customers c ON c.id = v.actor_id AND c.ops_at IS NOT NULL
		WHERE v.id = $1 AND v.actor_type = 'customer' AND v.use = 'post'`, id).Scan(&accountID)
	if isNoRows(err) {
		return UploadActor{}, errVideoNotFound
	}
	if err != nil {
		return UploadActor{}, err
	}
	o, err := opsAccountByID(ctx, a.DB, accountID, false)
	if err != nil {
		return UploadActor{}, err
	}
	if !key.reaches(o.ID, o.PlazaID) {
		return UploadActor{}, errVideoNotFound
	}
	return UploadActor{Type: "customer", ID: o.ID}, nil
}

// opsVideoJob: a video of an account is converted after everyone else's
// (YY44: the low lane).
func opsVideoJob(ctx context.Context, q Querier, v *video) bool {
	if v.actorType != "customer" || v.use != "post" {
		return false
	}
	var ops bool
	_ = q.QueryRow(ctx, `SELECT ops_at IS NOT NULL FROM customers WHERE id=$1`, v.actorID).Scan(&ops)
	return ops
}
