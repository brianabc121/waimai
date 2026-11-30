package app

import (
	"context"
	"strconv"
)

// Stickers in the conversation of a customer and the rider of an order
// (docs/STICKER_DESIGN.md §5, Q9): both send stickers, neither sends GIFs.
// The message is of kind "sticker" with the sticker's number as its body,
// as in the other conversations.

// riderStickerOK says whether side (customer or rider) may send the sticker
// in an order's conversation now.
func (a *App) riderStickerOK(ctx context.Context, q Querier, side string, id int64) error {
	if id <= 0 {
		return ErrValidation("unreadable sticker")
	}
	rows, err := a.stickerRows(ctx, q, []int64{id})
	if err != nil {
		return err
	}
	r := rows[id]
	if r != nil && r.live && r.Kind == "gif" {
		return errStickerNotAllowed
	}
	acc, err := a.stickerAccessOf(ctx, q, side, 0)
	if err != nil {
		return err
	}
	return acc.may(r)
}

// riderChatStickers adds the stickers of the messages to the view, in the
// reader's language: whoever reads (the store and the platform too) shows
// them without asking again.
func (a *App) riderChatStickers(ctx context.Context, v RiderChatViewer, out *RiderChatView) error {
	var ids []int64
	for _, m := range out.Messages {
		if m.Kind != "sticker" {
			continue
		}
		if id, err := strconv.ParseInt(m.Body, 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	side := StickerSide{Kind: v.side(), CustomerID: v.CustomerID, RiderID: v.RiderID, Lang: v.Lang}
	if side.Kind == "staff" {
		side = StickerSide{Kind: "store", BranchID: v.BranchID, Lang: v.Lang}
		if v.Admin {
			side = StickerSide{Kind: "platform", Lang: v.Lang}
		}
	}
	views, err := a.stickerViews(ctx, side, uniqIDs(ids))
	if err != nil {
		return err
	}
	out.Stickers = views
	return nil
}
