package app

import (
	"maps"
	"testing"
)

// The clawback shared out by the bonus each store used (W50, B-S44).
func TestShareClawback(t *testing.T) {
	for _, c := range []struct {
		name string
		k    int64
		used map[int64]int64
		at   int64
		want map[int64]int64
	}{
		{"B-S44: the cent left to the store that used the most", 3810, map[int64]int64{2: 8250, 3: 1560}, 1, map[int64]int64{2: 3205, 3: 605}},
		{"a tie: the lowest id", 1, map[int64]int64{5: 10, 3: 10}, 1, map[int64]int64{3: 1, 5: 0}},
		{"all of it used at one store", 3000, map[int64]int64{4: 3000}, 1, map[int64]int64{4: 3000}},
		{"nothing used: the store that paid back", 100, map[int64]int64{}, 7, map[int64]int64{7: 100}},
		{"given back more than used somewhere: not a share", 7, map[int64]int64{2: -5, 3: 10}, 1, map[int64]int64{3: 7}},
		{"three ways", 100, map[int64]int64{1: 1, 2: 1, 3: 1}, 9, map[int64]int64{1: 34, 2: 33, 3: 33}},
	} {
		if got := shareClawback(c.k, c.used, c.at); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, hand-worked %v", c.name, got, c.want)
		}
	}
}
