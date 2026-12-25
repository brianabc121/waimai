package pricing

// 竞价推广's arithmetic (docs/MALL_ADS_DESIGN.md §7.3–§7.5, rules TG20–TG26
// of docs/PRICING_CHECK.md §2.2s). A click on an ad costs the merchant what
// it takes to stay ahead of the next one, never more than it bid: nothing
// here touches an order, whose money is the same however the customer came.
//
// The quality's parts and the quality itself are in hundredths (1.10 is
// 110); a score is a bid in the currency's smallest unit times a quality in
// hundredths (₱5.00 × 1.30 is 500 × 130 = 65000).

// TgExperience is E (TG21), from the brand's score: 4.8 and up 1.2, from
// 4.5 1.1, from 4.0 1.0, from 3.5 0.8; below 3.5 it may not show (TG12).
// A score made up for a brand with too few reviews counts 1.0.
func TgExperience(rating float64, made bool) (int, bool) {
	if made {
		return 100, true
	}
	// scores have one decimal: the small slack keeps 4.8 from being 4.7999
	switch r := rating + 1e-9; {
	case r >= 4.8:
		return 120, true
	case r >= 4.5:
		return 110, true
	case r >= 4.0:
		return 100, true
	case r >= 3.5:
		return 80, true
	}
	return 0, false
}

// TgClickRate is C (TG22): the plan's clicks at a kind of place in the last
// 14 days against the average of the city around it, as if it had had 10
// clicks of the average first, kept between 0.8 and 1.2, to two decimals
// (half up). With nothing to go on (no average yet) it is 1.00.
//
//	store's rate = (clicks + 10) ÷ (shows + 10 ÷ city's rate), C = store's rate ÷ city's rate
//	           = (clicks + 10) × cityShows ÷ (shows × cityClicks + 10 × cityShows)
func TgClickRate(clicks, shows, cityClicks, cityShows int64) int {
	if cityClicks <= 0 || cityShows <= 0 || clicks < 0 || shows < 0 {
		return 100
	}
	num := 100 * (clicks + 10) * cityShows
	den := shows*cityClicks + 10*cityShows
	c := int((2*num + den) / (2 * den))
	return min(120, max(80, c))
}

// TgReachNearby is R at 附近的店, the categories and 到店服务 (TG23): within
// 2 km of the customer 1.1, within 5 km 1.0, farther 0.9.
func TgReachNearby(metres int) int {
	switch {
	case metres <= 2000:
		return 110
	case metres <= 5000:
		return 100
	}
	return 90
}

// TgReachSearch is R in a search (TG23): the words typed are in the name of
// one of the store's goods 1.2; only in the store's search words, its name
// or its categories 1.0.
func TgReachSearch(goods bool) int {
	if goods {
		return 120
	}
	return 100
}

// TgQuality is q = E × C × R (TG20), to two decimals, half up.
func TgQuality(e, c, r int) int {
	p := int64(e) * int64(c) * int64(r) // in millionths
	return int((p + 5000) / 10000)
}

// TgPoints is the quality the owner reads (TG24): q × 6, half up, on a
// scale of 1 to 10 (no more than 10). Only shown: the auction uses q.
func TgPoints(quality int) int {
	if quality <= 0 {
		return 0
	}
	return max(1, min(10, (quality*6+50)/100))
}

// TgScore is the bid times the quality (TG25).
func TgScore(bid int64, quality int) int64 { return bid * int64(quality) }

// TgPrice is what a click costs (TG26): the next one's score over one's
// own quality, up to the currency's smallest unit, one unit more; no more
// than the bid, no less than the floor. With nobody next, the floor.
func TgPrice(next int64, quality int, bid, floor int64) int64 {
	if next <= 0 || quality <= 0 {
		return min(bid, floor)
	}
	q := int64(quality)
	p := (next+q-1)/q + 1
	return max(floor, min(bid, p))
}
