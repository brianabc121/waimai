package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/orderno"
)

// Chat, second part: pictures, order cards, quick replies and the answer a
// closed store gives by itself.

// chatCard is the content of a message that is not a text. It travels through
// as a "custom" message (contentType 110); chatCheck reads it (ChatIn.read).
type chatCard struct {
	T     string `json:"t"`               // image, order, cards or sticker
	Token string `json:"token,omitempty"` // of a picture uploaded with AddChatImage
	Order int64  `json:"order,omitempty"`
	// No names an order by its number (docs/ORDER_NO_DESIGN.md §5.2): what a
	// customer's page sends, having no internal ids. orderCardByNo turns it
	// into Order before the message is checked and kept.
	No string `json:"no,omitempty"`
	// ID is a sticker's number (stickers.go); its name and files are looked up
	ID int64 `json:"id,omitempty"`
	// C are the cards of a card message (cards.go). The names the browser
	// adds ("s") are not read.
	C []CardRef `json:"c,omitempty"`
	// Code is a quick sentence's (chatQuick)
	Code string `json:"code,omitempty"`
}

// chatQuick are the sentences a customer sends with one tap while an order
// is on its way (docs/IM_UX_DESIGN.md §6.5, Q26). Only the code is kept: each
// side reads it in their own language. The English is what the message
// assistant reads.
var chatQuick = map[string]string{
	"eta":    "How much longer?",
	"door":   "Can you leave it at the door?",
	"thanks": "Thank you!",
}

const (
	chatImagePath = "/api/v1/chat-images/"
	chatMediaPath = "/api/v1/chat-media/" // a voice message or a video (chat_media.go)
	// chatOrdersShown is how many of a customer's orders a conversation knows.
	chatOrdersShown = 10
	// chatImagesPerHour caps the pictures one side uploads to one conversation.
	chatImagesPerHour = 30
	chatQuickMax      = 20
	chatQuickLen      = 200
	// chatAutoEvery is how often one conversation gets the closed store's answer.
	chatAutoEvery = 6 * time.Hour
)

// AddChatImage keeps a picture one side ("customer" or "store") is about to
// send, and returns its token. The browser shrinks it to a JPEG first.
func (a *App) AddChatImage(ctx context.Context, side string, branchID, customerID int64, up Upload) (string, error) {
	if up.Token != "" {
		return "", errChatFileHere
	}
	if !isJPEG(up.Data, ImageMaxBytes) {
		return "", ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_images WHERE branch_id=$1 AND customer_id=$2 AND sender=$3
		AND created_at > now() - interval '1 hour'`, branchID, customerID, side).Scan(&n); err != nil {
		return "", err
	}
	if n >= chatImagesPerHour {
		return "", Err(429, "CHAT_TOO_FAST", "too many pictures, wait a while")
	}
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tok)
	// sealed (file_seal.go); the file of a chat picture names no store: 0
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return "", err
	}
	f, err := a.keepChatPicture(ctx, k, "chat", up, 0, "chat_images", token)
	if err != nil {
		return "", err
	}
	tag, err := a.DB.Exec(ctx, `INSERT INTO chat_images (token, customer_id, branch_id, sender, content, object, sealed_key, small, small_object)
		SELECT $1, c.id, b.id, $4, $5, $6, $7, $8, $9 FROM customers c, branches b WHERE c.id=$2 AND b.id=$3 AND b.deleted_at IS NULL`,
		token, customerID, branchID, side, f.File.Data, f.File.Object, k.id, f.Small.Data, f.Small.Object)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", ErrNotFound
	}
	return token, nil
}

// CustomerChatImage is AddChatImage for a customer, who names the store by its slug.
func (a *App) CustomerChatImage(ctx context.Context, customerID int64, slug string, image Upload) (string, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return "", err
	}
	return a.AddChatImage(ctx, "customer", b.ID, customerID, image)
}

// ChatImage returns a picture by its token. The token is the permission: only
// the two sides of the conversation (and the platform) ever see it.
func (a *App) ChatImage(ctx context.Context, token string) (File, error) {
	return a.chatImage(ctx, token, false)
}

// chatImage is ChatImage, or the picture's small copy (pictureCols).
func (a *App) chatImage(ctx context.Context, token string, small bool) (File, error) {
	return a.chatFileBy(ctx, `SELECT `+pictureCols("chat_images", small)+` FROM chat_images WHERE token=$1
		UNION ALL SELECT `+pictureCols("support_images", small)+` FROM support_images WHERE token=$1 LIMIT 1`, token)
}

// ChatCustomerOfOrder says which customer an order of the store belongs to,
// for "message the customer" on the order desk. An order placed without an
// account has nobody to write to. brands are those the person works on (nil:
// all): another brand's order is not theirs to look up (review 2e50bcc N2).
func (a *App) ChatCustomerOfOrder(ctx context.Context, branchID, orderID int64, brands []int64) (int64, error) {
	var id *int64
	var brand int64
	err := a.DB.QueryRow(ctx, `SELECT customer_id, brand_id FROM orders WHERE id=$1 AND branch_id=$2`, orderID, branchID).Scan(&id, &brand)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if brands != nil && !slices.Contains(brands, brand) {
		return 0, errNotYourBrand
	}
	if id == nil {
		return 0, Err(409, "CHAT_NO_ACCOUNT", "this order was placed without an account; call the customer instead")
	}
	return *id, nil
}

// ---- the store's own settings ----

type QuickReply struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
}

// ChatSetup is what the store's message page keeps beside the conversations.
type ChatSetup struct {
	QuickReplies []QuickReply `json:"quick_replies"`
	AutoReplyOn  bool         `json:"auto_reply_on"`
	AutoReply    string       `json:"auto_reply"` // "": the standard sentence
	// ReplyTime: "通常 X 分钟内回复" is shown to customers (chat_reply_time.go)
	ReplyTime bool `json:"reply_time"`
}

func (a *App) ChatSetup(ctx context.Context, branchID int64) (*ChatSetup, error) {
	out := &ChatSetup{QuickReplies: []QuickReply{}}
	if err := a.DB.QueryRow(ctx, `SELECT chat_auto_reply_on, chat_auto_reply, chat_reply_time FROM branches WHERE id=$1`, branchID).
		Scan(&out.AutoReplyOn, &out.AutoReply, &out.ReplyTime); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, body FROM chat_quick_replies WHERE branch_id=$1 ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var q QuickReply
		if err := rows.Scan(&q.ID, &q.Body); err != nil {
			return nil, err
		}
		out.QuickReplies = append(out.QuickReplies, q)
	}
	return out, rows.Err()
}

func (a *App) AddQuickReply(ctx context.Context, branchID int64, body string) (*QuickReply, error) {
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > chatQuickLen {
		return nil, ErrValidation("a quick reply has 1 to 200 characters")
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_quick_replies WHERE branch_id=$1`, branchID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= chatQuickMax {
		return nil, ErrValidation("a store keeps 20 quick replies at most")
	}
	q := &QuickReply{Body: body}
	err := a.DB.QueryRow(ctx, `INSERT INTO chat_quick_replies (branch_id, body) VALUES ($1,$2) RETURNING id`, branchID, body).Scan(&q.ID)
	return q, err
}

func (a *App) DeleteQuickReply(ctx context.Context, branchID, id int64) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM chat_quick_replies WHERE id=$1 AND branch_id=$2`, id, branchID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetChatAutoReply keeps the automatic answer, and whether customers see
// how soon the store usually answers (nil: as it was).
func (a *App) SetChatAutoReply(ctx context.Context, branchID int64, on bool, text string, replyTime *bool) error {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > chatQuickLen {
		return ErrValidation("the automatic answer has 200 characters at most")
	}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET chat_auto_reply_on=$2, chat_auto_reply=$3, chat_reply_time=COALESCE($4, chat_reply_time) WHERE id=$1`,
		branchID, on, text, replyTime)
	if replyTime != nil {
		replyTimes.Delete(branchID) // said, or not, from now on
	}
	return err
}

// chatAutoReply answers for a store that is closed, once in a while, after a
// customer wrote. It never fails the sending it is part of.
func (a *App) chatAutoReply(ctx context.Context, branchID, customerID int64) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil || (b.takesOrders() && b.isOpen(time.Now())) {
		return
	}
	var text string
	// the UPDATE both decides and remembers, so two messages cannot both answer
	err = a.DB.QueryRow(ctx, `UPDATE chat_threads t SET auto_replied_at=now() FROM branches b
		WHERE t.branch_id=$1 AND t.customer_id=$2 AND b.id=t.branch_id AND b.chat_auto_reply_on
			AND (t.auto_replied_at IS NULL OR t.auto_replied_at < now() - make_interval(secs => $3))
		RETURNING b.chat_auto_reply`, branchID, customerID, chatAutoEvery.Seconds()).Scan(&text)
	if err != nil {
		if !isNoRows(err) {
			log.Printf("chat: automatic answer of store %d: %v", branchID, err)
		}
		return
	}
	if text == "" {
		text = "现在不在营业时间，营业后会尽快回复您。We are closed now and will answer when we open."
	}
	if err := a.sendText(ctx, branchIM(branchID), customerIM(customerID), text, `{"auto":true}`); err != nil {
		log.Printf("chat: automatic answer of store %d: %v", branchID, err)
	}
}

// orderCardByNo turns an order card that names its order by number
// ({"t":"order","no":"2026…"}) into the one kept, by the order's id. Whose
// order it is is checked after, as for any order card; a number no order has
// is answered the same as someone else's order.
func (a *App) orderCardByNo(ctx context.Context, h *ChatIn) error {
	if h.ContentType != imCustom {
		return nil
	}
	var c struct {
		Data string `json:"data"`
	}
	var card chatCard
	if json.Unmarshal([]byte(h.Content), &c) != nil || json.Unmarshal([]byte(c.Data), &card) != nil || card.T != "order" || card.No == "" {
		return nil
	}
	no := orderno.Digits(card.No)
	var id int64
	if orderno.Valid(no) {
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT id FROM orders WHERE order_no=$1), 0)`, no).Scan(&id); err != nil {
			return err
		}
	}
	if id == 0 {
		return ErrValidation("the picture or the order does not belong to this conversation")
	}
	card.No, card.Order = "", id
	data, _ := json.Marshal(card)
	content, _ := json.Marshal(map[string]string{"data": string(data)})
	h.Content = string(content)
	return nil
}
