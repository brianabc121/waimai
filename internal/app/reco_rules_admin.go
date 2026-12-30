package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's page "推荐规则" (docs/PLAZA_RECO_DESIGN.md §12.2): the
// numbers "推荐" goes by, changed there and saved over the design's; every
// saving is kept with who, when and what from what. There is no switch over
// any of it (RC76): a change counts from the next batch anyone is given.

// recoRuleRange is what a number of the rules may be.
type recoRuleRange struct{ lo, hi float64 }

// recoRuleRanges: by the name a number has in the rules as saved; of a list
// or a table, what each of its numbers may be.
var recoRuleRanges = map[string]recoRuleRange{
	"batch": {1, 50}, "pool_minutes": {1, 1440}, "local_of6": {0, 6},
	// what a reader saw is kept thirty days (RC51)
	"seen_views": {1, 100}, "seen_days": {1, 30},
	"trial_views": {0, 10000}, "trial_hours": {1, 168}, "trial_widen": {0, 168}, "trial_a_day": {0, 100}, "small_city": {0, 100000},
	"pass_views": {0, 100000}, "pass_q": {0, 5},
	"q_new": {0, 5}, "q_content": {0, 5}, "tier_by": {0.1, 10},
	// a post is not recommended past ninety days whatever its kind
	"half_hours": {1, 8760}, "max_days": {1, 90},
	"dist": {0, 10}, "dist_local": {0, 10}, "dist_wide": {0, 10}, "close_km": {0, 1000}, "close_by": {0.1, 10}, "soon_by": {0.1, 10},
	"author_of20": {1, 20}, "tag_run": {1, 20}, "video_run": {1, 20}, "first_stores": {0, 4},
	"acts": {-100, 100}, "author_by": {0, 100},
	"long_days": {1, 365}, "recent_days": {0.1, 90}, "now_minutes": {1, 1440},
	"books": {0, 1}, "now_by": {0, 1}, "layers": {0, 1}, "tag_cap": {0.05, 1},
	"like_base": {0, 10}, "like_by": {0, 10}, "follow_add": {0, 10}, "known_add": {0, 10}, "form_add": {0, 10},
	"muted_by": {0, 1}, "mute_days": {1, 365}, "skip_run": {1, 20}, "skip_by": {0, 1},
	"order_week": {0, 100}, "kw_max": {10, 2000},
	"local_of6_local": {0, 6}, "local_of6_wide": {0, 6},
	"fresh_slots": {0, 3}, "fresh_q": {0, 5}, "fresh_run": {1, 20}, "fresh_days": {0, 365}, "top_tags": {0, 10},
	"chase_slots": {0, 5}, "chase_max": {0, 50}, "chase_find": {0, 200}, "chase_pass": {1, 20},
	"alike_days": {1, 90}, "alike_common": {1, 100}, "alike_half": {0.05, 1}, "alike_top": {1, 100}, "alike_recent": {1, 100},
	"alike_find": {0, 500}, "alike_say": {0, 1},
	"take": {0, 1000},
}

// recoRuleOwn: the numbers of a table held to more than the rest of it.
// A reading with none of the city's own to take is no reading of the city;
// what turns a reader away takes off, and all the rest adds: the other way
// round, "不感兴趣" would have them shown more of it.
var recoRuleOwn = map[string]recoRuleRange{
	"take.city": {10, 1000},
	"acts.open": {0, 100}, "acts.read": {0, 100}, "acts.like": {0, 100}, "acts.save": {0, 100}, "acts.comment": {0, 100},
	"acts.share": {0, 100}, "acts.enter": {0, 100}, "acts.follow": {0, 100}, "acts.search": {0, 100}, "acts.order": {0, 100}, "acts.pick": {0, 100},
	"acts.skip": {-100, 0}, "acts.dislike": {-100, 0},
}

// recoRangeOf is what a number may be, by its name on the page.
func recoRangeOf(k string) (recoRuleRange, bool) {
	if rg, ok := recoRuleOwn[k]; ok {
		return rg, true
	}
	rg, ok := recoRuleRanges[recoRuleHead(k)]
	return rg, ok
}

// recoRuleWhole are the names of the rules whose numbers are whole ones (a
// table's for each of its lines), as the rules' own type has them.
func recoRuleWhole() []string {
	out := []string{}
	t := reflect.TypeOf(RecoRules{})
	for i := 0; i < t.NumField(); i++ {
		ft := t.Field(i).Type
		if k := ft.Kind(); k == reflect.Map || k == reflect.Slice || k == reflect.Array {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Int {
			out = append(out, t.Field(i).Tag.Get("json"))
		}
	}
	return out
}

// errRecoRulesStale: another admin saved the rules after the page read them.
var errRecoRulesStale = Err(http.StatusConflict, "RECO_RULES_STALE", "the rules were changed since they were read")

// version is the rules in a few letters: two of them are the same rules.
func (r RecoRules) version() string {
	b, _ := json.Marshal(r)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// flat lays the rules out as the page has them: every number under its
// name; one of a table under the table's name and its own ("acts.like"),
// one of a list under its place ("books.0").
func (r RecoRules) flat() map[string]float64 {
	b, _ := json.Marshal(r)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	out := map[string]float64{}
	for k, v := range m {
		switch x := v.(type) {
		case float64:
			out[k] = x
		case map[string]any:
			for kk, vv := range x {
				if f, ok := vv.(float64); ok {
					out[k+"."+kk] = f
				}
			}
		case []any:
			for i, vv := range x {
				if f, ok := vv.(float64); ok {
					out[fmt.Sprintf("%s.%d", k, i)] = f
				}
			}
		}
	}
	return out
}

// recoRuleHead is the name a number's range is kept under: "acts.like" is
// one of "acts".
func recoRuleHead(k string) string {
	for i := 0; i < len(k); i++ {
		if k[i] == '.' {
			return k[:i]
		}
	}
	return k
}

// check says what of the rules cannot be saved: a number out of its range,
// a table that leaves out or adds a line, a list of the wrong length.
func (r RecoRules) check() error {
	d := defaultRecoRules()
	have, want := r.flat(), d.flat()
	bad := func(k string) error { return ErrValidation("reco rules: " + k + " is out of range") }
	for k := range want {
		// the tiers' own list may be shorter or longer than the design's
		if recoRuleHead(k) == "tier_by" {
			continue
		}
		if _, ok := have[k]; !ok {
			return ErrValidation("reco rules: " + k + " is missing")
		}
	}
	for k, v := range have {
		head := recoRuleHead(k)
		rg, ok := recoRangeOf(k)
		if !ok {
			return ErrValidation("reco rules: unknown number " + k)
		}
		if _, ok := want[k]; !ok && head != "tier_by" {
			return ErrValidation("reco rules: unknown number " + k)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) || v < rg.lo || v > rg.hi {
			return bad(k)
		}
	}
	if len(r.TierBy) < 1 || len(r.TierBy) > 5 {
		return bad("tier_by")
	}
	if r.Books[0]+r.Books[1]+r.Books[2] <= 0 {
		return bad("books")
	}
	if r.Layers[0]+r.Layers[1]+r.Layers[2] <= 0 {
		return bad("layers")
	}
	// the days after which a post of a kind is not recommended: the kind
	// that stays useful longer is not dropped sooner
	if r.MaxDays["fast"] > r.MaxDays["normal"] || r.MaxDays["normal"] > r.MaxDays["ever"] {
		return bad("max_days")
	}
	// a new post is tried past its city before its first day of readers is over
	if r.TrialWiden > r.TrialHours {
		return bad("trial_widen")
	}
	return nil
}

// RecoRulesIn is the rules as the page sends them: all of them. A number
// left out would be read as 0 and saved so, so one that is not there, or
// that the rules do not have, is refused.
type RecoRulesIn struct {
	RecoRules
	// keys: the names the request had (nil: put together in code)
	keys map[string]bool
	// short: a list the request had of another length than the rules have it
	short string
	// Was: the version of the rules the page read before it changed them; a
	// saving over newer ones is refused ("": not asked)
	Was string `json:"-"`
}

func (r *RecoRulesIn) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	r.keys = map[string]bool{}
	for k := range m {
		r.keys[k] = true
	}
	// the lists of three are read as three whatever comes: one left out is
	// 0, one too many is dropped
	for k, n := range map[string]int{"books": len(r.Books), "layers": len(r.Layers)} {
		var list []json.RawMessage
		if raw, ok := m[k]; ok && (json.Unmarshal(raw, &list) != nil || len(list) != n) {
			r.short = k
		}
	}
	return json.Unmarshal(b, &r.RecoRules)
}

// whole says which name the request left out or made up, then what check says.
func (r RecoRulesIn) whole() error {
	if r.short != "" {
		return ErrValidation("reco rules: " + r.short + " is not of the right length")
	}
	if r.keys != nil {
		b, _ := json.Marshal(defaultRecoRules())
		var want map[string]json.RawMessage
		_ = json.Unmarshal(b, &want)
		for k := range want {
			if !r.keys[k] {
				return ErrValidation("reco rules: " + k + " is missing")
			}
		}
		for k := range r.keys {
			if _, ok := want[k]; !ok {
				return ErrValidation("reco rules: unknown number " + k)
			}
		}
	}
	return r.check()
}

// RecoDiff is one number of the rules changed: what it was and what it is.
type RecoDiff struct {
	K    string  `json:"k"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
	// Was, Is: it was there before, it is there now (a tier taken away or added)
	Was bool `json:"was"`
	Is  bool `json:"is"`
}

func recoDiff(old, r RecoRules) []RecoDiff {
	a, b := old.flat(), r.flat()
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	out := []RecoDiff{}
	for k := range keys {
		x, was := a[k]
		y, is := b[k]
		if was != is || x != y {
			out = append(out, RecoDiff{K: k, From: x, To: y, Was: was, Is: is})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].K < out[j].K })
	return out
}

// RecoChange is one saving of the rules.
type RecoChange struct {
	At      time.Time  `json:"at"`
	By      string     `json:"by"`
	Changes []RecoDiff `json:"changes"`
}

// RecoRulesPage is what the page shows.
type RecoRulesPage struct {
	Rules    RecoRules    `json:"rules"`
	Defaults RecoRules    `json:"defaults"`
	Log      []RecoChange `json:"log"`
	// Ranges: what each number may be ("dist" for every line of that table,
	// "take.city" for the one held to more); Whole: the names of those that
	// are whole numbers; Version: these rules, for the saving to send back
	Ranges  map[string][2]float64 `json:"ranges"`
	Whole   []string              `json:"whole"`
	Version string                `json:"version"`
	// SimilarAt: when "喜欢这条的人还喜欢" was last counted (RC81); Similar:
	// the pairs of posts kept
	SimilarAt *time.Time `json:"similar_at,omitempty"`
	Similar   int        `json:"similar"`
	// FollowMax: the most posts of those a reader follows a reading takes
	// (the follow rules' own, said here beside the other places)
	FollowMax int `json:"follow_max"`
}

// RecoRulesOf answers the rules, the last changes and how things stand.
func (a *App) RecoRulesOf(ctx context.Context) (*RecoRulesPage, error) {
	r, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &RecoRulesPage{Rules: r, Defaults: defaultRecoRules(), Log: []RecoChange{}, Ranges: map[string][2]float64{}, FollowMax: followMixMax,
		Whole: recoRuleWhole(), Version: r.version()}
	for k, rg := range recoRuleRanges {
		out.Ranges[k] = [2]float64{rg.lo, rg.hi}
	}
	for k, rg := range recoRuleOwn {
		out.Ranges[k] = [2]float64{rg.lo, rg.hi}
	}
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT last_ok_at FROM worker_tasks WHERE task = 'post_similar'), (SELECT count(*) FROM post_similar)`).
		Scan(&out.SimilarAt, &out.Similar); err != nil {
		return nil, err
	}
	// the last ten times something changed: a saving that changed nothing is
	// not written down, and one written down so before is not counted here
	err = rowsEach(ctx, a.DB, `SELECT l.created_at, u.username, l.detail->'changes' FROM admin_audit_logs l JOIN users u ON u.id = l.admin_id
		WHERE l.action = 'community.reco_rules' AND l.detail->'changes' <> '[]'::jsonb AND l.detail->'changes' <> 'null'::jsonb
		ORDER BY l.id DESC LIMIT 10`, nil, func(rows pgx.Rows) error {
		var c RecoChange
		var raw []byte
		if err := rows.Scan(&c.At, &c.By, &raw); err != nil {
			return err
		}
		_ = json.Unmarshal(raw, &c.Changes)
		if len(c.Changes) > 0 {
			out.Log = append(out.Log, c)
		}
		return nil
	})
	return out, err
}

// SaveRecoRules changes the numbers "推荐" goes by: the next batch anyone
// is given is found and put in order by them (RC76: no switch, nothing to
// wait for). What a reader's pool holds was found by the old ones and
// lasts PoolMinutes at most.
func (a *App) SaveRecoRules(ctx context.Context, actor AdminActor, in RecoRulesIn) (RecoRules, error) {
	defer a.PlazaChanged()
	r := in.RecoRules
	if err := in.whole(); err != nil {
		return r, err
	}
	// the tiers' factors in the order of the tiers, the rest as sent
	r.TierBy = slices.Clone(r.TierBy)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockCommunity(ctx, tx); err != nil {
			return err
		}
		old, err := readRecoRules(ctx, tx)
		if err != nil {
			return err
		}
		// what another admin saved since the page was read is not written over
		// unseen (review bea0966 F30b-5)
		if in.Was != "" && in.Was != old.version() {
			return errRecoRulesStale
		}
		b, _ := json.Marshal(r)
		if _, err := tx.Exec(ctx, `INSERT INTO community_settings (id, reco_rules) VALUES (true, $1)
			ON CONFLICT (id) DO UPDATE SET reco_rules=$1`, b); err != nil {
			return err
		}
		changes := recoDiff(old, r)
		if len(changes) == 0 {
			return nil
		}
		return adminAudit(ctx, tx, actor, "community.reco_rules", "community_settings", 0, map[string]any{"changes": changes, "rules": r})
	})
	return r, err
}
