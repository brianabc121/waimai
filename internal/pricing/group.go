package pricing

import "fmt"

// A group order (拼单, docs/USER_GROUP_DESIGN.md §12) is one ordinary order
// that several people of a group put their goods into; the one who started it
// pays the store. Nothing here changes what the order costs: it only says how
// much of the order's total each of them owes the one who paid (rules HD3 to
// HD7). The platform neither takes nor pays that money.

// GroupPerson is one person of a group order, in the order they came into
// it, the one who started it first.
type GroupPerson struct {
	// Goods is what the lines they added come to in the order as it is now:
	// each line's amount, less the discounts shared onto it, plus its share
	// of the service charge and (where tax is on top) of the tax; for a line
	// partly refunded, the part of that for the portions still there (HD3),
	// and of the portions given back what the refund did not give back for
	// them (HD6, GroupRefund).
	Goods int64
	// Head: at least one portion of a line they added is still on the order
	// (HD7). Only heads share the part of the order that is on no line.
	Head bool
}

// GroupLineGoods is a line's part of the order for the portions of it that
// are left (HD3): share is what the whole line comes to (amount − discount +
// service charge, + tax where it is on top), qty how many portions it had and
// left how many are not refunded. Rounded down: the cent that does not divide
// goes with the portions given back.
// A line of 3 at 100.00 with 2 left → 66.66; nothing left → 0.
func GroupLineGoods(share int64, qty, left int) int64 {
	if share <= 0 || qty <= 0 || left <= 0 {
		return 0
	}
	if left >= qty {
		return share
	}
	return MulDivFloor(share, int64(left), int64(qty))
}

// GroupRefund is how a refund comes off the goods of those whose portions it
// gave back (HD6). portions[i] is what the portions of line i that this
// refund gave back came to in the order (GroupLineGoods before the refund
// less after it); amount is what was given back.
//
// It returns off, what comes off each line's portions (never more than they
// came to), and over, what the refund gave back beyond the lines themselves:
// the fees that go back with the last dish (sample S11), or the part of a
// promotion the rest of the order keeps. That part was on nobody's lines: it
// comes off the whole-order part (GroupSplit, by itself: total is less by
// all of the refund).
//
// A refund of less than the portions came to — the store gave back less, or
// the order lost a promotion with them — is shared over them by the largest
// remainder (Share), and what it did not give back stays with those who
// added them: portions[i] − off[i].
//
// HD-S8: a tea that came to 83.57, 50.00 given back → 50.00 off, 33.57 stays
// with the one who added it, nothing over.
// HD-S6: the same tea, 90.00 given back → 83.57 off, 6.43 over.
func GroupRefund(amount int64, portions []int64) (off []int64, over int64) {
	off = make([]int64, len(portions))
	var sum int64
	all := make([]bool, len(portions))
	for i, p := range portions {
		off[i], all[i] = max(0, p), true
		sum += off[i]
	}
	amount = max(0, amount)
	if amount >= sum {
		return off, amount - sum
	}
	return Share(amount, off, all), 0
}

// CheckGroupRefund verifies what a refund took off each line's portions
// (HD6) on its own arithmetic and returns one line per broken rule.
func CheckGroupRefund(amount int64, portions, off []int64) []string {
	var bad []string
	fail := func(f string, a ...any) { bad = append(bad, fmt.Sprintf(f, a...)) }
	if len(off) != len(portions) {
		fail("HD6 %d amounts for %d lines", len(off), len(portions))
		return bad
	}
	var sum, took int64
	for i, p := range portions {
		if p < 0 {
			fail("HD6 line %d: portions come to %d", i, p)
		}
		if off[i] < 0 || off[i] > p {
			fail("HD6 line %d: %d off portions of %d", i, off[i], p)
		}
		sum += p
		took += off[i]
	}
	// all of the refund comes off the lines, up to what they came to
	if want := min(max(0, amount), sum); took != want {
		fail("HD6 %d came off the lines, the refund is %d and they came to %d", took, amount, sum)
	}
	if amount < sum && sum > 0 {
		// within a cent of the exact proportion
		for i, p := range portions {
			if offShare(off[i], sum, amount, p) {
				fail("HD6 line %d: %d off, not %d × %d / %d", i, off[i], amount, p, sum)
			}
		}
	}
	return bad
}

// GroupSplit is what each person of a group order owes the one who paid it,
// of total (the order's amount to pay, less what was refunded since). It
// returns each one's amount and the whole-order part: what of total is on
// nobody's lines (the delivery fee less its discounts, the packaging fee and
// its tax; less what the platform paid, a round-off and cash rounding, which
// the engine takes off the order and not off its lines).
//
// HD4: a whole-order part of 0 or more is shared by the head, evenly: each
// head ⌊part ÷ heads⌋, and the cents that do not divide one each to the
// first heads in the order they came (the largest remainder with equal
// weights). With no head left it stays with the first person, who paid.
//
// HD4a: a whole-order part below 0 (the platform's coupon or a round-off was
// more than the fees) comes off everyone's goods in proportion to them, by
// the largest remainder like every discount (Share): nobody owes less than 0.
//
// HD5: the amounts add up to total, to the cent, and none is below 0.
//
// HD-S1: goods 139.29 / 167.14 / 83.57 of 439.00 → whole 49.00 → 16.34 /
// 16.33 / 16.33 → 155.63 / 183.47 / 99.90.
func GroupSplit(total int64, people []GroupPerson) (due []int64, whole int64) {
	due = make([]int64, len(people))
	if len(people) == 0 {
		return due, total
	}
	var goods int64
	var heads []int
	weights := make([]int64, len(people))
	all := make([]bool, len(people))
	for i, p := range people {
		due[i] = max(0, p.Goods)
		weights[i], all[i] = due[i], true
		goods += due[i]
		if p.Head {
			heads = append(heads, i)
		}
	}
	whole = total - goods
	switch {
	case whole < 0:
		for i, off := range Share(-whole, weights, all) {
			due[i] -= off
		}
	case len(heads) == 0:
		due[0] += whole
	default:
		n := int64(len(heads))
		each, odd := whole/n, whole%n
		for k, i := range heads {
			due[i] += each
			if int64(k) < odd {
				due[i]++
			}
		}
	}
	return due, whole
}

// CheckGroupSplit verifies a split against rules HD3 to HD5 on its own
// arithmetic and returns one line per broken rule (nil when all hold), as
// Check does for a priced order.
func CheckGroupSplit(total int64, people []GroupPerson, due []int64) []string {
	var bad []string
	fail := func(f string, a ...any) { bad = append(bad, fmt.Sprintf(f, a...)) }
	if len(due) != len(people) {
		fail("HD5 %d amounts for %d people", len(due), len(people))
		return bad
	}
	if total < 0 {
		fail("HD5 the amount to share is %d", total)
	}
	var sum, goods int64
	heads := 0
	for i, p := range people {
		if p.Goods < 0 {
			fail("HD3 person %d: goods %d", i, p.Goods)
		}
		if due[i] < 0 {
			fail("HD5 person %d owes %d", i, due[i])
		}
		sum += due[i]
		goods += p.Goods
		if p.Head {
			heads++
		}
	}
	// HD5 to the cent
	if sum != total {
		fail("HD5 the people owe %d together, the order is %d", sum, total)
	}
	whole := total - goods
	switch {
	case whole < 0:
		// HD4a each one's goods less their part of what is over, within a
		// cent of the exact proportion and never more than their goods
		for i, p := range people {
			off := p.Goods - due[i]
			if off < 0 || off > p.Goods {
				fail("HD4a person %d: %d off goods of %d", i, off, p.Goods)
				continue
			}
			// |off × goods − (−whole) × p.Goods| < goods
			if goods > 0 && offShare(off, goods, -whole, p.Goods) {
				fail("HD4a person %d: %d off, not %d × %d / %d", i, off, -whole, p.Goods, goods)
			}
		}
	case heads == 0:
		// nobody left to share it: the one who paid keeps it
		for i, p := range people {
			want := p.Goods
			if i == 0 {
				want += whole
			}
			if due[i] != want {
				fail("HD4 person %d owes %d, not %d (no head left)", i, due[i], want)
			}
		}
	default:
		// HD4 even shares for the heads, the odd cents to the first of them
		each, odd := whole/int64(heads), whole%int64(heads)
		k := int64(0)
		for i, p := range people {
			want := p.Goods
			if p.Head {
				want += each
				if k < odd {
					want++
				}
				k++
			}
			if due[i] != want {
				fail("HD4 person %d owes %d, not %d", i, due[i], want)
			}
		}
	}
	return bad
}

// GroupTreat is what each person of a group order owes the one who paid it
// when that one treats everyone (我请客, HD8, docs/MERCHANT_GROUP_ORDER_DESIGN.md
// FX9): the others nothing, the one who started it all of total, so the
// amounts still add up to the order to the cent (HD5). What each of them
// ordered is still GroupSplit's due, only shown to the one who paid.
// HD-S11: HD-S1 treated → 439.00 / 0 / 0.
func GroupTreat(total int64, n int) []int64 {
	owe := make([]int64, n)
	if n > 0 {
		owe[0] = total
	}
	return owe
}

// CheckGroupTreat verifies what the people of a group order its starter
// treats owe (HD8) and returns one line per broken rule (nil when all hold).
func CheckGroupTreat(total int64, owe []int64) []string {
	var bad []string
	if len(owe) == 0 {
		return []string{"HD8 nobody owes the order"}
	}
	if owe[0] != total {
		bad = append(bad, fmt.Sprintf("HD8 the one who treats owes %d, the order is %d", owe[0], total))
	}
	for i, v := range owe[1:] {
		if v != 0 {
			bad = append(bad, fmt.Sprintf("HD8 person %d owes %d of an order they were treated to", i+1, v))
		}
	}
	return bad
}
