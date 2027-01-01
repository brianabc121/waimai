package app

import (
	"bytes"
	"context"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The videos of the chats (docs/CHAT_VIDEO_DESIGN.md). They go the way of
// a post's long video (videos.go, videos_make.go): made to one format on the
// phone, sent a minute at a time, joined by the media worker. What differs:
// each piece comes through this server and is sealed before it is kept
// (SEC-7: the bucket holds no file of a conversation as it was sent); the
// video is kept sealed with the conversation's files (chat_media, or
// rider_media for the rider chat) and read through here; and the server
// sends it into the conversation for its sender, through that chat's own
// sending, so that whatever stops a message stops it too. Without an object
// store a video of a minute is kept in the database (Q10).
//
// The first part has the chats that took short videos already: a store's
// chat, the platform's support and the rider chat (§17). The second has the
// conversations of two people (videos_deal.go): a private chat of two group
// mates, a listing's and an application's; and the groups (videos_group.go):
// a store's customer group and a group customers made, whose videos the
// model looks at before they go (先看画面).

// chatVideoKinds are the chats a video goes into: a store and its customer,
// the platform's support (with a customer or a store), the rider chat, the
// three kinds of deal_threads (member, listing, application), and the two
// kinds of groups (fan: a store's; own: one customers made).
var chatVideoKinds = []string{"store", "support", "rider", "member", "listing", "application", "fan", "own"}

const (
	// chatVideoDayCount: a chat counts minutes a day, not videos (§12)
	chatVideoDayCount = 1000
	// chatVideoNewDays: a customer is new this many days after signing up
	chatVideoNewDays = 7
	// chatPlainRawBytes: without an object store, the largest file sent as
	// it is (two slices) for a video of a minute
	chatPlainRawBytes = 2 * media.SliceBytes
)

// ChatVideoKind is what one kind of chat takes.
type ChatVideoKind struct {
	On      bool `json:"on"`
	MaxMins int  `json:"max_mins"`
	// Blur: a video comes covered to one who never wrote to its sender, and
	// shows when they tap it (陌生人先模糊, §11); a conversation of two people
	Blur bool `json:"blur"`
	// Look: the model looks at a frame every 10 seconds of a customer's
	// video before it goes (先看画面, §11), while the community's AI review
	// is on; a group
	Look bool `json:"look"`
}

// ChatVideoRules are the platform's numbers of the chats' videos (§12, §13).
type ChatVideoRules struct {
	// Off: no chat takes a new video (the emergency switch)
	Off   bool                     `json:"off"`
	Kinds map[string]ChatVideoKind `json:"kinds"`
	// KeepDays: a chat's video is kept so long (Q6)
	KeepDays int `json:"keep_days"`
	// minutes a day: a customer, one who signed up in the last 7 days, a
	// store (all its staff), a rider; the platform's support has no limit
	PersonMins int `json:"person_mins"`
	NewMins    int `json:"new_mins"`
	StoreMins  int `json:"store_mins"`
	RiderMins  int `json:"rider_mins"`
	// HourCount: videos an hour from one side of a conversation
	HourCount int `json:"hour_count"`
}

func defaultChatVideoRules() ChatVideoRules {
	kinds := map[string]ChatVideoKind{}
	for _, k := range chatVideoKinds {
		kinds[k] = ChatVideoKind{On: true, MaxMins: media.LongMaxSec / 60, Blur: dealVideoKind(k), Look: groupVideoKind(k)}
	}
	return ChatVideoRules{Kinds: kinds, KeepDays: 90, PersonMins: 60, NewMins: 30, StoreMins: 300, RiderMins: 30, HourCount: 5}
}

func (r ChatVideoRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	for k, v := range r.Kinds {
		if !slices.Contains(chatVideoKinds, k) {
			return ErrValidation("no such kind of chat: " + k)
		}
		if !in(v.MaxMins, 1, media.LongMaxSec/60) {
			return ErrValidation("a chat's video is 1 to 30 minutes at most")
		}
		if v.Blur && !dealVideoKind(k) {
			return ErrValidation("only a conversation of two people covers a stranger's video")
		}
		if v.Look && !groupVideoKind(k) {
			return ErrValidation("only a group's videos are looked at before they go")
		}
	}
	switch {
	case !in(r.KeepDays, 7, 365):
		return ErrValidation("a chat's video is kept 7 to 365 days")
	case !in(r.PersonMins, 0, 3000) || !in(r.NewMins, 0, 3000) || !in(r.StoreMins, 0, 30000) || !in(r.RiderMins, 0, 3000):
		return ErrValidation("0 to 3000 minutes a day (a store: 30000)")
	case !in(r.HourCount, 1, 100):
		return ErrValidation("1 to 100 videos an hour in a conversation")
	}
	return nil
}

// kind is what a kind of chat takes; one the rules do not name takes nothing.
func (r ChatVideoRules) kind(k string) ChatVideoKind { return r.Kinds[k] }

// ChatVideoTo is where a chat's video goes, as the address and the sign-in
// say: the page that begins it was let into the conversation already.
type ChatVideoTo struct {
	// Kind: store, support, rider; member, listing, application
	Kind string
	// By sends it; Staff writes for a store or for the platform
	By    UploadActor
	Staff *ChatStaff
	// a store's chat and the support: the conversation as ChatSend has it
	Self, Peer string
	// the rider chat: who of its two sides sends, about which order
	Rider RiderChatViewer
	Order int64
	// a conversation of two people: who of its sides sends, in which
	Deal   DealParty
	Thread int64
	// a group: which (By says who: a member, or the store's staff of its
	// customer group, Staff their name, User their sign-in)
	Group int64
	User  *User
}

// ChatVideoKindOf is the kind of chat of a conversation of ChatSend.
func ChatVideoKindOf(self, peer string) string {
	if c, err := convOf(self, peer); err == nil && c.support {
		return "support"
	}
	return "store"
}

// chatVideoConv is where a chat's video goes, kept with it for the server
// to send it.
type chatVideoConv struct {
	Kind string `json:"kind"`
	// Key: the conversation and its side, as the videos of an hour are counted
	Key     string `json:"key"`
	Self    string `json:"self,omitempty"`
	Peer    string `json:"peer,omitempty"`
	StaffID int64  `json:"staff_id,omitempty"`
	Staff   string `json:"staff,omitempty"`
	Brand   int64  `json:"brand,omitempty"`
	// Branch: the store whose conversation it is, its files counted to (0: none)
	Branch   int64  `json:"branch,omitempty"`
	Order    int64  `json:"order,omitempty"`
	OrderNo  string `json:"order_no,omitempty"`
	Customer int64  `json:"customer,omitempty"`
	Rider    int64  `json:"rider,omitempty"`
	// a conversation of two people (deal_threads), and the member of a
	// store's staff who sends for it
	Thread int64 `json:"thread,omitempty"`
	User   int64 `json:"user,omitempty"`
	// a group
	Group    int64  `json:"group,omitempty"`
	ClientID string `json:"client_id"`
	Reply    string `json:"reply,omitempty"`
}

// ChatVideoIn begins a chat's video: the video, and the message it goes in.
type ChatVideoIn struct {
	VideoIn
	// ClientID is the page's own id of the message, Reply the message it quotes
	ClientID string `json:"client_id"`
	Reply    string `json:"reply"`
	// Brand: the store's brand it writes as (docs/MULTI_BRAND_DESIGN.md)
	Brand int64 `json:"brand"`
}

// ChatVideoPlace is where a chat's video goes and how far its message is,
// as its sender's page knows them.
type ChatVideoPlace struct {
	Kind string `json:"kind"`
	// Peer: the other side, as the sender's page names it; Order the rider
	// chat's order, OrderNo its number
	Peer    string `json:"peer,omitempty"`
	Order   int64  `json:"order,omitempty"`
	OrderNo string `json:"order_no,omitempty"`
	// ClientID: the page's id of its message; Asked: "send" was pressed
	ClientID string `json:"client_id"`
	Asked    bool   `json:"asked"`
	// Message: the message it went in, once it went
	Message string `json:"message,omitempty"`
	// Why: the conversation would not take it (its error "refused"): what it said
	Why string `json:"why,omitempty"`
}

func (v *video) place() *ChatVideoPlace {
	c := v.conv
	out := &ChatVideoPlace{Kind: c.Kind, Peer: c.Peer, Order: c.Order, OrderNo: c.OrderNo, ClientID: c.ClientID, Asked: v.asked}
	if v.message != nil {
		out.Message = *v.message
	}
	if v.fault == "refused" {
		out.Why = v.detail
	}
	return out
}

var (
	errChatVideoOff = Err(http.StatusForbidden, "CHAT_VIDEO_OFF", "videos cannot be sent in this chat for now")
	errChatVideoFew = Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many videos in this conversation, wait a while")
)

// chatConv works out where a video goes, and checks the conversation can
// take one: the rest is checked when it is sent.
func (a *App) chatConv(ctx context.Context, tx pgx.Tx, to ChatVideoTo, in ChatVideoIn) (*chatVideoConv, error) {
	c := &chatVideoConv{Kind: to.Kind, ClientID: in.ClientID, Reply: in.Reply}
	if c.ClientID == "" {
		c.ClientID = "v" + newUploadToken()[:20]
	}
	if !clientIDOK.MatchString(c.ClientID) {
		return nil, ErrValidation("bad client id")
	}
	if to.Staff != nil {
		c.StaffID, c.Staff = to.Staff.ID, to.Staff.Name
	}
	if dealVideoKind(to.Kind) {
		return c, a.dealVideoConv(ctx, tx, to, c)
	}
	if groupVideoKind(to.Kind) {
		return c, a.groupVideoConv(ctx, tx, to, c)
	}
	if to.Kind == "rider" {
		if c.Reply != "" {
			if _, err := strconv.ParseInt(c.Reply, 10, 64); err != nil {
				return nil, ErrValidation("bad reply")
			}
		}
		if _, err := a.riderChatWritable(ctx, tx, to.Rider, to.Order); err != nil {
			return nil, err
		}
		c.Order, c.Customer, c.Rider = to.Order, to.Rider.CustomerID, to.Rider.RiderID
		c.Key = riderVideoKey(to)
		err := tx.QueryRow(ctx, `SELECT branch_id, order_no FROM orders WHERE id=$1`, to.Order).Scan(&c.Branch, &c.OrderNo)
		return c, err
	}
	if c.Reply != "" && !msgIDOK.MatchString(c.Reply) {
		return nil, ErrValidation("bad reply")
	}
	conv, err := convOf(to.Self, to.Peer)
	if err != nil {
		return nil, err
	}
	if conv.support != (to.Kind == "support") {
		return nil, ErrNotFound
	}
	c.Self, c.Peer, c.Key, c.Branch = to.Self, to.Peer, to.Self+">"+to.Peer, conv.branchID
	if in.Brand > 0 {
		c.Brand = in.Brand
	}
	// a conversation that can be, as for a voice message (chat_media.go)
	var ok bool
	switch k, id := imParty(to.Self); {
	case conv.support && k == "platform":
		if _, _, err := a.supportParty(ctx, conv.party); err != nil {
			return nil, err
		}
		if pk, pid := imParty(conv.party); pk == "desk" {
			c.Branch = pid
		}
		ok = true
	case conv.support:
		if k == "desk" {
			c.Branch = id
		}
		ok = true
	case k == "store":
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_threads WHERE branch_id=$1 AND customer_id=$2)`, conv.branchID, conv.customerID).Scan(&ok)
	default:
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL AND chat_enabled)`, conv.branchID).Scan(&ok)
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return c, nil
}

// chatVideoDay is what a day takes of who sends (§12): minutes, as many
// videos as they like within them.
func chatVideoDay(ctx context.Context, q Querier, r ChatVideoRules, by UploadActor) (videoDay, error) {
	switch by.Type {
	case "admin":
		return videoDay{chatVideoDayCount, math.MaxInt32 / 60}, nil
	case "staff":
		return videoDay{chatVideoDayCount, r.StoreMins}, nil
	case "rider":
		return videoDay{chatVideoDayCount, r.RiderMins}, nil
	}
	var fresh bool
	err := q.QueryRow(ctx, `SELECT created_at > now() - make_interval(days => $2) FROM customers WHERE id=$1`, by.ID, chatVideoNewDays).Scan(&fresh)
	if isNoRows(err) {
		return videoDay{}, ErrNotFound
	}
	if fresh {
		return videoDay{chatVideoDayCount, r.NewMins}, err
	}
	return videoDay{chatVideoDayCount, r.PersonMins}, err
}

// chatVideosHour counts the videos of a conversation's side in the last
// hour, those that did not go left out.
func chatVideosHour(ctx context.Context, q Querier, key string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM videos WHERE use='chat' AND conv->>'key' = $1 AND state <> 'failed'
		AND created_at > now() - interval '1 hour'`, key).Scan(&n)
	return n, err
}

// BeginChatVideo writes a chat's video down before its first piece is
// sent; it may be begun while its sender still looks at it, and goes once
// they press "send" (FinishVideo).
func (a *App) BeginChatVideo(ctx context.Context, to ChatVideoTo, in ChatVideoIn) (*VideoView, error) {
	rules, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	k := rules.Chat.kind(to.Kind)
	if !k.On {
		return nil, errChatVideoOff
	}
	b := videoBegin{use: "chat", maxMins: k.MaxMins, conv: &chatVideoConv{}}
	return a.beginVideo(ctx, to.By, in.VideoIn, b, func(tx pgx.Tx) error {
		// the conversation, before anything else
		c, err := a.chatConv(ctx, tx, to, in)
		if err != nil {
			return err
		}
		*b.conv = *c
		// what is counted for a conversation, and for a store, is counted for
		// all its staff: they begin one after the other (review d70f746 B49-17)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('chat videos:' || $1::text))`, c.Key); err != nil {
			return err
		}
		if to.By.Branch != 0 {
			_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('chat videos of:' || ($1::bigint)::text))`, to.By.Branch)
		}
		return err
	}, func(tx pgx.Tx, r VideoRules) (videoDay, error) {
		n, err := chatVideosHour(ctx, tx, b.conv.Key)
		if err != nil {
			return videoDay{}, err
		}
		if n >= r.Chat.HourCount {
			return videoDay{}, errChatVideoFew
		}
		return chatVideoDay(ctx, tx, r.Chat, to.By)
	})
}

// plainChat: without an object store a chat's video is a minute at most,
// in one piece of a minute or two slices of the file as it is (Q10).
func (in *VideoIn) plainChat() error {
	if in.End-in.Start > VideoPlainSecs+1 {
		e := Err(http.StatusUnprocessableEntity, "VIDEO_LONG", "without the platform's file storage a video is a minute at most")
		e.Details = map[string]any{"mins": 1, "plain": true}
		return e
	}
	if in.Route != "local" && in.Source.Size > chatPlainRawBytes {
		e := Err(http.StatusRequestEntityTooLarge, "VIDEO_BIG", "without the platform's file storage a file sent as it is is 64 MB at most")
		e.Details = map[string]any{"mb": chatPlainRawBytes >> 20, "plain": true}
		return e
	}
	return nil
}

// ChatVideoRoom is what a side of a conversation may send, and its videos
// there that are not in it.
type ChatVideoRoom struct {
	VideoRoom
	// Plain: there is no object store: a minute at most, kept in the database
	Plain bool `json:"plain,omitempty"`
	// HourLeft: videos this side may still send here this hour
	HourLeft int `json:"hour_left"`
	// Mine: the sender's own videos of this conversation of the last day
	// that are not in it: on their way, or that did not go (with why) until
	// put away
	Mine []VideoView `json:"mine"`
}

// chatVideoKey is the side of a conversation as its videos are kept under
// (chatConv), whether or not anything may be written there now.
func (a *App) chatVideoKey(ctx context.Context, tx pgx.Tx, to ChatVideoTo) (string, error) {
	switch {
	case dealVideoKind(to.Kind):
		t, err := loadDealThread(ctx, tx, to.Thread, false)
		if err != nil {
			return "", err
		}
		// a home's conversation is of kind house, and its videos go by a
		// listing's rules (review bea0966 B49-6)
		if dealVideoFamily(t.Kind) != to.Kind || !t.belongs(to.Deal) {
			return "", errDealNotFound
		}
		return dealVideoKey(t, to.Deal), nil
	case groupVideoKind(to.Kind):
		return groupVideoKey(to), nil
	case to.Kind == "rider":
		return riderVideoKey(to), nil
	}
	return to.Self + ">" + to.Peer, nil
}

func riderVideoKey(to ChatVideoTo) string {
	return "r" + idStr(to.Order) + ":" + to.Rider.side()
}

// ChatVideoRoomOf answers what the side of a conversation may send now.
func (a *App) ChatVideoRoomOf(ctx context.Context, to ChatVideoTo) (*ChatVideoRoom, error) {
	r, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	// shut: nothing may be written there now (the conversation is closed,
	// somebody blocked somebody). That is often why a video did not go, and
	// its sender still finds it, and why (review d70f746 B49-12)
	var shut *Error
	var key string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		c, err := a.chatConv(ctx, tx, to, ChatVideoIn{ClientID: "x"})
		if err == nil {
			key = c.Key
		}
		return err
	})
	if errors.As(err, &shut) && shut.Status < http.StatusInternalServerError {
		// the day's messages used up is not the conversation closed: it is
		// said, with the number, once a video is begun (review 1184f67 B46-4)
		if shut.Code == "DAILY_LIMIT" {
			shut = nil
		}
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			var err error
			key, err = a.chatVideoKey(ctx, tx, to)
			return err
		})
	}
	if err != nil {
		return nil, err
	}
	day, err := chatVideoDay(ctx, a.DB, r.Chat, to.By)
	if err != nil {
		return nil, err
	}
	n, secs, err := videosToday(ctx, a.DB, to.By, "chat")
	if err != nil {
		return nil, err
	}
	hour, err := chatVideosHour(ctx, a.DB, key)
	if err != nil {
		return nil, err
	}
	k := r.Chat.kind(to.Kind)
	plain := a.uploadStore() == nil
	out := &ChatVideoRoom{Plain: plain, HourLeft: max(0, r.Chat.HourCount-hour), Mine: []VideoView{},
		VideoRoom: VideoRoom{On: true, PlainSecs: VideoPlainSecs, Off: r.Off || r.Chat.Off || !k.On || shut != nil, MaxSecs: k.MaxMins * 60, Side: r.Side, FPS: r.FPS,
			Kbps: r.Kbps, RawBytes: int64(r.RawGB) << 30, SegSecs: videoSegSecs, SegBytes: media.SegMaxBytes, SliceBytes: media.SliceBytes,
			Day: day.count, LeftDay: max(0, day.count-n), DaySecs: day.mins * 60, LeftSecs: max(0, day.mins*60-int(math.Ceil(secs)))}}
	if to.By.Type == "admin" {
		out.DaySecs = 0 // no limit
	}
	if plain {
		out.MaxSecs, out.RawBytes = min(out.MaxSecs, VideoPlainSecs), chatPlainRawBytes
	}
	// the one this person has on its way, wherever it goes
	v, err := scanVideo(a.DB.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE actor_type=$1 AND actor_id=$2 AND use='chat'
		AND state='uploading' AND created_at > now() - make_interval(hours => $3)`, to.By.Type, to.By.ID, videoSendHours))
	switch {
	case err == nil:
		if out.Open, err = a.videoView(ctx, a.DB, v, to.By); err != nil {
			return nil, err
		}
	case err != errVideoNotFound:
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+videoCols+` FROM videos WHERE use='chat' AND conv->>'key' = $1 AND actor_type=$2 AND actor_id=$3
		AND created_at > now() - make_interval(hours => $4) AND state <> 'ready' AND put_away_at IS NULL AND error <> 'cancelled'
		AND (state <> 'uploading' OR asked_at IS NOT NULL) ORDER BY id LIMIT 20`, key, to.By.Type, to.By.ID, videoSendHours)
	if err != nil {
		return nil, err
	}
	mine, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*video, error) { return scanVideo(r) })
	if err != nil {
		return nil, err
	}
	if shut != nil && len(mine) == 0 {
		return nil, shut
	}
	for _, v := range mine {
		view, err := a.videoView(ctx, a.DB, v, to.By)
		if err != nil {
			return nil, err
		}
		out.Mine = append(out.Mine, *view)
	}
	return out, nil
}

// ---- the pieces, sealed on their way ----

// partWhat names a piece of a chat's video, as its seal binds it.
func (v *video) partWhat(n int) string {
	return fileWhat("videos", "part", v.token+"/"+strconv.Itoa(n))
}

// putChatPart seals a piece of a chat's video as it comes and keeps it: in
// the private bucket when there is one, else in the database (a minute at
// most there).
func (a *App) putChatPart(ctx context.Context, v *video, p VideoPart, body io.Reader) error {
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return err
	}
	what := v.partWhat(p.N)
	if store := a.uploadStore(); store != nil {
		r := newSealing(k, what, io.LimitReader(body, p.Size), p.Size)
		if err := store.PutReader(ctx, storage.Private, v.partKey(p.N), sealedMime, "", r, sealedFileSize(p.Size)); err != nil {
			return wrap("store piece", err)
		}
		return a.partHere(ctx, v.id, p.N, v.route)
	}
	plain, err := io.ReadAll(io.LimitReader(body, p.Size+1))
	if err != nil {
		return err
	}
	if int64(len(plain)) != p.Size {
		return ErrValidation("a piece of the video has the wrong size")
	}
	if _, err := a.DB.Exec(ctx, `UPDATE video_parts p SET content=$3 FROM videos v WHERE v.id = p.video_id AND v.route=$4 AND v.state='uploading'
		AND p.video_id=$1 AND p.n=$2`, v.id, p.N, k.seal(what, plain), v.route); err != nil {
		return err
	}
	return a.partHere(ctx, v.id, p.N, v.route)
}

// chatPieces are the pieces of a chat's video, opened as they are read.
func (a *App) chatPieces(ctx context.Context, v *video) ([]media.Piece, error) {
	var pieces []media.Piece
	err := rowsEach(ctx, a.DB, `SELECT n, size, content IS NOT NULL FROM video_parts WHERE video_id=$1 ORDER BY n`, []any{v.id}, func(r pgx.Rows) error {
		var n int
		var here bool
		p := media.Piece{}
		if err := r.Scan(&n, &p.Size, &here); err != nil {
			return err
		}
		what, size := v.partWhat(n), p.Size
		p.Open = func() (io.ReadCloser, error) {
			if here {
				var sealed []byte
				if err := a.DB.QueryRow(ctx, `SELECT content FROM video_parts WHERE video_id=$1 AND n=$2`, v.id, n).Scan(&sealed); err != nil {
					return nil, err
				}
				plain, err := a.openFile(ctx, what, sealed)
				return io.NopCloser(bytes.NewReader(plain)), err
			}
			store := a.objects()
			if store == nil {
				return nil, fmt.Errorf("video %d: the object store is not set up", v.id)
			}
			rc, err := store.Open(ctx, storage.Private, v.partKey(n))
			if err != nil {
				return nil, err
			}
			u, err := a.newUnsealing(ctx, what, rc, size)
			if err != nil {
				rc.Close()
				return nil, err
			}
			return u, nil
		}
		pieces = append(pieces, p)
		return nil
	})
	return pieces, err
}

// sealing seals a file of a known size as it is read: what keepChatFile
// does at once, for a file too large to hold (file_seal.go).
type sealing struct {
	k     fileKey
	what  string
	r     io.Reader
	size  int64
	i, n  int64
	head  bool
	plain []byte
	buf   []byte
	out   []byte // sealed, not read yet
}

func newSealing(k fileKey, what string, r io.Reader, size int64) *sealing {
	return &sealing{k: k, what: what, r: r, size: size, n: filePieces(size), plain: make([]byte, filePiece)}
}

func (s *sealing) Read(p []byte) (int, error) {
	for len(s.out) == 0 {
		switch {
		case !s.head:
			s.head = true
			s.buf = append(s.buf[:0], fileSealV1, 0, 0, 0, 0)
			binary.BigEndian.PutUint32(s.buf[1:fileHead], uint32(s.k.id)) // #nosec G115 -- a key's number
			s.out = s.buf
		case s.i >= s.n:
			return 0, io.EOF
		default:
			l := min(filePiece, s.size-s.i*filePiece)
			if _, err := io.ReadFull(s.r, s.plain[:l]); err != nil {
				if err == io.EOF {
					err = io.ErrUnexpectedEOF
				}
				return 0, err
			}
			nonce := randomBytes(s.k.aead.NonceSize())
			s.buf = append(s.buf[:0], nonce...)
			s.buf = s.k.aead.Seal(s.buf, nonce, s.plain[:l], pieceAAD(s.what, s.i, s.i == s.n-1))
			s.out = s.buf
			s.i++
		}
	}
	k := copy(p, s.out)
	s.out = s.out[k:]
	return k, nil
}

// unsealing opens a sealed file of a known size as it is read, from the start.
type unsealing struct {
	rc   io.ReadCloser
	aead cipher.AEAD
	what string
	size int64
	i, n int64
	in   []byte
	out  []byte
	left []byte // opened, not read yet
}

// newUnsealing reads a sealed file of size bytes as it was (size: before it
// was sealed).
func (a *App) newUnsealing(ctx context.Context, what string, rc io.ReadCloser, size int64) (*unsealing, error) {
	head := make([]byte, fileHead)
	if _, err := io.ReadFull(rc, head); err != nil {
		return nil, err
	}
	if head[0] != fileSealV1 {
		return nil, errNotSealedFile
	}
	aead, err := a.openKey(ctx, int32(binary.BigEndian.Uint32(head[1:]))) // #nosec G115 -- a key's number
	if err != nil {
		return nil, err
	}
	return &unsealing{rc: rc, aead: aead, what: what, size: size, n: filePieces(size), in: make([]byte, filePiece+filePieceOver)}, nil
}

func (u *unsealing) Read(p []byte) (int, error) {
	for len(u.left) == 0 {
		if u.i >= u.n {
			return 0, io.EOF
		}
		l := min(filePiece, u.size-u.i*filePiece) + filePieceOver
		if _, err := io.ReadFull(u.rc, u.in[:l]); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		var err error
		if u.out, err = u.aead.Open(u.out[:0], u.in[:12], u.in[12:l], pieceAAD(u.what, u.i, u.i == u.n-1)); err != nil {
			return 0, fmt.Errorf("vault: %s does not open: %w", u.what, err)
		}
		u.left = u.out
		u.i++
	}
	k := copy(p, u.left)
	u.left = u.left[k:]
	return k, nil
}

func (u *unsealing) Close() error { return u.rc.Close() }

// keepSealedFile seals a file of a conversation as it is read and keeps it
// in the private bucket: keepChatFile for a file too large to hold.
func (a *App) keepSealedFile(ctx context.Context, store storage.Store, kind string, by UploadActor, branchID int64, k fileKey, what string,
	r io.Reader, size int64) (string, error) {
	u := uploadKinds[kind]
	token := newUploadToken()
	key := objectKey(kind, u, token, sealedMime)
	sealed := sealedFileSize(size)
	who := by.Type
	if who == "" {
		who = "system"
	}
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, branch_id, actor_type, actor_id, direct, state)
		VALUES ($1,$2,$3,$4,$5,$6,nullif($7,0),$8,nullif($9,0),false,'pending') RETURNING id`,
		token, kind, string(u.bucket), key, sealedMime, sealed, branchID, who, by.ID).Scan(&id); err != nil {
		return "", err
	}
	if err := store.PutReader(ctx, u.bucket, key, sealedMime, cacheOf(u.bucket), newSealing(k, what, r, size), sealed); err != nil {
		return "", wrap("store file", err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE uploads SET state='ready', confirmed_at=now() WHERE id=$1`, id); err != nil {
		return "", err
	}
	return token, nil
}

// ---- made: kept with the conversation's files, and sent ----

// chatVideoMade keeps a chat's video as its conversation keeps its files
// and has its message sent (video_send).
func (a *App) chatVideoMade(ctx context.Context, v *video, state string, out *media.LongVideo) error {
	table, kind := "chat_media", "chat_video"
	if v.conv.Kind == "rider" {
		table, kind = "rider_media", "rider_media"
	}
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return err
	}
	token := hex.EncodeToString(randomBytes(16))
	by := UploadActor{Type: v.actorType, ID: v.actorID, Branch: v.branchID}
	file := &placed{}
	if store := a.uploadStore(); store != nil {
		object, err := a.keepSealedFile(ctx, store, kind, by, v.conv.Branch, k, fileWhat(table, "file", token), out.Body, out.Size)
		if err != nil {
			return a.videoJobError(ctx, v.id, err)
		}
		file.Object = &object
	} else {
		// a minute at most: held, and kept in the database
		plain, err := io.ReadAll(io.LimitReader(out.Body, out.Size+1))
		if err != nil {
			return a.videoJobError(ctx, v.id, err)
		}
		file.Data = k.seal(fileWhat(table, "file", token), plain)
	}
	still, err := a.keepChatFile(ctx, k, kind, Upload{Data: out.Poster, By: by}, v.conv.Branch, fileWhat(table, "poster", token))
	if err != nil {
		return a.videoJobError(ctx, v.id, err)
	}
	sec := int(math.Round(out.Seconds))
	// a group's: what the model says of its frames, before it goes (先看画面)
	said, marks := aiVerdict{Verdict: "off"}, []videoMark{}
	if len(out.Sheets) > 0 {
		said, marks = a.lookAtChatVideo(ctx, v, out)
	}
	mb, _ := json.Marshal(marks)
	made := false
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		made = false
		tag, err := tx.Exec(ctx, `UPDATE videos SET state='sending', ai_verdict=$9, ai_rule=$10, ai_reason=$11, ai_marks=$12, chat_file=$3, size=$4,
				width=$5, height=$6, secs=$7, rendered=$8, made_at=now(), error='', detail='' WHERE id=$1 AND state=$2`,
			v.id, state, token, out.Size, out.Width, out.Height, out.Seconds, out.Rendered, said.Verdict, said.Rule, said.Reason, mb)
		if err != nil || tag.RowsAffected() == 0 {
			return err // given up meanwhile: the files are swept away unused
		}
		made = true
		if table == "rider_media" {
			_, err = tx.Exec(ctx, `INSERT INTO rider_media (token, order_id, sender, kind, mime, size, sec, content, object, poster, poster_object, sealed_key,
					width, height)
				VALUES ($1,$2,$3,'video','video/mp4',$4,$5,$6,$7,$8,$9,$10,$11,$12)`, token, v.conv.Order, v.actorType, out.Size, sec,
				file.Data, file.Object, still.Data, still.Object, k.id, out.Width, out.Height)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content, object, poster, poster_object, sealed_key,
					width, height)
				VALUES ($1,$2,$3,'video','video/mp4',$4,$5,$6,$7,$8,$9,$10,$11,$12)`, token, v.conv.Self, v.conv.Peer, out.Size, sec,
				file.Data, file.Object, still.Data, still.Object, k.id, out.Width, out.Height)
		}
		if err != nil {
			return err
		}
		return enqueue(ctx, tx, "video_send", videoJob{Video: v.id, Chat: true})
	}); err != nil {
		return err
	}
	if made {
		a.dropVideoParts(ctx, v)
	}
	return nil
}

// runVideoSend sends a chat's video into its conversation, for its sender:
// through the chat's own sending, which says no as it would to them (the
// conversation closed, blocked, muted). Sent again, the message is found
// by its id rather than sent twice.
//
// While it goes, "不发了" pressed now waits, and is told that it is in the
// chat already; it was told "done" and the other side got the video all the
// same (review d70f746 B49-11). The two wait for each other by a lock of
// their own (videoGoing), not by the video's row: the message goes through
// another connection, and closing the account, which holds the customer the
// message waits for, wants that row (review bea0966 B49-9: the three of them
// waited for good, where the database sees no deadlock).
func (a *App) runVideoSend(ctx context.Context, id int64) error {
	v, err := a.videoIn(ctx, id, "sending")
	if err != nil || v == nil || v.chatFile == nil {
		return err
	}
	var sendErr error
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		sendErr = nil
		if err := videoGoing(ctx, tx, id); err != nil {
			return err
		}
		var here bool
		if err := tx.QueryRow(ctx, `SELECT state='sending' FROM videos WHERE id=$1`, id).Scan(&here); err != nil || !here {
			return err // called off meanwhile
		}
		msg, err := a.sendChatVideo(ctx, v)
		// what the conversation says no to does not go; asked too fast, it waits
		var e *Error
		if errors.As(err, &e) && e.Status < http.StatusInternalServerError && !videoWaits[e.Code] {
			return failVideo(ctx, tx, id, "refused", e.Code)
		}
		if err != nil {
			sendErr = err
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE videos SET state='ready', ready_at=now(), message=$2, touched_at=now() WHERE id=$1 AND state='sending'`, id, msg)
		return err
	}); err != nil {
		return err
	}
	if sendErr != nil {
		return a.videoJobError(ctx, id, sendErr)
	}
	return nil
}

// videoWaits are the refusals that pass by themselves in a moment: the job
// tries again. Any other is the conversation's answer, a day's messages used
// up or an answer to be waited for among them (review bea0966 B49-5: those
// were tried five times over, and then said to be the server's fault).
var videoWaits = map[string]bool{"TOO_SOON": true, "TOO_FAST": true, "CHAT_TOO_FAST": true}

// videoGoing holds a chat's video while it goes into its conversation, or is
// called off: the first statement of its transaction.
func videoGoing(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('video_going:' || $1::bigint::text, 0))`, id)
	return err
}

// sendChatVideo sends the message of a chat's video, and answers its id.
func (a *App) sendChatVideo(ctx context.Context, v *video) (string, error) {
	c := v.conv
	if dealVideoKind(c.Kind) {
		return a.sendDealVideo(ctx, v)
	}
	if groupVideoKind(c.Kind) {
		return a.sendGroupVideo(ctx, v)
	}
	if c.Kind == "rider" {
		reply, _ := strconv.ParseInt(c.Reply, 10, 64)
		m, err := a.RiderChatSend(ctx, RiderChatViewer{CustomerID: c.Customer, RiderID: c.Rider}, c.Order,
			RiderChatInput{Kind: "video", Token: *v.chatFile, ClientID: c.ClientID, Reply: reply})
		if err != nil {
			return "", err
		}
		return idStr(m.ID), nil
	}
	card, _ := json.Marshal(map[string]string{"t": "video", "token": *v.chatFile})
	var staff *ChatStaff
	if c.StaffID != 0 {
		staff = &ChatStaff{ID: c.StaffID, Name: c.Staff}
	}
	m, err := a.ChatSend(ctx, c.Self, c.Peer, staff, ChatSendIn{Data: string(card), Brand: c.Brand, ClientID: c.ClientID, Reply: c.Reply})
	if err != nil {
		return "", err
	}
	return idStr(m.Seq), nil
}

// cleanChatVideos is part of the clean-up: a chat's video is kept as long as
// the rules say (Q6); one that was reported is kept as the conversation's
// other files are.
func (a *App) cleanChatVideos(ctx context.Context) error {
	r, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	// a group's that was reported or held stays while the platform deals with
	// it, and a while after (as its voice messages do); so does one of a
	// conversation of two people (review bea0966 B49-8: the platform opened
	// the report and the video was gone)
	if _, err := a.DB.Exec(ctx, `DELETE FROM chat_media f WHERE f.kind='video' AND f.created_at < now() - make_interval(days => $1)
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id
			WHERE m.video = f.token AND m.video <> '' AND (c.status = 'open' OR c.closed_at > now() - make_interval(days => $2)))
		AND NOT (f.peer ~ '^d_[0-9]+$' AND EXISTS (SELECT 1 FROM deal_messages m JOIN moderation_cases c ON c.target_kind = 'deal' AND c.target_id = m.id
			WHERE m.thread_id = CASE WHEN f.peer ~ '^d_[0-9]+$' THEN substring(f.peer FROM 3)::bigint END AND m.kind = 'video' AND m.data->>'token' = f.token
				AND (c.status = 'open' OR c.closed_at > now() - make_interval(days => $2))))`, r.Chat.KeepDays, chatReportKeepDays); err != nil {
		return err
	}
	// a conversation of two people that was deleted takes its videos along
	if _, err := a.DB.Exec(ctx, `DELETE FROM chat_media f WHERE f.kind='video' AND f.peer ~ '^d_[0-9]+$'
		AND NOT EXISTS (SELECT 1 FROM deal_threads t WHERE t.id = substring(f.peer FROM 3)::bigint)`); err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM rider_media f WHERE f.kind='video' AND f.created_at < now() - make_interval(days => $1)
		AND NOT EXISTS (SELECT 1 FROM rider_reports x WHERE x.order_id=f.order_id
			AND (x.resolved_at IS NULL OR x.resolved_at > now() - make_interval(days => $2)))`, r.Chat.KeepDays, chatReportKeepDays)
	return err
}
