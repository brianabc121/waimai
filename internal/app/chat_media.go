package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
)

// Voice messages and short videos in a store's chat and the platform's
// support (docs/IM_UX_DESIGN.md §6.11, §12.6). They work as in the rider
// chat (rider_media.go): the page records, this server turns the recording
// into what every phone plays and keeps it, and the message that follows
// carries its token. A voice message is kept here, like the rider
// chat's; a video only goes to the object store, so a server without one
// offers no video.

const (
	chatVoicesPerHour = 30
	chatVideosPerHour = 5
)

var errChatNoVideo = Err(http.StatusServiceUnavailable, "CHAT_NO_VIDEO", "this server keeps no videos of the chats")

// ChatMediaOn is what a page may record: voice messages, and videos.
func (a *App) ChatMediaOn() (voice, video bool) {
	if !a.recordingsOn() {
		return false, false
	}
	return true, a.uploadStore() != nil
}

// AddChatMedia keeps what self recorded for the conversation with peer and
// returns its token, for the message that carries it.
func (a *App) AddChatMedia(ctx context.Context, self, peer, kind string, recording []byte) (string, error) {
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
	content, poster, sec, err := a.transcode(ctx, kind, recording)
	if err != nil {
		return "", err
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tok)
	// sealed (file_seal.go): a voice message in the private bucket when
	// there is one, else in the database; a video and its still always there
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return "", err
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
	if kind == "voice" {
		// in the private bucket when there is one, else in the database
		file, err := a.keepChatFile(ctx, k, "chat_voice", Upload{Data: content, By: who}, c.branchID, fileWhat("chat_media", "file", token))
		if err != nil {
			return "", err
		}
		_, err = a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content, object, sealed_key) VALUES ($1,$2,$3,'voice',$4,$5,$6,$7,$8,$9)`,
			token, self, peer, mime, len(content), sec, file.Data, file.Object, k.id)
		return token, err
	}
	if a.uploadStore() == nil {
		return "", errChatNoVideo
	}
	file, err := a.keepChatFile(ctx, k, "chat_video", Upload{Data: content, By: who}, c.branchID, fileWhat("chat_media", "file", token))
	if err != nil {
		return "", err
	}
	still, err := a.keepChatFile(ctx, k, "chat_video", Upload{Data: poster, By: who}, c.branchID, fileWhat("chat_media", "poster", token))
	if err != nil {
		return "", err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content, object, poster, poster_object, sealed_key)
		VALUES ($1,$2,$3,'video',$4,$5,$6,$7,$8,$9,$10,$11)`, token, self, peer, mime, len(content), sec, file.Data, file.Object, still.Data, still.Object, k.id)
	return token, err
}

// chatMediaSent: a voice message or a video goes out only from the one who
// recorded it, to the one they recorded it for.
func (a *App) chatMediaSent(ctx context.Context, h ChatIn, kind, token string) error {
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
	var key *int32
	var here bool
	err := a.DB.QueryRow(ctx, `SELECT mime, size, created_at, object, sealed_key, content IS NOT NULL FROM chat_media WHERE token=$1`, token).
		Scan(&f.Mime, &f.Size, &f.Created, &object, &key, &here)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if key == nil {
		return nil, errNotSealed
	}
	// read through here, opened a piece at a time
	if here && (object == nil || a.readMovedFromDB(ctx)) {
		object = nil
	}
	f.sealed, err = a.chatFileReader(ctx, "chat_media", token, object)
	if errors.Is(err, ErrSealedGone) {
		return nil, ErrNotFound
	}
	return f, err
}

// ChatMediaPoster is the still picture of a video.
func (a *App) ChatMediaPoster(ctx context.Context, token string) (File, error) {
	return a.chatFileBy(ctx, "poster", `SELECT 'chat_media', token, poster, poster_object FROM chat_media
		WHERE token=$1 AND (poster IS NOT NULL OR poster_object IS NOT NULL)`, token)
}

// chatMediaCleanup goes with the chats' daily clean-up: a recording lasts as
// long as the pictures of the chats, a video as long as the rider chat's;
// one recorded and never sent goes after a day. A message whose file is
// gone stays, and says that the file has expired.
//
// A group's voice message (owngroups_voice.go) that was reported stays
// until the platform has dealt with it, and as long after as what was
// reported is kept.
var chatMediaCleanup = []string{
	fmt.Sprintf(`DELETE FROM chat_media f WHERE f.created_at < now() - CASE WHEN f.kind='video' THEN interval '%d days' ELSE interval '%d days' END
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id
			WHERE m.voice = f.token AND (c.status = 'open' OR c.closed_at > now() - interval '%d days'))`,
		riderVideoKeepDays, chatImageKeepDays, chatReportKeepDays),
	`DELETE FROM chat_media f WHERE f.created_at < now() - interval '1 day'
		AND NOT EXISTS (SELECT 1 FROM chat_messages m WHERE m.kind=f.kind AND m.body=f.token)
		AND NOT EXISTS (SELECT 1 FROM support_messages m WHERE m.kind=f.kind AND m.body=f.token)
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m WHERE m.voice=f.token)`,
}
