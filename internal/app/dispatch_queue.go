package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type RiderQueueAdjustment struct {
	From   int    `json:"from"`
	To     int    `json:"to"`
	Reason string `json:"reason"`
}

type riderQueueEntry struct {
	ID         int64                 `json:"id"`
	Since      time.Time             `json:"since"`
	Adjustment *RiderQueueAdjustment `json:"adjustment,omitempty"`
}

type RiderQueueChange struct {
	Before []int64 `json:"before"`
	Order  []int64 `json:"order"`
	Reason string  `json:"reason"`
	// Moved are the riders the desk moved itself: only they are marked as
	// moved, with the reason; those pushed along only take another number
	// (docs/DISPATCH_DESIGN.md §25; review 21f1e0c B34+B35-9: every rider
	// whose number changed was marked, so moving the fifth to the front
	// marked all five). Left out, the fewest riders that make the new order
	// are taken as moved.
	Moved []int64 `json:"moved,omitempty"`
}

// fewestMoved are the riders outside the longest run of riders that keep
// their order among themselves from before to after: the fewest that had to
// be moved by hand. Of two such runs the one of the riders who were further
// to the front stays (in a swap of two, the one who went up is the moved).
func fewestMoved(before, after []int64) map[int64]bool {
	was := make(map[int64]int, len(before))
	for i, id := range before {
		was[id] = i
	}
	n := len(after)
	run, prev := make([]int, n), make([]int, n)
	best := -1
	for i := range after {
		run[i], prev[i] = 1, -1
		for j := 0; j < i; j++ {
			if was[after[j]] < was[after[i]] && run[j]+1 > run[i] {
				run[i], prev[i] = run[j]+1, j
			}
		}
		if best < 0 || run[i] > run[best] || (run[i] == run[best] && was[after[i]] < was[after[best]]) {
			best = i
		}
	}
	moved := make(map[int64]bool, n)
	for _, id := range after {
		moved[id] = true
	}
	for i := best; i >= 0; i = prev[i] {
		delete(moved, after[i])
	}
	return moved
}

// A change applies to the current time waiting in the queue. Riders joining
// or returning keep their natural positions among the riders already waiting.
func applyRiderQueue(riders []QueuedRider, saved []riderQueueEntry) {
	if len(saved) == 0 {
		return
	}
	entries := make(map[int64]riderQueueEntry, len(saved))
	for _, entry := range saved {
		entries[entry.ID] = entry
	}
	var slots []int
	waiting := make(map[int64]QueuedRider, len(saved))
	for i, rider := range riders {
		if entry, ok := entries[rider.ID]; ok && rider.Since != nil && rider.queueSince.Equal(entry.Since) {
			slots = append(slots, i)
			rider.QueueAdjustment = entry.Adjustment
			waiting[rider.ID] = rider
		}
	}
	i := 0
	for _, entry := range saved {
		if rider, ok := waiting[entry.ID]; ok {
			riders[slots[i]] = rider
			i++
		}
	}
}

func (a *App) SetRiderQueue(ctx context.Context, branchID int64, in RiderQueueChange, actor Actor) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || utf8.RuneCountInString(in.Reason) > 80 {
		return ErrValidation("enter a queue change reason of 1 to 80 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&id); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		riders, _, err := readRiderQueue(ctx, tx, branchID)
		if err != nil {
			return err
		}
		var current []int64
		waiting := make(map[int64]QueuedRider, len(riders))
		for _, rider := range riders {
			if rider.Since != nil {
				current = append(current, rider.ID)
				waiting[rider.ID] = rider
			}
		}
		if !slices.Equal(current, in.Before) {
			return Err(http.StatusConflict, "RIDER_QUEUE_CHANGED", "the rider queue changed; check the latest order")
		}
		if len(in.Order) != len(current) {
			return ErrValidation("reorder the riders currently waiting")
		}
		for _, id := range in.Order {
			if _, ok := waiting[id]; !ok {
				return ErrValidation("reorder the riders currently waiting")
			}
			delete(waiting, id)
		}
		if slices.Equal(current, in.Order) {
			return nil
		}
		// who was moved by hand: those the desk names, of the riders whose
		// number changed; none named (or none of them changed), the fewest
		// that make the new order
		moved := map[int64]bool{}
		for _, id := range in.Moved {
			if i := slices.Index(in.Order, id); i < 0 {
				return ErrValidation("the riders moved are of those waiting")
			} else if slices.Index(current, id) != i {
				moved[id] = true
			}
		}
		if len(moved) == 0 {
			moved = fewestMoved(current, in.Order)
		}
		byID := make(map[int64]QueuedRider, len(riders))
		for _, rider := range riders {
			byID[rider.ID] = rider
		}
		saved := make([]riderQueueEntry, 0, len(current))
		for i, id := range in.Order {
			rider := byID[id]
			adjustment := rider.QueueAdjustment
			if moved[id] {
				adjustment = &RiderQueueAdjustment{From: slices.Index(current, id) + 1, To: i + 1, Reason: in.Reason}
			}
			saved = append(saved, riderQueueEntry{ID: id, Since: rider.queueSince, Adjustment: adjustment})
		}
		if _, err := tx.Exec(ctx, `UPDATE branches SET dispatch_rider_queue=$2::jsonb WHERE id=$1`, branchID, saved); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "dispatch.rider_queue", in); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}
