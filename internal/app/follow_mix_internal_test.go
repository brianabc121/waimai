package app

import "testing"

// The order of a city's "推荐" with what the reader's followed accounts wrote
// mixed in (docs/FOLLOW_DESIGN.md GS40, GS41): of any six in a row no more
// than the rules' few are theirs, never the first; of one account one a
// page; with what is hot from afar no more than three of six are from past
// the city's circle; a longer window starts as a shorter one did; none shows
// twice; and with all read, those left follow the city's own, one an account.
func TestPlazaAssembleMix(t *testing.T) {
	city := func() []*postRow {
		var ps []*postRow
		for i := range 80 {
			// every fourth is hot from afar, every fifth a store's
			p := &postRow{far: i%4 == 3, brandID: int64(i % 5 / 4)}
			p.ID = int64(i + 1)
			ps = append(ps, p)
		}
		return ps
	}
	// 12 of the followed: of four people (two each of far ones) and a store
	followed := func() []*postRow {
		var ms []*postRow
		for i := range 12 {
			m := &postRow{mix: true, customerID: int64(900 + i%4), far: i%2 == 0}
			if i%4 == 3 {
				m.customerID, m.brandID = 0, 77
			}
			m.ID = int64(1000 + i)
			m.Followed = true
			ms = append(ms, m)
		}
		return ms
	}
	for _, mixMax := range []int{1, 2, 3, 9} {
		for _, farMax := range []int{0, 2, 3} {
			ps := city()
			short := plazaAssemble(ps[:30], false, farMax, followed(), mixMax)
			long := plazaAssemble(ps, false, farMax, followed(), mixMax)
			for i, p := range short {
				if long[i].ID != p.ID {
					t.Fatalf("mix %d, far %d, place %d: %d in the short window, %d in the long one", mixMax, farMax, i, p.ID, long[i].ID)
				}
			}
			if long[0].mix {
				t.Fatalf("mix %d: the first of the list is a followed account's", mixMax)
			}
			if !long[1].mix {
				t.Fatalf("mix %d: the second of the list is not a followed account's", mixMax)
			}
			most := min(mixMax, 3)
			for i := 0; i+6 <= len(long); i++ {
				mixed, far, hot := 0, 0, 0
				for _, p := range long[i : i+6] {
					if p.mix {
						mixed++
					}
					if p.far {
						far++
					}
					if p.far && !p.mix {
						hot++
					}
				}
				if mixed > most || far > plazaFarAll || hot > farMax {
					t.Fatalf("mix %d, far %d: %d followed, %d from afar (%d hot) of six at %d", mixMax, farMax, mixed, far, hot, i)
				}
			}
			seen := map[int64]bool{}
			for i := 0; i < len(long); i += plazaPageSize {
				on := map[[2]int64]bool{}
				for _, p := range long[i:min(i+plazaPageSize, len(long))] {
					if seen[p.ID] {
						t.Fatalf("mix %d: post %d shows twice", mixMax, p.ID)
					}
					seen[p.ID] = true
					if !p.mix {
						continue
					}
					if k := [2]int64{p.customerID, p.brandID}; on[k] {
						t.Fatalf("mix %d: two of account %v mixed in on the page at %d", mixMax, k, i)
					} else {
						on[k] = true
					}
				}
			}
		}
	}

	// none to mix, or the rules mix none: the list as it was
	ps := city()
	plain := plazaAssemble(ps, false, 2, nil, 0)
	for _, got := range [][]*postRow{plazaAssemble(ps, false, 2, nil, 2), plazaAssemble(ps, false, 2, followed(), 0)} {
		if len(got) != len(plain) {
			t.Fatalf("nothing to mix: %d shown, %d without", len(got), len(plain))
		}
		for i := range got {
			if got[i].ID != plain[i].ID {
				t.Fatalf("nothing to mix: place %d is %d, without it is %d", i, got[i].ID, plain[i].ID)
			}
		}
	}

	// one the city's list has anyway shows once: mixed in ahead of its place
	// there, or where the list has it when that comes first
	ps = city()
	ms := followed()
	ms[0].ID, ms[0].far = ps[9].ID, false
	ms[1].ID, ms[1].far = ps[0].ID, false
	out := plazaAssemble(ps, false, 2, ms, 2)
	times := map[int64]int{}
	for i, p := range out {
		times[p.ID]++
		if p.ID == ps[9].ID && (i != 1 || !p.mix) {
			t.Fatalf("what the city's list has tenth is at %d (mixed in: %v), want mixed in second", i, p.mix)
		}
		if p.ID == ps[0].ID && (i != 0 || p.mix) {
			t.Fatalf("what the city's list has first is at %d (mixed in: %v)", i, p.mix)
		}
	}
	if times[ps[9].ID] != 1 || times[ps[0].ID] != 1 {
		t.Fatalf("what the city's list has anyway shows %d and %d times", times[ps[9].ID], times[ps[0].ID])
	}

	// a city with little of its own: with all read, the followed left over
	// follow, the newest of each account, over the line "外地热门"
	few := city()[:4]
	few[3].far = true
	all := plazaAssemble(few, true, 0, followed(), 2)
	var ids []int64
	accounts := map[[2]int64]int{}
	for _, p := range all {
		ids = append(ids, p.ID)
		if p.mix {
			accounts[[2]int64{p.customerID, p.brandID}]++
		}
	}
	// 1, the followed's first, 2, 3, then one of each account not shown yet, then what is hot from afar
	if len(all) < 6 || all[1].ID != 1000 || !all[len(all)-1].FarHead || all[len(all)-1].ID != 4 {
		t.Fatalf("a small city's list: %v", ids)
	}
	for k, n := range accounts {
		if n > 1 {
			t.Fatalf("a small city's list has %d of account %v: %v", n, k, ids)
		}
	}
	if len(accounts) != 4 {
		t.Fatalf("a small city's list has %d of the 4 followed accounts: %v", len(accounts), ids)
	}

	// an empty city: the followed alone, one an account
	if got := plazaAssemble(nil, true, 2, followed(), 2); len(got) != 4 {
		t.Fatalf("an empty city shows %d of the followed, want one of each of 4 accounts", len(got))
	}
	if got := plazaAssemble(nil, false, 2, followed(), 2); len(got) != 0 {
		t.Fatalf("a list not read to its end shows %d of the followed after it", len(got))
	}
}
