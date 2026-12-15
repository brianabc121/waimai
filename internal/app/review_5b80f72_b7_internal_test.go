package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Review 5b80f72, batch 7: what needs no database.

// B11-14: a required free template with fewer tags left than it asks for
// (some sold out) asks for as many as are left, or the good could not be
// ordered at all.
func TestReviewB7FreeTemplateSoldOut(t *testing.T) {
	tpl := &OptionTemplate{ID: 1, Purpose: PurposeFlavor, Title: "温度", MinSelect: 2, MaxSelect: 2, Items: []OptionItem{
		{ID: 1, Name: "少冰", Active: true, SoldOut: true}, {ID: 2, Name: "去冰", Active: true}, {ID: 3, Name: "常温", Active: true, SoldOut: true}}}
	g := tpl.offer(templatePos(0))
	if len(g.Tags) != 1 || g.MinSelect != 1 {
		t.Fatalf("offered %d tags, at least %d", len(g.Tags), g.MinSelect)
	}
	if _, err := pickTags([]NoteGroup{g}, []int64{2}, nil); err != nil {
		t.Fatalf("the one left cannot be picked: %v", err)
	}
	// all there: as many as it asks
	tpl.Items[0].SoldOut, tpl.Items[2].SoldOut = false, false
	if g := tpl.offer(templatePos(0)); g.MinSelect != 2 {
		t.Fatalf("all on sale, at least %d", g.MinSelect)
	}
}

// B12b-16: the debug budget takes neither NaN nor less than a cent.
func TestReviewB7DebugBudget(t *testing.T) {
	for _, v := range []string{"NaN", "nan", "0.001", "0", "-1", "10001"} {
		if err := checkSetting("ASSISTANT_DEBUG_DAILY_USD", v); err == nil {
			t.Fatalf("%q was taken", v)
		}
	}
	for _, v := range []string{"0.01", "20", "10000"} {
		if err := checkSetting("ASSISTANT_DEBUG_RUN_USD", v); err != nil {
			t.Fatalf("%q refused: %v", v, err)
		}
	}
}

// B12b-17: a NUL goes from what is searched for and what goes into a text
// column.
func TestReviewB7NoNUL(t *testing.T) {
	if got := SearchText(" a\x00b ", 10); got != "ab" {
		t.Fatalf("search %q", got)
	}
	if got := SearchText("\x00", 10); got != "" {
		t.Fatalf("search of a NUL %q", got)
	}
	if got := truncate("bad\x00message\xff", 500); strings.ContainsRune(got, 0) || got != "badmessage�" {
		t.Fatalf("truncate %q", got)
	}
}

// B12b-8: only a value that never opens here is unreadable; a data key that
// could not be read for now is an error to try again.
func TestReviewB7SealUnreadable(t *testing.T) {
	var a App
	_, err := a.open(context.Background(), "setting:X", []byte("not sealed"))
	if !sealUnreadable(err) {
		t.Fatalf("not a sealed value: %v", err)
	}
	v := &vault{masterID: "this"}
	if _, err := v.unwrap("settings", time.Time{}, []byte("x"), "another"); !sealUnreadable(err) {
		t.Fatalf("another DATA_KEY: %v", err)
	}
	if !sealUnreadable(fmt.Errorf("load: %w", ErrSealedGone)) {
		t.Fatal("a destroyed key")
	}
	for _, err := range []error{context.DeadlineExceeded, errors.New("conn reset"), nil} {
		if sealUnreadable(err) {
			t.Fatalf("%v taken as never opening", err)
		}
	}
}
