package app

// Who may open a picture, voice message or video of a conversation
// (docs/SECURITY_DESIGN.md SEC-7): its two sides only, and the platform.
// The address alone no longer opens it: a link that left the conversation
// (forwarded, in a screenshot, in a shared tablet's history, in a request to
// a model) opens nothing for whoever is not signed in as one of them.

import (
	"context"
)

// FileViewer is whoever the browser is signed in as: a customer, a member
// of a store's staff, the platform. Any of them may be missing.
type FileViewer struct {
	CustomerID int64
	Staff      *User
	// Platform: a platform administrator (not a news editor)
	Platform bool
}

// staffMay: a back-office sign-in of the store with the permission.
func (v FileViewer) staffMay(branchID int64, perm string) bool {
	return v.Staff != nil && v.Staff.Entry == EntryOffice && v.Staff.Can(branchID, perm)
}

// isParty reads the names of the sides of a conversation: c_<customer>,
// b_<store> (its chat), s_<store> (its desk with the platform), p_1.
func (v FileViewer) isParty(name string) bool {
	switch k, id := imParty(name); k {
	case "customer":
		return v.CustomerID != 0 && v.CustomerID == id
	case "store":
		return v.staffMay(id, PermChatReply)
	case "desk":
		return v.staffMay(id, PermSupport)
	case "platform":
		return v.Platform
	}
	return false
}

// errNotTheirFile: the file is somebody else's; the answer is the same as for
// one that does not exist.
var errNotTheirFile = ErrNotFound

// mayOpenChatImage: a picture of a store chat (chat_images) or of a support
// conversation (support_images).
func (a *App) mayOpenChatImage(ctx context.Context, token string, v FileViewer) error {
	var customer, branch *int64
	var party *string
	err := a.DB.QueryRow(ctx, `SELECT customer_id, branch_id, NULL::text FROM chat_images WHERE token=$1
		UNION ALL SELECT NULL, NULL, party FROM support_images WHERE token=$1 LIMIT 1`, token).Scan(&customer, &branch, &party)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	switch {
	case v.Platform:
		return nil
	case party != nil:
		if v.isParty(*party) {
			return nil
		}
	case v.CustomerID != 0 && v.CustomerID == *customer, v.staffMay(*branch, PermChatReply):
		return nil
	}
	return errNotTheirFile
}

// ChatImageFor is ChatImage for someone who may open it.
func (a *App) ChatImageFor(ctx context.Context, token string, v FileViewer) (File, error) {
	if err := a.mayOpenChatImage(ctx, token, v); err != nil {
		return File{}, err
	}
	return a.ChatImage(ctx, token)
}

// mayOpenChatMedia: a voice message or a video, between whom it was recorded.
func (a *App) mayOpenChatMedia(ctx context.Context, token string, v FileViewer) error {
	var owner, peer string
	err := a.DB.QueryRow(ctx, `SELECT owner, peer FROM chat_media WHERE token=$1`, token).Scan(&owner, &peer)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if v.Platform || v.isParty(owner) || v.isParty(peer) {
		return nil
	}
	return errNotTheirFile
}

// OpenChatMediaFor is OpenChatMedia for someone who may open it.
func (a *App) OpenChatMediaFor(ctx context.Context, token string, v FileViewer) (*MediaFile, error) {
	if err := a.mayOpenChatMedia(ctx, token, v); err != nil {
		return nil, err
	}
	return a.OpenChatMedia(ctx, token)
}

// ChatMediaPosterFor is the still of a video, for someone who may open it.
func (a *App) ChatMediaPosterFor(ctx context.Context, token string, v FileViewer) (File, error) {
	if err := a.mayOpenChatMedia(ctx, token, v); err != nil {
		return File{}, err
	}
	return a.ChatMediaPoster(ctx, token)
}

// mayOpenRiderMedia: a file of a customer's conversation with the rider of
// an order: the customer, the riders of the order, the store's staff who
// may read those conversations, the platform.
func (a *App) mayOpenRiderMedia(ctx context.Context, token string, v FileViewer) error {
	var customer, branch, rider int64
	err := a.DB.QueryRow(ctx, `SELECT t.customer_id, t.branch_id, t.rider_id FROM rider_media m JOIN rider_threads t ON t.order_id = m.order_id
		WHERE m.token=$1`, token).Scan(&customer, &branch, &rider)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if v.Platform || (v.CustomerID != 0 && v.CustomerID == customer) || v.staffMay(branch, PermRiderChat) {
		return nil
	}
	if v.Staff != nil {
		var rode bool
		if err := a.DB.QueryRow(ctx, `SELECT $2::bigint = $3::bigint OR EXISTS (SELECT 1 FROM rider_media m JOIN rider_thread_riders r ON r.order_id = m.order_id
			WHERE m.token=$1 AND r.rider_id=$2)`, token, v.Staff.ID, rider).Scan(&rode); err != nil || rode {
			return err
		}
	}
	return errNotTheirFile
}

// OpenRiderMediaFor is OpenRiderMedia for someone who may open it.
func (a *App) OpenRiderMediaFor(ctx context.Context, token string, v FileViewer) (*MediaFile, error) {
	if err := a.mayOpenRiderMedia(ctx, token, v); err != nil {
		return nil, err
	}
	return a.OpenRiderMedia(ctx, token)
}

// RiderMediaPosterFor is the still of a video, for someone who may open it.
func (a *App) RiderMediaPosterFor(ctx context.Context, token string, v FileViewer) ([]byte, error) {
	if err := a.mayOpenRiderMedia(ctx, token, v); err != nil {
		return nil, err
	}
	return a.RiderMediaPoster(ctx, token)
}

// GroupImageFor is a picture of a customer group: for its members (and the
// one who sent it, before it was posted), the store's staff at the group
// desk, the platform.
func (a *App) GroupImageFor(ctx context.Context, token string, v FileViewer) (File, error) {
	var group, branch int64
	var sender *int64
	err := a.DB.QueryRow(ctx, `SELECT i.group_id, g.branch_id, i.customer_id FROM chat_group_images i JOIN chat_groups g ON g.id = i.group_id
		WHERE i.token=$1`, token).Scan(&group, &branch, &sender)
	if isNoRows(err) {
		return File{}, ErrNotFound
	} else if err != nil {
		return File{}, err
	}
	ok := v.Platform || v.staffMay(branch, PermChatReply) || v.staffMay(branch, PermGroupManage) ||
		(v.CustomerID != 0 && sender != nil && *sender == v.CustomerID)
	if !ok && v.CustomerID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL)`,
			group, v.CustomerID).Scan(&ok); err != nil {
			return File{}, err
		}
	}
	if !ok {
		return File{}, errNotTheirFile
	}
	return a.GroupImageFile(ctx, token)
}
