package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Voice messages in the groups customers made (docs/USER_GROUP_DESIGN.md
// §7.4, Q13): up to a minute, as in the one-to-one chats (chat_media.go).
// The page records, this server turns the recording into what every phone
// plays and keeps it sealed in chat_media, its peer the group (g_<id>);
// the message that follows carries its token. A store's group has none.
//
// Who may play one: the group's members, the one who recorded it, and the
// platform only when its message was reported (ZQ26). It is kept as long
// as the chats' pictures; nobody is told who played it.

// ownVoicesPerHour: a member's voice messages in an hour, in all their groups.
const ownVoicesPerHour = 30

// GroupVoice is a voice message as a page plays it.
type GroupVoice struct {
	Src string `json:"src,omitempty"`
	Sec int    `json:"sec"`
	// Gone: its file was kept as long as files are (the message stays)
	Gone bool `json:"gone,omitempty"`
}

func groupVoiceOf(token string, sec int) *GroupVoice {
	if sec < 0 || token == "" {
		return &GroupVoice{Gone: true}
	}
	return &GroupVoice{Src: chatMediaPath + token, Sec: sec}
}

// groupPeer names a group where a recording says whom it was made for.
func groupPeer(groupID int64) string { return "g_" + strconv.FormatInt(groupID, 10) }

// groupOfPeer reads groupPeer back: 0 when peer is no group.
func groupOfPeer(peer string) int64 {
	rest, ok := strings.CutPrefix(peer, "g_")
	if !ok {
		return 0
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// OwnVoiceOn: the pages of the groups customers made may record.
func (a *App) OwnVoiceOn() bool {
	voice, _ := a.ChatMediaOn()
	return voice
}

// AddOwnGroupVoice keeps what a member recorded for the group and returns
// its token and length, for the message that carries it.
func (a *App) AddOwnGroupVoice(ctx context.Context, customerID, groupID int64, recording []byte) (*GroupVoice, error) {
	if !a.OwnVoiceOn() {
		return nil, errNoMediaTools
	}
	if len(recording) == 0 || len(recording) > RiderVoiceMaxBytes {
		return nil, Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
	}
	// one who can speak there now: the rest is checked when it is sent
	g, err := loadOwnGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	if !m.in() {
		return nil, errNotMember
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	why, until, err := ownSpeakState(ctx, a.DB, g, m, w)
	if err != nil {
		return nil, err
	}
	if why != "" {
		return nil, errCantSpeak(why, until)
	}
	// refused before the work
	self := customerIM(customerID)
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_media WHERE owner=$1 AND kind='voice' AND peer LIKE 'g\_%'
		AND created_at > now() - interval '1 hour'`, self).Scan(&n); err != nil {
		return nil, err
	}
	if n >= ownVoicesPerHour {
		return nil, Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many files, wait a while")
	}
	content, _, sec, err := a.transcode(ctx, "voice", recording)
	if err != nil {
		return nil, err
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tok)
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return nil, err
	}
	// sealed: in the private bucket when there is one, else in the database
	file, err := a.keepChatFile(ctx, k, "chat_voice", Upload{Data: content, By: UploadActor{Type: "customer", ID: customerID}}, 0,
		fileWhat("chat_media", "file", token))
	if err != nil {
		return nil, err
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content, object, sealed_key)
		VALUES ($1,$2,$3,'voice','audio/mp4',$4,$5,$6,$7,$8)`, token, self, groupPeer(groupID), len(content), sec, file.Data, file.Object, k.id); err != nil {
		return nil, err
	}
	return &GroupVoice{Src: token, Sec: sec}, nil
}

// ownVoiceSent: a voice message goes out once, from the one who recorded
// it, in the group they recorded it for.
func ownVoiceSent(ctx context.Context, tx pgx.Tx, customerID, groupID int64, token string) error {
	var mine, used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_media WHERE token=$1 AND owner=$2 AND peer=$3 AND kind='voice'),
		EXISTS (SELECT 1 FROM chat_group_messages WHERE voice=$1)`, token, customerIM(customerID), groupPeer(groupID)).Scan(&mine, &used); err != nil {
		return err
	}
	if !mine {
		return Err(http.StatusForbidden, "FORBIDDEN", "not a recording of this group")
	}
	if used {
		return ErrValidation("record it again")
	}
	return nil
}

// ownReads: the customer is in the own group, or was when it closed and can
// still read it (§7.6, review d70f746 B48-14).
func ownReads(ctx context.Context, q Querier, groupID, customerID int64) (is bool, err error) {
	err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id
		WHERE m.group_id=$1 AND m.customer_id=$2 AND (m.left_at IS NULL
			OR m.left_how = 'dissolved' AND g.dissolved_at > now() - make_interval(secs => $3)))`, groupID, customerID, ownReadAfter.Seconds()).Scan(&is)
	return is, err
}

// mayOpenGroupVoice: a recording made for a group customers made. Its
// members (those of a closed one while they can read it) and the one who
// recorded it play it; the platform only the voice
// message someone reported to it (ZQ26); no store's staff.
func (a *App) mayOpenGroupVoice(ctx context.Context, token, owner string, groupID int64, v FileViewer) error {
	ok := v.CustomerID != 0 && owner == customerIM(v.CustomerID)
	if !ok && v.CustomerID != 0 {
		var err error
		if ok, err = ownReads(ctx, a.DB, groupID, v.CustomerID); err != nil {
			return err
		}
	}
	if !ok && v.Platform {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_messages m
			JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id WHERE m.group_id=$1 AND m.voice=$2)`, groupID, token).Scan(&ok); err != nil {
			return err
		}
	}
	if !ok {
		return errNotTheirFile
	}
	return nil
}
