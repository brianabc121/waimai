package app

import (
	"slices"
	"testing"
)

// review R38: the token usage export takes no cell for a formula
func TestCSVRowNoFormulas(t *testing.T) {
	got := csvRow([]string{"=1+1", "+cmd|' /C calc'!A0", "@SUM(A1)", "-x", "-12.5", "+63917", "ok", ""})
	want := []string{"'=1+1", "'+cmd|' /C calc'!A0", "'@SUM(A1)", "'-x", "-12.5", "+63917", "ok", ""}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}
