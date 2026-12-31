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

// staffSeesChat: a member of the store's staff who may answer its chat, and
// who, working on some brands only, may open the conversation with this
// customer (ChatInBrands, as the conversation's own pages; codex review
// 08d6ec0 M06).
func (a *App) staffSeesChat(ctx context.Context, v FileViewer, branchID, customerID int64) (bool, error) {
	if !v.staffMay(branchID, PermChatReply) {
		return false, nil
	}
	if v.Staff.AllBrands(branchID) {
		return true, nil
	}
	return a.ChatInBrands(ctx, branchID, customerID, append([]int64{}, v.Staff.BrandsOf(branchID)...))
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
	case v.CustomerID != 0 && v.CustomerID == *customer:
		return nil
	default:
		if ok, err := a.staffSeesChat(ctx, v, *branch, *customer); err != nil || ok {
			return err
		}
	}
	return errNotTheirFile
}

// ChatImageFor is ChatImage, or (small) the picture's small copy, for someone
// who may open it.
func (a *App) ChatImageFor(ctx context.Context, token string, v FileViewer, small bool) (File, error) {
	if err := a.mayOpenChatImage(ctx, token, v); err != nil {
		return File{}, err
	}
	return a.chatImage(ctx, token, small)
}

// mayOpenChatMedia: a voice message or a video, between whom it was recorded.
func (a *App) mayOpenChatMedia(ctx context.Context, token string, v FileViewer) error {
	var owner, peer, kind string
	err := a.DB.QueryRow(ctx, `SELECT owner, peer, kind FROM chat_media WHERE token=$1`, token).Scan(&owner, &peer, &kind)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	// a group's video: its sender's, its members' once out (videos_group.go)
	if g := groupOfPeer(peer); g != 0 && kind == "video" {
		return a.mayOpenGroupVideo(ctx, token, owner, g, v)
	}
	// recorded for a group customers made: its members' (owngroups_voice.go)
	if g := groupOfPeer(peer); g != 0 {
		return a.mayOpenGroupVoice(ctx, token, owner, g, v)
	}
	// a video of a conversation of two people: its sides' (videos_deal.go)
	if d := dealOfPeer(peer); d != 0 {
		return a.mayOpenDealMedia(ctx, token, d, v)
	}
	if v.Platform {
		return nil
	}
	// a store's chat: its staff by the brands they work on
	ok, sk, cust := false, int64(0), int64(0)
	for _, p := range []string{owner, peer} {
		switch k, id := imParty(p); k {
		case "store":
			sk = id
		case "customer":
			cust = id
			ok = ok || v.isParty(p)
		default:
			ok = ok || v.isParty(p)
		}
	}
	if !ok && sk != 0 && cust != 0 {
		var err error
		if ok, err = a.staffSeesChat(ctx, v, sk, cust); err != nil {
			return err
		}
	} else if !ok && sk != 0 {
		ok = v.isParty(branchIM(sk))
	}
	if ok {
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
	var brand *int64
	err := a.DB.QueryRow(ctx, `SELECT t.customer_id, t.branch_id, t.rider_id, o.brand_id FROM rider_media m
		JOIN rider_threads t ON t.order_id = m.order_id JOIN orders o ON o.id = m.order_id
		WHERE m.token=$1`, token).Scan(&customer, &branch, &rider, &brand)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if v.Platform || (v.CustomerID != 0 && v.CustomerID == customer) {
		return nil
	}
	// the store's staff by the order's brand (codex review 08d6ec0 M06)
	if v.staffMay(branch, PermRiderChat) && (v.Staff.AllBrands(branch) || brand != nil && v.Staff.MayUseBrand(branch, *brand)) {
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

// RiderSmallImageFor is the small copy of a picture (the picture itself when
// it has none), for someone who may open it.
func (a *App) RiderSmallImageFor(ctx context.Context, token string, v FileViewer) (File, error) {
	if err := a.mayOpenRiderMedia(ctx, token, v); err != nil {
		return File{}, err
	}
	return a.chatFileBy(ctx, `SELECT `+pictureCols("rider_media", true)+` FROM rider_media WHERE token=$1 AND kind='image'`, token)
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
// desk, the platform. small: its small copy.
func (a *App) GroupImageFor(ctx context.Context, token string, v FileViewer, small bool) (File, error) {
	var group, branch, brand int64
	var sender *int64
	var kind, avatar string
	err := a.DB.QueryRow(ctx, `SELECT i.group_id, coalesce(g.branch_id, 0), coalesce(g.brand_id, 0), i.customer_id, g.kind, g.avatar
		FROM chat_group_images i JOIN chat_groups g ON g.id = i.group_id
		WHERE i.token=$1`, token).Scan(&group, &branch, &brand, &sender, &kind, &avatar)
	if isNoRows(err) {
		return File{}, ErrNotFound
	} else if err != nil {
		return File{}, err
	}
	if kind == "own" {
		// a group customers made (docs/USER_GROUP_DESIGN.md ZQ26): its
		// picture is shown with its name on the page of a link; the pictures
		// said in it are its members' alone, no store's; the platform opens
		// only the picture of a message someone reported to it
		if token == avatar {
			return a.groupImageFile(ctx, token, small)
		}
		ok := v.CustomerID != 0 && sender != nil && *sender == v.CustomerID
		if !ok && v.CustomerID != 0 {
			if ok, err = ownReads(ctx, a.DB, group, v.CustomerID); err != nil {
				return File{}, err
			}
		}
		if !ok && v.Platform {
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_messages m
				JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id WHERE m.group_id=$1 AND m.image=$2)`, group, token).Scan(&ok); err != nil {
				return File{}, err
			}
		}
		if !ok {
			return File{}, errNotTheirFile
		}
		return a.groupImageFile(ctx, token, small)
	}
	// staff kept to some brands: the groups of those brands (as the groups'
	// pages, and the rider chats' files: review 5b80f72 B19-13)
	staff := (v.staffMay(branch, PermChatReply) || v.staffMay(branch, PermGroupManage)) &&
		(v.Staff.AllBrands(branch) || v.Staff.MayUseBrand(branch, brand))
	ok := v.Platform || staff || (v.CustomerID != 0 && sender != nil && *sender == v.CustomerID)
	if !ok && v.CustomerID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL)`,
			group, v.CustomerID).Scan(&ok); err != nil {
			return File{}, err
		}
	}
	if !ok {
		return File{}, errNotTheirFile
	}
	return a.groupImageFile(ctx, token, small)
}
