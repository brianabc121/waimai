package help

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

// Review bea0966 (docs/reviews/R13-bea0966.md §7.9), 第 9 批.

// B57a-12: a text written null or "" is no text, not one without a key.
func TestR13B9NoText(t *testing.T) {
	for in, want := range map[string]string{
		`{"label":"nav.orders","title":null}`: "", `{"label":"nav.orders","title":""}`: "",
		`{"title":"nav.orders"}`: `"title":"nav.orders"`, `{"title":{"zh":"订单"}}`: `"title":{"zh":"订单"}`,
	} {
		var e Entry
		if err := json.Unmarshal([]byte(in), &e); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(&e)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && (len(e.Title) != 0 || strings.Contains(string(b), `"title"`)) || !strings.Contains(string(b), want) {
			t.Errorf("%s goes out as %s", in, b)
		}
	}
}

// B57a-13: where a redirect or a guard goes is no route of its own, nor what
// the children after it hang from. B57a-14: a file cut off in the middle of a
// path is read as far as it goes.
func TestR13B9RoutesAreTheListsOwn(t *testing.T) {
	paths := func(src string) (out []string) {
		for _, r := range Routes(src) {
			out = append(out, r.Path)
		}
		return out
	}
	got := paths(`export const router = createRouter({
  routes: [
    { path: '/one', component: A },
    { path: '/gone', redirect: { path: '/merchant/orders' } },
    // an old address
    { path: '/asked', beforeEnter: () => ({ path: '/login' }), component: B },
    { // the desk
      path: '/desk', component: C, children: [
        { path: 'a', component: D, beforeEnter: to => { return { path: '/x' } } },
        { path: 'b', component: E },
      ] },
  ],
})`)
	want := []string{"/one", "/gone", "/asked", "/desk", "/desk/a", "/desk/b"}
	if !slices.Equal(got, want) {
		t.Errorf("routes\n got %v\nwant %v", got, want)
	}
	if got := paths("routes: [\n    { path: '/one', component: A },\n    { path: '/new"); !slices.Equal(got, []string{"/one"}) {
		t.Errorf("cut off: %v", got)
	}
}

// B57b-5: put together by the pieces they share, questions make the groups
// they made compared one by one; and three thousand of them take no time.
func TestR13B9AlikeAsBefore(t *testing.T) {
	const enough = 0.5
	heads := []string{"怎么", "在哪里", "为什么不能", "可以不可以", "how to ", "where is "}
	things := []string{"改价格", "改商品价格", "退款给顾客", "给顾客退款", "打印小票", "小票打印", "打印后厨小票", "发优惠券", "设置营业时间", "改营业时间", "add an item", "print a receipt", "print receipts"}
	tails := []string{"", "啊", "？", "，谢谢", " please"}
	r := rand.New(rand.NewSource(13))
	var qs []string
	for range 1500 {
		qs = append(qs, heads[r.Intn(len(heads))]+things[r.Intn(len(things))]+tails[r.Intn(len(tails))]+[]string{"", "", fmt.Sprint(r.Intn(40))}[r.Intn(3)])
	}
	a := NewAlike(enough)
	var firsts []string
	for _, q := range qs {
		want := slices.IndexFunc(firsts, func(f string) bool { return Norm(f) == Norm(q) || Similar(f, q) >= enough })
		if want < 0 {
			want = len(firsts)
			firsts = append(firsts, q)
		}
		if got := a.Of(q); got != want {
			t.Fatalf("%q is in group %d, compared one by one in %d", q, got, want)
		}
	}
	if len(firsts) < 5 || len(firsts) > 500 {
		t.Fatalf("%d groups: not a test of much", len(firsts))
	}
	// none like another
	at := time.Now()
	a = NewAlike(enough)
	for i := range 3000 {
		s := make([]rune, 14)
		for j := range s {
			s[j] = rune(0x4e00 + r.Intn(18000))
		}
		if a.Of(string(s)) != i {
			t.Fatal("two that share nothing are together")
		}
	}
	if d := time.Since(at); d > 5*time.Second {
		t.Fatalf("3000 questions took %v", d)
	}
}

// B57a-15: a route's pattern is made once.
func TestR13B9RoutePatternsKept(t *testing.T) {
	if routeRe("/o/:token") != routeRe("/o/:token") {
		t.Fatal("made again")
	}
	if !routeRe("/o/:token").MatchString("/o/abc") || routeRe("/o/:token").MatchString("/o/abc/x") {
		t.Fatal("another pattern")
	}
}
