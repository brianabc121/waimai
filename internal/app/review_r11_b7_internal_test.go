package app

import (
	"net/http"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Code review R11 (main 21f1e0c), batch 7: the rest of the server. The
// small rules that need no database.

// B01-9: a platform coupon is one country's at most, a province's or some
// stores' when it says so: its message said "any store on the platform".
func TestReviewR11B7WhereAPlatformCouponWorks(t *testing.T) {
	for _, c := range []struct {
		country, province string
		stores            int
		zh, en            string
	}{
		{"Philippines", "", 0, "限Philippines店铺使用", "Stores in Philippines"},
		{"Philippines", "Cebu", 0, "限Philippines Cebu店铺使用", "Stores in Philippines Cebu"},
		{"Philippines", "Cebu", 2, "限Philippines Cebu的指定店铺使用", "Some stores in Philippines Cebu only"},
		{"", "", 3, "限指定店铺使用", "Some stores only"},
		{"", "", 0, "全平台通用", "Any store on the platform"},
	} {
		if zh, en := platformWhere(c.country, c.province, "only", c.stores); zh != c.zh || en != c.en {
			t.Errorf("platformWhere(%q, %q, %d) = %q, %q; want %q, %q", c.country, c.province, c.stores, zh, en, c.zh, c.en)
		}
	}
}

// B09…B12a-7: a look kept with an older version of the same major is drawn
// with the template as it is now; a newer one, or another major, is not.
func TestReviewR11B7ThemeVersionFollows(t *testing.T) {
	for _, c := range []struct {
		v, now string
		want   bool
	}{
		{"1.0.0", "1.0.2", true}, {"1.0.2", "1.0.2", true}, {"1.1.9", "1.2.0", true},
		{"1.0.3", "1.0.2", false}, {"1.3.0", "1.2.9", false}, {"2.0.0", "1.9.9", false}, {"0.9.0", "1.0.0", false},
		{"1.0", "1.0.0", false}, {"", "1.0.0", false}, {"1.0.x", "1.0.0", false},
	} {
		if got := themeVersionFollows(c.v, c.now); got != c.want {
			t.Errorf("themeVersionFollows(%q, %q) = %v, want %v", c.v, c.now, got, c.want)
		}
	}
}

// B09…B12a-10: a store's copy called "X 2" is named as the head office's
// "X" only when the store has another template called X; with none it was
// left "X 2" for good when the head office renamed "X 2" to "X".
func TestReviewR11B7CopyNamedByNumber(t *testing.T) {
	alone := &tplCopy{HQID: 7, Name: "加料 2", names: map[string][]int64{"加料 2": {7}}}
	if copyNamed(alone, "加料") {
		t.Error(`"加料 2" with no other "加料" at the store is not the head office's name`)
	}
	beside := &tplCopy{HQID: 7, Name: "加料 2", names: map[string][]int64{"加料 2": {7}, "加料": {0}}}
	if !copyNamed(beside, "加料") {
		t.Error(`"加料 2" beside the store's own "加料" is as ensureCopy names it`)
	}
	same := &tplCopy{HQID: 7, Name: "加料", names: map[string][]int64{"加料": {7}}}
	if !copyNamed(same, "加料") {
		t.Error("the same name is the head office's")
	}
	other := &tplCopy{HQID: 7, Name: "加料 大", names: map[string][]int64{"加料 大": {7}, "加料": {0}}}
	if copyNamed(other, "加料") {
		t.Error(`"加料 大" is a name the store gave`)
	}
}

// B12b…B16-7: leave given by the anniversary, the first after six months.
// The second year's came six months late, told by when the first was made.
func TestReviewR11B7AnniversaryAfterTheFirstGrant(t *testing.T) {
	const first = "H2026-07-01" // hired 2026-01-01, the kind is given after 6 months
	for _, c := range []struct {
		last, key string
		tooSoon   bool
		why       string
	}{
		{first, "H2027-01-01", false, "the first anniversary follows the grant of the day the months were served"},
		{"H2027-01-01", "H2028-01-01", false, "a year after the last"},
		{"H2027-01-01", "H2027-07-01", true, "half a year after an anniversary"},
		{"H2027-01-01", "H2027-12-31", false, "the anniversary moved a day by a leap year"},
		{first, first, true, "the same grant again"},
		{"H2026-01-01", "H2026-01-01", true, "the same day"},
	} {
		if got := grantTooSoon(c.last, c.key, first); got != c.tooSoon {
			t.Errorf("grantTooSoon(%s, %s) = %v: %s", c.last, c.key, got, c.why)
		}
	}
	// a kind with no wait: the first grant is an anniversary itself
	if !grantTooSoon("H2027-01-01", "H2027-06-01", "H2026-01-01") {
		t.Error("five months after an anniversary is too soon")
	}
}

// B12b…B16-15, -16: an email has a Message-ID of the sender's domain, and
// the address in the log keeps its first letter whole.
func TestReviewR11B7MailIDAndMaskedAddress(t *testing.T) {
	msg := string(mailMessage("河马点餐 <no-reply@mail.example.com>", mailJob{To: "a@b.co", Subject: "验证码", Body: "123456"}))
	head, _, _ := strings.Cut(msg, "\r\n\r\n")
	var id string
	for _, l := range strings.Split(head, "\r\n") {
		if v, ok := strings.CutPrefix(l, "Message-ID: "); ok {
			id = v
		}
	}
	if !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@mail.example.com>") || len(id) < 40 {
		t.Fatalf("Message-ID = %q in\n%s", id, head)
	}
	other := string(mailMessage("no-reply@mail.example.com", mailJob{To: "a@b.co", Subject: "x", Body: "y"}))
	if strings.Contains(other, id) {
		t.Error("two emails have the same Message-ID")
	}
	for in, want := range map[string]string{"张三@example.com": "张•••@example.com", "amy@example.com": "a•••@example.com", "@x.com": "•••", "nobody": "•••"} {
		if got := maskEmail(in); got != want {
			t.Errorf("maskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

// B28…B30-3: an answer about who asks (the account is not an owner yet, the
// key file is not up) is asked again when it is about the platform's own
// account or host, like a fault of the engine's; from a store's own domain
// it is that host's refusal (review 5b80f72 B28a-2 stays); an answer about
// the address is never asked again.
func TestReviewR11B7SearchEngineSaysWhoAreYou(t *testing.T) {
	for _, s := range []int{0, http.StatusTooManyRequests, http.StatusRequestTimeout, 500, 503} {
		if !notifyAgain(s, true) || !notifyAgain(s, false) {
			t.Errorf("%d should be asked again", s)
		}
	}
	// who asks: the platform's own account or host is asked again once it
	// is put right; a store's own domain is that host's refusal
	for _, s := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		if !notifyAgain(s, true) {
			t.Errorf("%d about the platform's own account should be asked again", s)
		}
		if notifyAgain(s, false) {
			t.Errorf("%d from a store's own domain keeps the others waiting", s)
		}
	}
	for _, s := range []int{200, 202, http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity} {
		if notifyAgain(s, true) || notifyAgain(s, false) {
			t.Errorf("%d is an answer", s)
		}
	}
}

// B28…B30-12: a store's number on the pages search engines read keeps its
// extension.
func TestReviewR11B7PhoneShownWithItsExtension(t *testing.T) {
	if got := phoneShown("+63281234567", "12", "en"); got != "+63 2 8123 4567 ext. 12" {
		t.Errorf("English: %q", got)
	}
	if got := phoneShown("+63281234567", "12", "zh-Hant"); got != "+63 2 8123 4567 转 12" {
		t.Errorf("Chinese: %q", got)
	}
	if got := phoneShown("+63281234567", "", "en"); got != "+63 2 8123 4567" {
		t.Errorf("no extension: %q", got)
	}
	if got := telExt("+63281234567", "12"); got != "+63281234567;ext=12" {
		t.Errorf("for a machine: %q", got)
	}
	if got := telExt("+63281234567", ""); got != "+63281234567" {
		t.Errorf("for a machine, none: %q", got)
	}
}

// B40-2: half a number typed with its code and the 0 dialled at home after
// it, or the code twice, is looked for as it stands in the numbers kept.
func TestReviewR11B7SearchForHalfANumber(t *testing.T) {
	for in, want := range map[string]string{
		"+63 0917 12":   "6391712",
		"+63 63 917 1":  "639171",
		"0063 0917 12":  "6391712",
		"+63 917 1":     "639171",
		"+39 06 1234":   "39061234", // Italy's numbers keep their 0
		"+86 138 0000":  "861380000",
		"+63 0917 123":  "63917123",
		"0917 123":      "917123",
		"+63 (0) 917 1": "639171",
	} {
		if got := phoneSearch(in); got != want {
			t.Errorf("phoneSearch(%q) = %q, want %q", in, got, want)
		}
	}
}

// B40-9: an extension in a box of its own is read as one in the number is:
// digits of any script, up to eight.
func TestReviewR11B7ExtensionInItsOwnBox(t *testing.T) {
	for _, c := range []struct{ raw, ext, want string }{
		{"(02) 8123 4567", "１２", "12"},
		{"(02) 8123 4567", "๑๒", "12"},
		{"(02) 8123 4567 转 12345678", "", "12345678"},
		{"(02) 8123 4567", "12345678", "12345678"},
		{"(02) 8123 4567 ext 7", " 9 ", "9"},
	} {
		e164, ext, err := bizPhone(c.raw, c.ext, "PH")
		if err != nil || e164 != "+63281234567" || ext != c.want {
			t.Errorf("bizPhone(%q, %q) = %q, %q, %v; want the extension %q", c.raw, c.ext, e164, ext, err, c.want)
		}
	}
	for _, bad := range []string{"12a", "123456789", "1 2"} {
		if _, _, err := bizPhone("(02) 8123 4567", bad, "PH"); err == nil {
			t.Errorf("the extension %q should be refused", bad)
		}
	}
}

// The comparison of forwarders (found with F08+F09a+F09b-4): a line by
// volume priced with no size is only its least. It comes after the
// estimates by price, and its price is neither the best nor the worst of
// the list as a whole.
func TestReviewR11B7LeastIsNotAnEstimate(t *testing.T) {
	line := func(id int64, calc string) *ParcelLine {
		return &ParcelLine{ID: id, Plan: pricing.LinePlan{Calc: calc}}
	}
	sea := &ShipOffer{Line: line(1, pricing.CalcVolume), LineQuote: LineQuote{Total: 90000}, From: true, id: 1, days: 20}
	air := &ShipOffer{Line: line(2, pricing.CalcTiers), LineQuote: LineQuote{Total: 190000}, id: 2, days: 20}
	air2 := &ShipOffer{Line: line(3, pricing.CalcTiers), LineQuote: LineQuote{Total: 210000}, id: 3, days: 20}
	offs := []*ShipOffer{sea, air2, air}
	rankOffers(offs, "price")
	if offs[0] != air || offs[1] != air2 || offs[2] != sea {
		t.Fatalf("by price: %d, %d, %d; want the estimates first, the least last", offs[0].id, offs[1].id, offs[2].id)
	}
	offs = []*ShipOffer{sea, air2, air}
	rankOffers(offs, "")
	if offs[0] != air {
		t.Fatalf("as a whole the cheapest estimate comes first, got %d (scores %v %v %v)", offs[0].id, sea.score, air.score, air2.score)
	}
	if !(air.score > sea.score && sea.score > air2.score) {
		t.Errorf("a price not known is between the best and the worst: sea %v, air %v, air2 %v", sea.score, air.score, air2.score)
	}
	// only lines by volume: no fault, their order by the least
	only := []*ShipOffer{{Line: line(5, pricing.CalcVolume), LineQuote: LineQuote{Total: 200}, From: true, id: 5}, {Line: line(4, pricing.CalcVolume), LineQuote: LineQuote{Total: 100}, From: true, id: 4}}
	rankOffers(only, "")
	rankOffers(only, "price")
	if only[0].id != 4 {
		t.Errorf("among the least: %d first", only[0].id)
	}
}
