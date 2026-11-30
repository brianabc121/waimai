package app

import (
	"testing"
	"time"
)

// The rules of the inbox that do not need the database (docs/IM_UX_DESIGN.md
// §5.3, §5.4): what goes into the archive by itself, what comes out again,
// and what counts in the red number.
func TestInboxRules(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	in := &Inbox{parts: map[string]int{}}
	// a rider's conversation closed 25 hours ago: archived, its unread on the archive row
	closed := &InboxRow{Kind: InboxRider, ID: 1, At: *ago(26 * time.Hour), red: 2, Unread: 2, Closed: true}
	in.add(closed, nil, now, ago(time.Hour), true)
	// ... unless the customer took it out of the archive after that
	kept := &InboxRow{Kind: InboxRider, ID: 2, At: *ago(26 * time.Hour), red: 1, Unread: 1, Closed: true}
	in.add(kept, &inboxPref{KeptAt: ago(time.Minute)}, now, ago(time.Hour), true)
	// closed only 2 hours ago: still in the list
	recent := &InboxRow{Kind: InboxRider, ID: 3, At: *ago(3 * time.Hour), Closed: true}
	in.add(recent, nil, now, ago(-22*time.Hour), true)
	// archived by hand, then the store wrote about an order under way: back in the list
	back := &InboxRow{Kind: InboxStore, ID: 4, At: now, red: 1, Unread: 1, Active: true}
	in.add(back, &inboxPref{ArchivedAt: ago(time.Hour)}, now, nil, true)
	// ... but not when the customer wrote, or when nothing is under way
	stays := &InboxRow{Kind: InboxStore, ID: 5, At: now, red: 3, Unread: 3}
	in.add(stays, &inboxPref{ArchivedAt: ago(time.Hour), PinnedAt: ago(2 * time.Hour)}, now, nil, true)
	// muted: grey, counted nowhere; a mute that ran out counts again
	muted := &InboxRow{Kind: InboxStore, ID: 6, At: now, red: 4, Unread: 4}
	in.add(muted, &inboxPref{MutedUntil: ago(-time.Hour)}, now, nil, true)
	over := &InboxRow{Kind: InboxDeal, ID: 7, At: now, red: 1, Unread: 1}
	in.add(over, &inboxPref{MutedUntil: ago(time.Hour)}, now, nil, true)
	// marked unread with nothing unread: one
	marked := &InboxRow{Kind: InboxSupport, At: now}
	in.add(marked, &inboxPref{Marked: true}, now, nil, false)

	for _, c := range []struct {
		name          string
		r             *InboxRow
		archived, red bool
	}{
		{"closed a day ago", closed, true, true}, {"kept", kept, false, true}, {"closed lately", recent, false, false},
		{"back for an order", back, false, true}, {"stays archived", stays, true, true}, {"muted", muted, false, false},
		{"mute over", over, false, true}, {"marked", marked, false, true},
	} {
		if c.r.Archived != c.archived || c.r.Red != c.red {
			t.Errorf("%s: archived %v red %v, want %v %v", c.name, c.r.Archived, c.r.Red, c.archived, c.red)
		}
	}
	if stays.Pinned || in.Pins != 0 {
		t.Errorf("an archived conversation is not pinned: %v %d", stays.Pinned, in.Pins)
	}
	// red: kept 1 + back 1 + over 1 + marked 1; archive: closed 2 + stays 3
	if in.Unread != 4 || in.ArchivedUnread != 5 || in.parts[InboxRider] != 1 || in.parts[InboxSupport] != 1 {
		t.Errorf("numbers: unread %d archived %d parts %v", in.Unread, in.ArchivedUnread, in.parts)
	}
}
