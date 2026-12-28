package app

import (
	"slices"
	"sort"
	"time"
)

// The scoring and the mixing of "推荐" (docs/PLAZA_RECO_DESIGN.md §8.3,
// §9.3): what is done with the candidates once they are found, with no
// database in it, so that it can be worked out by hand and tested.

// recoCand is one candidate of a reader's "推荐": what the scoring and the
// mixing look at, kept in the reader's pool (reco_pools.cands) under short
// names.
type recoCand struct {
	ID int64 `json:"i"`
	// Src: how it was found: city (the city's own), follow (the reader
	// follows who wrote it), hot (hot enough to be read here from afar),
	// country, world (it may travel by what it is, RC4), trial (a new post
	// that may travel, tried in its country: RC29)
	Src string `json:"s"`
	// Ring: where it is from, seen from the reader's city: city, near,
	// country, world
	Ring string `json:"r"`
	// Who wrote it: c<customer> or b<brand>
	Who   string `json:"w"`
	Store bool   `json:"b,omitempty"`
	Ops   bool   `json:"o,omitempty"`
	Video bool   `json:"v,omitempty"`
	// Tag: its first tag, 0 none
	Tag int64 `json:"t,omitempty"`
	// Trial: it is still short of its first readers (RC28); Views: how many met it
	Trial bool `json:"n,omitempty"`
	// Kept: in what recoMix answers, it has the place kept for a new post
	// (RC62), not one it won by its score
	Kept  bool `json:"-"`
	Views int  `json:"e,omitempty"`
	// Q: its quality (§8.3); At: when it went out (unix seconds); Life: how
	// long it stays useful; Km: from the reader, -1 not known; Soon: a group
	// order or a meetup of the city about to end
	Q    float64 `json:"q"`
	At   int64   `json:"a"`
	Life string  `json:"l,omitempty"`
	Km   float64 `json:"k"`
	Soon bool    `json:"x,omitempty"`

	// what the reader's liking is measured on and what came of it, worked
	// out anew for every batch (RC65) and not kept with the pool: the post's
	// tags (the heaviest first) and keywords, and KwPlus where the keywords
	// are what the rules found, which add to the liking and never take from
	// it (§25.9); Like, the second factor of its score (0: not worked out,
	// which counts as 1); Out, it is of a kind the reader has shown no
	// interest in (RC63); Less, of a kind they asked to see less of, which a
	// new post's place is not given to
	Tags   []recoTagW `json:"-"`
	Kws    []int64    `json:"-"`
	KwPlus bool       `json:"-"`
	Like   float64    `json:"-"`
	Out    bool       `json:"-"`
	Less   bool       `json:"-"`
	// Fresh: in what recoMix answers, it has the place kept for "换换口味"
	Fresh bool `json:"-"`

	// Seed: the post the reader did something with that it is like (RC79),
	// 0 none. By: it is in the pool for that alone ("like": shown in the
	// places kept for such and nowhere else), or for being alike to the
	// reader's last few posts ("alike", RC81); "" where it was found as any
	// other is
	Seed int64  `json:"d,omitempty"`
	By   string `json:"y,omitempty"`
	// Alike: how alike it is to the most alike of the reader's last few
	// posts, 0–1, where Known says that anything is known of who likes it;
	// worked out anew for every batch
	Alike float64 `json:"-"`
	Known bool    `json:"-"`
	// Chased: in what recoMix answers, it is there as one like a post the
	// reader just did something with
	Chased bool `json:"-"`
	// Rule: in what recoMix answers, what gave it its place, for the
	// platform's eyes (§12.5): "" its score with every rule kept; new (a
	// new post's place, RC62), follow (the followed's, RC59), like (like a
	// post just liked, RC79), fresh ("换换口味", RC63), top (a tag the
	// reader likes most that was due, RC82); gave1–gave3 its score once
	// rules gave way (1: the runs of a tag and of videos, 2: the count of
	// an account and of stores as well, 3: all but the city's share); left
	// (nothing but the followed's was left)
	Rule string `json:"-"`
}

// alike is Alike where it is known, -1 where it is not (taste.fit).
func (c recoCand) alike() float64 {
	if !c.Known {
		return -1
	}
	return c.Alike
}

func (c recoCand) local() bool { return c.Ring == "city" }

// via is how a candidate of a batch came to be there, as the platform's
// numbers have it: in the place kept for a new post (trial) or for "换换口
// 味" (fresh), as one like a post the reader just did something with
// (like), found by who liked the reader's last few posts (alike), else
// where it was found (a new post that won its place by its score is its
// city's like any other).
func (c recoCand) via() string {
	switch {
	case c.Kept || c.Src == "trial":
		return "trial"
	case c.Fresh:
		return "fresh"
	case c.Chased:
		return "like"
	case c.By == "alike":
		return "alike"
	}
	return c.Src
}

func (c recoCand) hasTag(id int64) bool {
	return slices.ContainsFunc(c.Tags, func(x recoTagW) bool { return x.ID == id })
}

// score is the candidate's place among the others (§8.3): quality × liking
// × freshness × distance. Liking is 1 where nothing is known of the reader
// (taste.liking).
func (r RecoRules) score(c recoCand, now time.Time) float64 {
	s := c.Q * r.fresh(c.Life, time.Unix(c.At, 0), now) * r.dist(c.Ring, c.Km)
	if c.Like > 0 {
		s *= c.Like
	}
	if c.Soon {
		s *= r.SoonBy
	}
	return s
}

// recoMixOpt is what the mixing is told besides the rules.
type recoMixOpt struct {
	// FarMax: of any six in a row, so many are hot from afar (RC60);
	// FollowMax: so many are there because the reader follows their writer (RC59)
	FarMax, FollowMax int
	// TrialSlots: places of every batch that are a new post's (RC62)
	TrialSlots int
	// Plain: under a topic or words looked for: no place for new posts (RC66)
	Plain bool
	// LocalEnded: the reader was told before that the city's own ran out
	LocalEnded bool
	// FreshSlots: places of every batch that are of a kind the reader has
	// shown no interest in ("换换口味", RC63); FreshQ: of this quality at least
	FreshSlots int
	FreshQ     float64
	// TopTags: the reader's strongest tags, each of which has one of any
	// twenty in a row where there is one to show (RC82)
	TopTags []int64
	// ChaseSlots: of every batch so many at most are like a post the reader
	// just did something with (RC79); Chase: how many more each such post
	// may bring (one that is not in it brings none)
	ChaseSlots int
	Chase      map[int64]int
}

// recoMix picks the next n of a reader's "推荐" from the candidates not shown
// yet, after those shown before (in order), by the rules of §9.3:
//
//	RC55 of any six in a row LocalOf6 are the city's own, while it has any left
//	RC56 of one account AuthorOf20 in any twenty, never two in a row
//	RC57 of one tag TagRun in a row, VideoRun videos in a row
//	RC58 of any six three are stores'
//	RC59 the followed's at fixed places, one of an account a batch
//	RC60 of any six FarMax are hot from afar
//	RC61 of any five one is of the platform's accounts
//	RC62 a place (TrialSlots places) of every batch is a new post's: the one fewest have met
//	RC63 a place of every batch (from its fifth on) is of a kind the reader has shown no interest in
//	RC64 among the first four one of the city's own, FirstStores stores'
//	RC79 of every batch ChaseSlots at most are like a post the reader just did something with:
//	     the first from its second place on, the next from its sixth; of one post so many as it may still bring
//	RC82 each of the reader's strongest tags has one of any twenty in a row
//
// Each place takes the candidate with the highest score that the rules let
// stand there. Where none may, the rules give way in this order: the runs
// of a tag and of videos, then the count of an account and of stores; the
// city's share, the platform's accounts, those hot from afar and "never two
// of one account in a row" hold until nothing else is left.
//
// localEnd is the place before which the city's own ran out, so that the
// page can say so there (RC11); -1 when they did not, or the reader was told.
func recoMix(r RecoRules, cands, shown []recoCand, n int, now time.Time, opt recoMixOpt) (picks []recoCand, localEnd int) {
	localEnd = -1
	seq := append([]recoCand{}, shown...)
	used := map[int64]bool{}
	for _, c := range shown {
		used[c.ID] = true
	}
	type scored struct {
		recoCand
		s float64
	}
	var normal []scored
	var follows, trials []recoCand
	// the city's own that may have a place by their score, and how many of
	// them are left
	own, localLeft := map[int64]bool{}, 0
	for _, c := range cands {
		if used[c.ID] {
			continue
		}
		s := r.score(c, now)
		switch {
		case c.Src == "follow":
			follows = append(follows, c)
			// one of the city itself has its place among the city's own as
			// well: whichever comes first (GS41)
			if s <= 0 {
				// too old for its kind: there for being followed alone
				continue
			}
			if c.local() {
				normal = append(normal, scored{c, s})
			}
		case c.Src == "trial":
			// tried past its city in a new post's place only (RC29)
			if opt.Plain {
				continue
			}
		case c.By == "like":
			// there for being like a post alone: in the places kept for
			// such, while that post may bring more (RC79). Not counted with
			// the city's own, which do not wait for it
			if s > 0 && !opt.Plain && opt.Chase[c.Seed] > 0 {
				normal = append(normal, scored{c, s})
			}
			continue
		case s > 0:
			normal = append(normal, scored{c, s})
		default:
			continue
		}
		if c.local() {
			localLeft++
			own[c.ID] = true
		}
		if c.Trial && !opt.Plain {
			trials = append(trials, c)
		}
	}
	sort.SliceStable(normal, func(i, j int) bool {
		if normal[i].s != normal[j].s {
			return normal[i].s > normal[j].s
		}
		return normal[i].ID > normal[j].ID
	})
	sort.SliceStable(trials, func(i, j int) bool {
		if trials[i].Views != trials[j].Views {
			return trials[i].Views < trials[j].Views
		}
		return trials[i].ID > trials[j].ID
	})
	// how many of the last k are such
	last := func(k int, is func(recoCand) bool) int {
		c := 0
		for _, x := range seq[max(0, len(seq)-k):] {
			if is(x) {
				c++
			}
		}
		return c
	}
	// the last k are all such (and there are k)
	run := func(k int, is func(recoCand) bool) bool {
		return k > 0 && len(seq) >= k && last(k, is) == k
	}
	notLocal := func(x recoCand) bool { return !x.local() }
	isStore := func(x recoCand) bool { return x.Store }
	isOps := func(x recoCand) bool { return x.Ops }
	isHot := func(x recoCand) bool { return x.Src == "hot" }
	isVideo := func(x recoCand) bool { return x.Video }
	batch := max(r.Batch, 1)
	// what each post the reader just did something with may still bring,
	// and how many of this batch are there for being like one
	chase := map[int64]int{}
	for k, v := range opt.Chase {
		chase[k] = v
	}
	chased := func() int {
		n := 0
		for _, x := range seq[len(seq)-len(seq)%batch:] {
			if x.Chased {
				n++
			}
		}
		return n
	}
	// may stand as one like a post just liked
	chaseOK := func(c recoCand) bool {
		return c.Seed != 0 && !opt.Plain && chase[c.Seed] > 0 && c.Src != "follow" && chased() < opt.ChaseSlots
	}
	take := func(c recoCand) {
		if c.Chased {
			chase[c.Seed]--
		}
		used[c.ID] = true
		seq = append(seq, c)
		picks = append(picks, c)
		if own[c.ID] {
			localLeft--
		}
	}
	for len(picks) < n {
		pos := len(seq)
		// the city's own are due (RC55, RC64)
		needLocal := false
		if localLeft > 0 {
			needLocal = last(5, notLocal) >= 6-r.LocalOf6 && r.LocalOf6 > 0 ||
				pos == 3 && last(3, notLocal) == 3
		} else if localEnd < 0 && !opt.LocalEnded {
			localEnd = pos
		}
		// what holds until nothing else is left
		hard := func(c recoCand) bool {
			if needLocal && !c.local() {
				return false
			}
			if c.Ops && last(opsRecEvery-1, isOps) > 0 {
				return false
			}
			if c.Src == "hot" && last(5, isHot) >= opt.FarMax {
				return false
			}
			return len(seq) == 0 || seq[len(seq)-1].Who != c.Who
		}
		// a new post's place (RC62): the eighth of a batch and, with two, the third as well
		at := pos % batch
		if slot := at == batch-3 || opt.TrialSlots >= 2 && at == 2; slot && opt.TrialSlots > 0 {
			i := slices.IndexFunc(trials, func(c recoCand) bool { return !used[c.ID] && !c.Less && hard(c) })
			if i >= 0 {
				c := trials[i]
				c.Kept, c.Rule = true, "new"
				take(c)
				continue
			}
		}
		// the followed's places (RC59): the third of any six, and the sixth with two
		if opt.FollowMax > 0 && (pos%6 == 2 || opt.FollowMax >= 2 && pos%6 == 5) {
			page := pos / batch
			i := slices.IndexFunc(follows, func(c recoCand) bool {
				if used[c.ID] || !hard(c) {
					return false
				}
				// one of an account a batch
				for j := page * batch; j < len(seq); j++ {
					if seq[j].Src == "follow" && seq[j].Who == c.Who {
						return false
					}
				}
				return true
			})
			if i >= 0 {
				c := follows[i]
				c.Rule = "follow"
				take(c)
				continue
			}
		}
		// like a post the reader just did something with (RC79): the first
		// place from the second of a batch on that is no one else's, the next
		// from its sixth on; the best of them by their score
		if opt.ChaseSlots > 0 && !opt.Plain && len(chase) > 0 {
			if had := chased(); had < opt.ChaseSlots && at >= 1+4*had {
				i := slices.IndexFunc(normal, func(c scored) bool {
					tag := c.Tag
					return !used[c.ID] && chaseOK(c.recoCand) && !c.Less && hard(c.recoCand) &&
						!(tag != 0 && run(r.TagRun, func(x recoCand) bool { return x.Tag == tag }))
				})
				if i >= 0 {
					c := normal[i].recoCand
					c.Chased, c.Rule = true, "like"
					take(c)
					continue
				}
			}
		}
		// "换换口味" (RC63): the first place from the fifth of a batch on that
		// is no one else's, once a batch
		if opt.FreshSlots > 0 && !opt.Plain && at >= 4 {
			page := pos - at
			had := 0
			for _, x := range seq[page:] {
				if x.Fresh {
					had++
				}
			}
			if had < opt.FreshSlots {
				i := slices.IndexFunc(normal, func(c scored) bool {
					return !used[c.ID] && c.Out && c.By != "like" && c.Q >= opt.FreshQ && c.Src != "follow" && hard(c.recoCand) &&
						(len(seq) == 0 || c.Tag == 0 || seq[len(seq)-1].Tag != c.Tag)
				})
				if i >= 0 {
					c := normal[i].recoCand
					c.Fresh, c.Rule = true, "fresh"
					take(c)
					continue
				}
			}
		}
		// a tag the reader likes most that none of the last nineteen is of (RC82)
		if len(seq) >= 19 {
			due := false
			for _, tag := range opt.TopTags {
				if last(19, func(x recoCand) bool { return x.hasTag(tag) }) > 0 {
					continue
				}
				i := slices.IndexFunc(normal, func(c scored) bool { return !used[c.ID] && c.By != "like" && c.hasTag(tag) && hard(c.recoCand) })
				if i >= 0 {
					c := normal[i].recoCand
					c.Rule = "top"
					take(c)
					due = true
					break
				}
			}
			if due {
				continue
			}
		}
		picked := false
		for level := 0; level <= 3 && !picked; level++ {
			for _, c := range normal {
				if used[c.ID] {
					continue
				}
				// one there for being like a post alone has the places kept
				// for such and no other, however high its score (RC79); another
				// that is like one says so where it wins its place, while the
				// batch may say so
				if c.By == "like" {
					continue
				}
				like := chaseOK(c.recoCand)
				if level < 3 && !hard(c.recoCand) {
					continue
				}
				if level == 3 && needLocal && !c.local() {
					continue
				}
				if level < 2 {
					who := c.Who
					if last(19, func(x recoCand) bool { return x.Who == who }) >= r.AuthorOf20 {
						continue
					}
					if c.Store && (last(plazaStoreRun-1, isStore) >= plazaStoreMax || pos < 4 && last(4, isStore) >= r.FirstStores) {
						continue
					}
				}
				if level < 1 {
					tag := c.Tag
					if tag != 0 && run(r.TagRun, func(x recoCand) bool { return x.Tag == tag }) {
						continue
					}
					if c.Video && run(r.VideoRun, isVideo) {
						continue
					}
				}
				x := c.recoCand
				x.Chased = like
				if level > 0 {
					x.Rule = "gave" + string(rune('0'+level))
				}
				take(x)
				picked = true
				break
			}
		}
		if !picked {
			// what is left is the followed's alone: they follow, the newest
			// first; and after them those like a post just liked
			if i := slices.IndexFunc(follows, func(c recoCand) bool { return !used[c.ID] }); i >= 0 {
				c := follows[i]
				c.Rule = "left"
				take(c)
				continue
			}
			i := slices.IndexFunc(normal, func(c scored) bool { return !used[c.ID] && c.By == "like" && chaseOK(c.recoCand) })
			if i < 0 {
				break
			}
			c := normal[i].recoCand
			c.Chased, c.Rule = true, "left"
			take(c)
		}
	}
	// the city's own ran out with the last one picked: said with the next batch
	if localEnd >= len(shown)+len(picks) {
		localEnd = -1
	}
	return picks, localEnd
}
