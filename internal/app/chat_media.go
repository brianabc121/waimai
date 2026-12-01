package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
)

// Voice messages and short videos in a store's chat and the platform's
// support (docs/IM_UX_DESIGN.md §6.11, §12.6). They work as in the rider
// chat (rider_media.go): the page records, this server turns the recording
// into what every phone plays and keeps it, and the message that follows
// carries its token. Only with this system as the chat engine: OpenIM's
// pages know no such message. A voice message is kept here, like the rider
// chat's; a video only goes to the object store, so a server without one
// offers no video.

const (
	chatVoicesPerHour = 30
	chatVideosPerHour = 5
)

var errChatNoVideo = Err(http.StatusServiceUnavailable, "CHAT_NO_VIDEO", "this server keeps no videos of the chats")

// ChatMediaOn is what a page may record: voice messages, and videos.
func (a *App) ChatMediaOn() (voice, video bool) {
	if !a.ChatOwn() || !mediaTools.ok() {
		return false, false
	}
	return true, a.uploadStore() != nil
}

// AddChatMedia keeps what self recorded for the conversation with peer and
// returns its token, for the message that carries it.
func (a *App) AddChatMedia(ctx context.Context, self, peer, kind string, recording []byte) (string, error) {
	if !a.ChatOwn() {
		return "", errChatOpenIM
	}
	c, err := convOf(self, peer)
	if err != nil {
		return "", err
	}
	voice, video := a.ChatMediaOn()
	max, mime, perHour := RiderVoiceMaxBytes, "audio/mp4", chatVoicesPerHour
	switch {
	case kind == "voice" && !voice:
		return "", errNoMediaTools
	case kind == "video" && !voice:
		return "", errNoMediaTools
	case kind == "video" && !video:
		return "", errChatNoVideo
	case kind == "video":
		max, mime, perHour = RiderVideoMaxBytes, "video/mp4", chatVideosPerHour
	case kind != "voice":
		return "", ErrValidation("a voice message or a video")
	}
	if len(recording) == 0 || len(recording) > max {
		return "", Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
	}
	// a conversation that can be: the rest is checked when it is sent
	var ok bool
	switch k, _ := imParty(self); {
	case c.support && k == "platform":
		if _, _, err := a.supportParty(ctx, c.party); err != nil {
			return "", err
		}
		ok = true
	case c.support:
		ok = true
	case k == "store":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_threads WHERE branch_id=$1 AND customer_id=$2)`, c.branchID, c.customerID).Scan(&ok)
	default:
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL AND chat_enabled)`, c.branchID).Scan(&ok)
	}
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotFound
	}
	// refused before the work: as many in an hour as the rider chat allows,
	// in each conversation (the platform's support answers many customers:
	// review 58fcf7d M19)
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_media WHERE owner=$1 AND peer=$2 AND kind=$3 AND created_at > now() - interval '1 hour'`,
		self, peer, kind).Scan(&n); err != nil {
		return "", err
	}
	if n >= perHour {
		return "", Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many files, wait a while")
	}
	content, poster, sec, err := mediaTools.transcode(ctx, kind, recording)
	if err != nil {
		return "", err
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tok)
	if kind == "voice" {
		_, err = a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content) VALUES ($1,$2,$3,'voice',$4,$5,$6,$7)`,
			token, self, peer, mime, len(content), sec, content)
		return token, err
	}
	store := a.uploadStore()
	if store == nil {
		return "", errChatNoVideo
	}
	who := UploadActor{Type: "customer"}
	switch k, id := imParty(self); k {
	case "customer":
		who.ID = id
	case "platform":
		who.Type = "admin"
	default:
		who.Type = "staff"
	}
	object, err := a.putObject(ctx, store, "chat_video", who, c.branchID, mime, content)
	if err != nil {
		return "", err
	}
	still, err := a.putObject(ctx, store, "chat_video", who, c.branchID, jpegOnly, poster)
	if err != nil {
		return "", err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, object, poster_object)
		VALUES ($1,$2,$3,'video',$4,$5,$6,$7,$8)`, token, self, peer, mime, len(content), sec, object, still)
	return token, err
}

// chatMediaSent: a voice message or a video goes out only from the one who
// recorded it, to the one they recorded it for.
func (a *App) chatMediaSent(ctx context.Context, h ChatHook, kind, token string) error {
	if !a.ChatOwn() {
		return errChatOpenIM
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_media WHERE token=$1 AND owner=$2 AND peer=$3 AND kind=$4)`,
		token, h.SendID, h.RecvID, kind).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return Err(http.StatusForbidden, "FORBIDDEN", "not a recording of this conversation")
	}
	return nil
}

// OpenChatMedia finds a recording by the token in its address: a voice
// message read from here a piece at a time, a video from the object store.
func (a *App) OpenChatMedia(ctx context.Context, token string) (*MediaFile, error) {
	f := &MediaFile{ctx: ctx, q: a.DB, token: token, table: "chat_media"}
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT mime, size, created_at, object FROM chat_media WHERE token=$1`, token).Scan(&f.Mime, &f.Size, &f.Created, &object)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil || object == nil {
		return f, err
	}
	at, err := a.fileOf(ctx, nil, object)
	f.URL = at.URL
	return f, err
}

// ChatMediaPoster is the still picture of a video.
func (a *App) ChatMediaPoster(ctx context.Context, token string) (File, error) {
	return a.fileBy(ctx, ErrNotFound, `SELECT poster, poster_object FROM chat_media
		WHERE token=$1 AND (poster IS NOT NULL OR poster_object IS NOT NULL)`, token)
}

// chatMediaCleanup goes with the chats' daily clean-up: a recording lasts as
// long as the pictures of the chats, a video as long as the rider chat's;
// one recorded and never sent goes after a day. A message whose file is
// gone stays, and says that the file has expired.
var chatMediaCleanup = []string{
	fmt.Sprintf(`DELETE FROM chat_media WHERE created_at < now() - CASE WHEN kind='video' THEN interval '%d days' ELSE interval '%d days' END`,
		riderVideoKeepDays, chatImageKeepDays),
	`DELETE FROM chat_media f WHERE f.created_at < now() - interval '1 day'
		AND NOT EXISTS (SELECT 1 FROM chat_messages m WHERE m.kind=f.kind AND m.body=f.token)
		AND NOT EXISTS (SELECT 1 FROM support_messages m WHERE m.kind=f.kind AND m.body=f.token)`,
}
