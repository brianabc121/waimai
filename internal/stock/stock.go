// Package stock is the arithmetic of inventory (docs/INVENTORY_DESIGN.md
// §14.1 and the KC rules of docs/PRICING_CHECK.md §2.2g): moving average
// cost, what goes out and what comes back, a book below zero and the cost
// adjustment when goods arrive, and what one portion of an item takes.
//
// Quantities are in thousandths of the stock item's base unit (1 g is
// 1000), so half a lemon is a whole number; amounts are in cents.
package stock

import "math/big"

// Milli is one base unit (1 g, 1 ml, 1 piece).
const Milli = 1000

// Level is one stock item in one store: what the book says, what it is
// worth, and the last purchase (LastAmt for LastQty), which prices a book
// below zero (KC3).
type Level struct {
	Qty     int64 `json:"qty"`
	Amount  int64 `json:"amount"`
	LastAmt int64 `json:"last_amt"`
	LastQty int64 `json:"last_qty"`
}

// MulDiv is a×b÷c rounded half away from zero, without overflowing.
func MulDiv(a, b, c int64) int64 {
	if c == 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	neg := (n.Sign() < 0) != (d.Sign() < 0)
	n.Abs(n)
	d.Abs(d)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	if r.Lsh(r, 1).Cmp(d) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	return q.Int64()
}

// AtLast is what q is worth at the last purchase price; 0 when the item was
// never bought (the report marks it "没进价").
func (l Level) AtLast(q int64) int64 {
	if l.LastQty <= 0 {
		return 0
	}
	return MulDiv(q, l.LastAmt, l.LastQty)
}

// Worth is what q of it is worth now: at the average cost while the book is
// above zero, else at the last purchase price (a count gain, KC9).
func (l Level) Worth(q int64) int64 {
	if l.Qty > 0 {
		return MulDiv(q, l.Amount, l.Qty)
	}
	return l.AtLast(q)
}

// Out takes q (> 0) out at the average cost (KC4) and says what it took:
// round(q × amount ÷ qty); exactly what is left takes all of the amount;
// past zero, what is missing is priced at the last purchase, so a book
// below zero is always worth qty × the last price (KC3).
func Out(l Level, q int64) (Level, int64) {
	n := l.Qty - q
	var amt int64
	switch {
	case l.Qty > 0 && n > 0:
		amt = MulDiv(q, l.Amount, l.Qty)
	case l.Qty > 0 && n == 0:
		amt = l.Amount
	default:
		amt = l.Amount - l.AtLast(n)
	}
	l.Qty, l.Amount = n, l.Amount-amt
	return l, amt
}

// In puts q (> 0) in, worth amt. A purchase (a receipt, the opening stock)
// sets the last price first. It returns the cost adjustment (成本补差) to
// post with it (§14.1, sample KC-S3): a book below zero is made good at the
// price of what came in, and the difference between that and what the
// missing goods were taken out at goes to this period's cost. The amount
// afterwards is the old amount + amt + the adjustment.
func In(l Level, q, amt int64, purchase bool) (Level, int64) {
	if purchase {
		l.LastAmt, l.LastQty = amt, q
	}
	n := l.Qty + q
	var adj int64
	if l.Qty < 0 {
		target := l.AtLast(n)
		if n > 0 {
			target = MulDiv(n, amt, q)
		}
		adj = target - (l.Amount + amt)
	}
	l.Qty, l.Amount = n, l.Amount+amt+adj
	return l, adj
}

// Back takes q (> 0) back out at amt, what it came in at (a receipt
// corrected, §9.3), and returns the cost adjustment that keeps the book as
// KC3 says: at zero or below, or above zero but worth less than nothing,
// the book is set to its quantity at the last purchase price (0 when it
// was never bought) and the difference goes to this period's cost.
func Back(l Level, q, amt int64) (Level, int64) {
	l.Qty, l.Amount = l.Qty-q, l.Amount-amt
	var adj int64
	if l.Qty <= 0 || l.Amount < 0 {
		adj = l.AtLast(l.Qty) - l.Amount
	}
	l.Amount += adj
	return l, adj
}

// Share is k of left portions of what a line took (qty, amt) when part of
// it is given back (KC4, sample KC-S4): in proportion, and the last of it
// takes all that is left.
func Share(qty, amt int64, k, left int) (int64, int64) {
	if k >= left {
		return qty, amt
	}
	return MulDiv(qty, int64(k), int64(left)), MulDiv(amt, int64(k), int64(left))
}

// Left is how many portions the book can still make when one takes per
// (还能做): rounded down, never below 0.
func Left(qty, per int64) int64 {
	if per <= 0 {
		return -1
	}
	if qty <= 0 {
		return 0
	}
	return qty / per
}

// Spread shares d cents (a note's whole-note discount, negative, or tax
// added below its lines, positive) among lines of amounts a (cents), in
// proportion (KC17, docs/INVOICE_SCAN_DESIGN.md §7.3): only the lines in
// take part (a line given for nothing, all refused or at 0 does not). Each
// gets d × aᵢ ÷ Σa rounded toward zero; the cents left go one each to the
// lines of the largest fractions (the same fraction: the larger amount,
// then the earlier line). What is shared adds up to d to the cent; nil
// when no line takes part or a line would go below 0.
func Spread(d int64, a []int64, in []bool) []int64 {
	out := make([]int64, len(a))
	if d == 0 {
		return out
	}
	sum := new(big.Int)
	for i, x := range a {
		if in[i] && x > 0 {
			sum.Add(sum, big.NewInt(x))
		}
	}
	if sum.Sign() == 0 {
		return nil
	}
	type part struct {
		i    int
		frac *big.Int
	}
	var parts []part
	left := d
	for i, x := range a {
		if !in[i] || x <= 0 {
			continue
		}
		n := new(big.Int).Mul(big.NewInt(d), big.NewInt(x))
		q, r := new(big.Int).QuoRem(n, sum, new(big.Int))
		out[i] = q.Int64()
		left -= out[i]
		parts = append(parts, part{i, r.Abs(r)})
	}
	// the cents left, by the largest fraction first
	for k := 1; k < len(parts); k++ {
		for j := k; j > 0; j-- {
			p, q := parts[j-1], parts[j]
			c := q.frac.Cmp(p.frac)
			if c > 0 || c == 0 && (a[q.i] > a[p.i] || a[q.i] == a[p.i] && q.i < p.i) {
				parts[j-1], parts[j] = q, p
				continue
			}
			break
		}
	}
	one := int64(1)
	if left < 0 {
		one = -1
	}
	for k := 0; left != 0; k++ {
		out[parts[k%len(parts)].i] += one
		left -= one
	}
	for i, x := range a {
		if in[i] && x > 0 && x+out[i] < 0 {
			return nil
		}
	}
	return out
}
