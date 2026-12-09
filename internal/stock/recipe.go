package stock

// RecipeLine is one row of an item's recipe (§6.2): Spec is the template
// choice (中杯, 大杯) the row is for, 0 for every spec; Only is "" or
// "takeout" (delivery and pickup) or "dine_in".
type RecipeLine struct {
	Stock int64
	Spec  int64
	Qty   int64
	Only  string
}

// OptLine is what a template choice does to the recipe: Add puts Qty more
// in per portion of the choice (加珍珠 +40 g); else Pct changes the row the
// recipe already has (少糖 −50%), and nothing when it has none.
type OptLine struct {
	Choice int64
	Stock  int64
	Add    bool
	Qty    int64
	Pct    int
	Only   string
}

// Semi is a semi-finished item that is not kept in stock: one batch of
// Batch is made of Parts, and what is sold is taken from the parts (§6.3).
type Semi struct {
	Batch int64
	Parts []Part
}

// Part is a stock item and how much of it.
type Part struct {
	Stock int64
	Qty   int64
}

// MaxDepth is how deep semi-finished items go (a semi made of a semi).
const MaxDepth = 2

func applies(only string, takeout bool) bool {
	return only == "" || (only == "takeout") == takeout
}

// Need is what one portion takes, by stock item: the recipe's rows for the
// spec chosen (or for every spec), the choices' changes and extras (chosen
// is template choice → portions), and semi-finished items that are not kept
// in stock taken from their parts.
func Need(rows []RecipeLine, opts []OptLine, chosen map[int64]int, takeout bool, semis map[int64]Semi) map[int64]int64 {
	need := map[int64]int64{}
	spec := map[int64]bool{} // a row for the spec chosen beats the row for every spec
	for _, r := range rows {
		if r.Spec != 0 && chosen[r.Spec] > 0 && applies(r.Only, takeout) {
			need[r.Stock] = r.Qty
			spec[r.Stock] = true
		}
	}
	for _, r := range rows {
		if r.Spec == 0 && !spec[r.Stock] && applies(r.Only, takeout) {
			need[r.Stock] = r.Qty
		}
	}
	for _, o := range opts {
		if !o.Add && chosen[o.Choice] > 0 && applies(o.Only, takeout) {
			if q, ok := need[o.Stock]; ok {
				need[o.Stock] = max(0, MulDiv(q, int64(100+o.Pct), 100))
			}
		}
	}
	for _, o := range opts {
		if o.Add && chosen[o.Choice] > 0 && applies(o.Only, takeout) {
			need[o.Stock] += o.Qty * int64(chosen[o.Choice])
		}
	}
	return Expand(need, semis)
}

// Expand takes semi-finished items that are not kept in stock from their
// parts, down to MaxDepth.
func Expand(need map[int64]int64, semis map[int64]Semi) map[int64]int64 {
	out := map[int64]int64{}
	var add func(id, q int64, depth int)
	add = func(id, q int64, depth int) {
		s, ok := semis[id]
		if !ok || depth >= MaxDepth || s.Batch <= 0 {
			out[id] += q
			return
		}
		for _, p := range s.Parts {
			add(p.Stock, MulDiv(q, p.Qty, s.Batch), depth+1)
		}
	}
	for id, q := range need {
		add(id, q, 0)
	}
	for id, q := range out {
		if q == 0 {
			delete(out, id)
		}
	}
	return out
}

// Loops says whether a semi-finished item is made of itself, or goes deeper
// than MaxDepth.
func Loops(id int64, semis map[int64]Semi) bool {
	var walk func(at int64, depth int) bool
	walk = func(at int64, depth int) bool {
		s, ok := semis[at]
		if !ok {
			return false
		}
		if depth > 0 && at == id || depth >= MaxDepth {
			return true
		}
		for _, p := range s.Parts {
			if walk(p.Stock, depth+1) {
				return true
			}
		}
		return false
	}
	return walk(id, 0)
}
