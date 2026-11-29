package app_test

import (
	"context"
	"testing"
)

// Long jobs (reading a price-list image, translating a menu) have a lane of
// their own: the quick lane, which sends the texts and pushes, never picks one
// up, so a translation that takes ten minutes holds back no text (codex review
// 979ad91, M12).
func TestLongJobsHaveTheirOwnLane(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	_, err := a.DB.Exec(ctx, `DELETE FROM jobs WHERE status='pending'`)
	noErr(t, err)
	fake := &fakeSMS{}
	old := a.SMS
	a.SMS = fake
	t.Cleanup(func() { a.SMS = old })

	// the long job (an import whose file is gone: it ends at once) was queued
	// first and is due first
	var long int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO jobs (kind, payload, run_at) VALUES ('menu_import', '{"id": -1}', now() - interval '1 minute')
		RETURNING id`).Scan(&long))
	phone := "+639171230077"
	sms := addJob(t, phone, "your order is ready", "pending", 0)
	state := func(id int64) string {
		t.Helper()
		var s string
		noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM jobs WHERE id=$1`, id).Scan(&s))
		return s
	}

	n, err := a.RunJobLane(ctx, false)
	noErr(t, err)
	if n != 1 || len(fake.forPhone(phone)) != 1 || state(sms) != "done" || state(long) != "pending" {
		t.Fatalf("quick lane ran %d: text sent %d, text %s, long job %s", n, len(fake.forPhone(phone)), state(sms), state(long))
	}
	n, err = a.RunJobLane(ctx, true)
	noErr(t, err)
	if n != 1 || state(long) != "done" {
		t.Fatalf("long lane ran %d: long job %s", n, state(long))
	}
	// RunJobs still empties both
	sms2 := addJob(t, phone, "again", "pending", 0)
	_, err = a.DB.Exec(ctx, `INSERT INTO jobs (kind, payload) VALUES ('menu_import', '{"id": -2}')`)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE status='pending' AND run_at <= now()`).Scan(&left))
	if left != 0 || state(sms2) != "done" || len(fake.forPhone(phone)) != 2 {
		t.Fatalf("after RunJobs: %d pending, text %s", left, state(sms2))
	}
}
