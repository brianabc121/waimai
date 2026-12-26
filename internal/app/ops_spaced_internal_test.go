package app

import "testing"

// In 推荐 at most one post of the platform's accounts in any five
// (docs/OPS_API_DESIGN.md YY39): the ones that come too soon move down.
func TestOpsSpaced(t *testing.T) {
	mk := func(spec string) []*postRow {
		var l []*postRow
		for i, c := range spec {
			p := &postRow{}
			p.ID = int64(i + 1)
			if c == 'o' {
				p.Src = &OpsSrc{Name: "平台自己拍摄"}
			}
			l = append(l, p)
		}
		return l
	}
	shape := func(l []*postRow) string {
		s := ""
		for _, p := range l {
			if p.Src != nil {
				s += "o"
			} else {
				s += "r"
			}
		}
		return s
	}
	for _, c := range []struct {
		in, done, more string
	}{
		{"rrrrrrrr", "rrrrrrrr", "rrrrrrrr"},
		{"oorrrrrr", "orrrrorr", "orrrrorr"},
		{"ooorrrrrrrrr", "orrrrorrrror", "orrrrorrrror"},
		{"rooo", "rooo", "ro"},
		{"rorrrro", "rorrrro", "rorrrro"},
	} {
		if got := shape(opsSpaced(mk(c.in), true)); got != c.done {
			t.Errorf("%s, the whole list: %s, want %s", c.in, got, c.done)
		}
		if got := shape(opsSpaced(mk(c.in), false)); got != c.more {
			t.Errorf("%s, more to come: %s, want %s", c.in, got, c.more)
		}
	}
	// the order of each kind stays
	l := opsSpaced(mk("oorrrrrr"), true)
	if l[0].ID != 1 || l[5].ID != 2 {
		t.Fatalf("the first first: %d, %d", l[0].ID, l[5].ID)
	}
}
