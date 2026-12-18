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
		saved := make([]riderQueueEntry, 0, len(current))
		for i, id := range in.Order {
			rider, ok := waiting[id]
			if !ok {
				return ErrValidation("reorder the riders currently waiting")
			}
			delete(waiting, id)
			from, to := slices.Index(current, id)+1, i+1
			adjustment := rider.QueueAdjustment
			if from != to {
				adjustment = &RiderQueueAdjustment{From: from, To: to, Reason: in.Reason}
			}
			saved = append(saved, riderQueueEntry{ID: id, Since: rider.queueSince, Adjustment: adjustment})
		}
		if slices.Equal(current, in.Order) {
			return nil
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
