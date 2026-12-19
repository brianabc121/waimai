package httpapi

import (
	"net/http"
	"strconv"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// Orders the store places for a customer, and the store's members
// (docs/MANUAL_ORDER_DESIGN.md).
func (s *Server) memberRoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/members", s.searchMembers)
	auth.POST("/merchant/branches/:bid/members", s.newMember)
	auth.GET("/merchant/branches/:bid/members/:no", s.getMember)
	auth.GET("/merchant/branches/:bid/members/:no/orders", s.memberOrders)
	auth.GET("/merchant/branches/:bid/member-list", s.listMembers)
	auth.DELETE("/merchant/branches/:bid/members/:no/addresses/:aid", s.deleteMemberAddress)
	auth.PUT("/merchant/branches/:bid/members/:no", s.saveMember)
	auth.GET("/merchant/branches/:bid/address-hints", s.addressHints)
	auth.GET("/merchant/branches/:bid/chat-location", s.deskChatLocation)
	auth.GET("/merchant/branches/:bid/phone-account", s.deskPhoneAccount)
	auth.GET("/merchant/branches/:bid/desk-zones", s.deskZones)
	auth.POST("/merchant/branches/:bid/address-parse", s.deskAddressParse)
	auth.POST("/merchant/branches/:bid/staff-quotes", s.staffQuote)
	auth.POST("/merchant/branches/:bid/staff-orders", s.staffOrder)
}

func memberNo(c *gin.Context) (int, bool) {
	n, err := strconv.Atoi(c.Param("no"))
	if err != nil || n < 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	return n, true
}

// Members belong to a brand (docs/MULTI_BRAND_DESIGN.md §8): every member
// route takes ?brand= (none = the main brand).

func (s *Server) searchMembers(c *gin.Context) {
	if bid, brand, ok := s.brandScope(c, pMemberLookup, queryInt(c, "brand")); ok {
		ms, err := s.App.SearchMembers(c, bid, brand, c.Query("q"))
		reply(c, gin.H{"members": ms}, err)
	}
}

func (s *Server) newMember(c *gin.Context) {
	if bid, brand, ok := s.brandScope(c, pMemberWrite, queryInt(c, "brand")); ok {
		m, err := s.App.NewMember(c, bid, brand, currentUser(c).ID)
		reply(c, m, err)
	}
}

func (s *Server) getMember(c *gin.Context) {
	bid, brand, ok := s.brandScope(c, pMemberLookup, queryInt(c, "brand"))
	if !ok {
		return
	}
	if no, ok := memberNo(c); ok {
		m, err := s.App.MemberByNo(c, bid, brand, no)
		reply(c, m, err)
	}
}

func (s *Server) saveMember(c *gin.Context) {
	bid, brand, ok := s.brandScope(c, pMemberWrite, queryInt(c, "brand"))
	if !ok {
		return
	}
	no, ok := memberNo(c)
	var in app.MemberInput
	if !ok || !bind(c, &in) {
		return
	}
	in.No = no
	m, err := s.App.SaveMember(c, bid, brand, currentUser(c).ID, in)
	reply(c, m, err)
}

// Both address boxes are answered by the one module, app.SuggestAddresses:
// addressHints for staff at the order desk, addressSuggest for customers.
func (s *Server) addressHints(c *gin.Context) {
	if bid, brand, ok := s.brandScope(c, pMemberLookup, queryInt(c, "brand")); ok {
		hs, err := s.App.SuggestAddresses(c, app.AddressAsk{Q: c.Query("q"), Staff: true, BranchID: bid, BrandID: brand, Phone: c.Query("phone")})
		reply(c, gin.H{"addresses": hs}, err)
	}
}

// deskChatLocation: the location the customer with ?phone= sent this store
// in its chat today (docs/MANUAL_ADDRESS_DESIGN.md §6); null when none.
func (s *Server) deskChatLocation(c *gin.Context) {
	if bid, ok := branchScope(c, pManual); ok {
		l, err := s.App.DeskChatLocation(c, bid, c.Query("phone"))
		reply(c, gin.H{"location": l}, err)
	}
}

// deskPhoneAccount: whether the number typed on the order desk is a
// customer's account, whose "My orders" the order will show in.
func (s *Server) deskPhoneAccount(c *gin.Context) {
	if bid, ok := branchScope(c, pManual); ok {
		if !s.phoneAskLimit.allow(strconv.FormatInt(currentUser(c).ID, 10)) {
			fail(c, app.Err(http.StatusTooManyRequests, "RATE_LIMITED", "too many numbers asked, wait a moment"))
			return
		}
		has, err := s.App.PhoneIsCustomer(c, bid, c.Query("phone"))
		reply(c, gin.H{"account": has}, err)
	}
}

// deskZones: the store's delivery areas with their outlines, drawn on the
// order desk's map (§8). Customers never get the outlines (storefront).
func (s *Server) deskZones(c *gin.Context) {
	if bid, ok := branchScope(c, pManual); ok {
		z, err := s.App.DeskZones(c, bid)
		reply(c, gin.H{"zones": z}, err)
	}
}

// deskAddressParse reads what staff pasted into the order desk's address box
// (docs/ADDRESS_PASTE_DESIGN.md section 7).
func (s *Server) deskAddressParse(c *gin.Context) {
	bid, ok := branchScope(c, pManual)
	var in app.PasteAsk
	if !ok || !bind(c, &in) {
		return
	}
	if !s.mayUseBrand(c, bid, in.BrandID) {
		return
	}
	if !s.deskPasteLimit.allow(strconv.FormatInt(bid, 10)) {
		fail(c, app.Err(http.StatusTooManyRequests, "RATE_LIMITED", "too many pastes, wait a moment"))
		return
	}
	r, err := s.App.DeskParsePaste(c, bid, currentUser(c).ID, in)
	reply(c, r, err)
}

// addressParse reads what a customer pasted on the new-address page
// (docs/ADDRESS_PASTE_DESIGN.md section 5): ten a minute each.
func (s *Server) addressParse(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in app.PasteAsk
	if !bind(c, &in) {
		return
	}
	if !s.pasteLimit.allow(strconv.FormatInt(cu.ID, 10)) {
		fail(c, app.Err(http.StatusTooManyRequests, "RATE_LIMITED", "too many pastes, wait a moment"))
		return
	}
	r, err := s.App.ParsePaste(c, cu.ID, in)
	reply(c, r, err)
}

// addressSuggest is public: the book's public places for a store (slug), or
// around a point (lat, lng) where there is no store.
func (s *Server) addressSuggest(c *gin.Context) {
	ask := app.AddressAsk{Q: c.Query("q"), Slug: c.Query("slug")}
	lat, e1 := strconv.ParseFloat(c.Query("lat"), 64)
	lng, e2 := strconv.ParseFloat(c.Query("lng"), 64)
	if e1 == nil && e2 == nil && latLngOK(lat, lng) { // B31-11
		ask.Near = &app.LatLng{lat, lng}
	}
	hs, err := s.App.SuggestAddresses(c, ask)
	reply(c, gin.H{"addresses": hs}, err)
}

func (s *Server) staffQuote(c *gin.Context) {
	bid, ok := branchScope(c, pManual)
	var in app.StaffOrderInput
	if !ok || !bind(c, &in) {
		return
	}
	if !s.mayUseBrand(c, bid, in.BrandID) || !forceStockOK(c, bid, in.ForceStock) {
		return
	}
	q, err := s.App.StaffQuote(c, bid, in)
	reply(c, q, err)
}

func (s *Server) staffOrder(c *gin.Context) {
	replayable(c)
	bid, ok := branchScope(c, pManual)
	var in app.StaffOrderInput
	if !ok || !bind(c, &in) {
		return
	}
	if !s.mayUseBrand(c, bid, in.BrandID) {
		return
	}
	if in.HasAdjust() && !s.discountOK(c, bid) {
		return
	}
	if !forceStockOK(c, bid, in.ForceStock) {
		return
	}
	out, err := s.App.PlaceStaffOrder(c, bid, staffActor(c), c.GetHeader("Idempotency-Key"), in)
	reply(c, out, err)
}

// memberFilter reads the member list's query string.
func memberFilter(c *gin.Context) app.MemberFilter {
	return app.MemberFilter{Q: c.Query("q"), Status: c.Query("status"), Source: c.Query("source"),
		Sort: c.Query("sort"), Page: queryPage(c)}
}

func (s *Server) listMembers(c *gin.Context) {
	if bid, brand, ok := s.brandScope(c, pMemberView, queryInt(c, "brand")); ok {
		f := memberFilter(c)
		f.BranchID, f.BrandID = bid, brand
		l, err := s.App.ListMembers(c, f)
		reply(c, l, err)
	}
}

func (s *Server) memberOrders(c *gin.Context) {
	bid, brand, ok := s.brandScope(c, pMemberLookup, queryInt(c, "brand"))
	if !ok {
		return
	}
	if no, ok := memberNo(c); ok {
		id, err := s.App.MemberIDByNo(c, bid, brand, no)
		if err != nil {
			fail(c, err)
			return
		}
		// a key calling the back office's route sees the stores it reaches
		// (review a8647ba B-2); staff see every outlet (CHAIN_DESIGN Q14)
		var stores []int64
		if u := currentUser(c); u.Entry == app.EntryAPI {
			stores = keyReach(u)
		}
		l, err := s.App.MemberOrderHistoryIn(c, id, stores, queryPage(c))
		reply(c, l, err)
	}
}

// The platform's member page: every store's members.
func (s *Server) adminListMembers(c *gin.Context) {
	f := memberFilter(c)
	f.BranchID, f.MerchantID, f.BrandID = queryInt(c, "branch_id"), queryInt(c, "merchant_id"), queryInt(c, "brand_id")
	l, err := s.App.ListMembers(c, f)
	reply(c, l, err)
}

func (s *Server) adminGetMember(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		m, err := s.App.MemberDetail(c, id)
		reply(c, m, err)
	}
}

func (s *Server) adminMemberOrders(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		l, err := s.App.MemberOrderHistory(c, id, queryPage(c))
		reply(c, l, err)
	}
}

func (s *Server) adminSaveMember(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in app.MemberInput
	if !ok || !bind(c, &in) {
		return
	}
	m, err := s.App.AdminSaveMember(c, adminActor(c), id, in)
	reply(c, m, err)
}

func (s *Server) deleteMemberAddress(c *gin.Context) {
	bid, brand, ok := s.brandScope(c, pMemberWrite, queryInt(c, "brand"))
	if !ok {
		return
	}
	no, ok := memberNo(c)
	if !ok {
		return
	}
	aid, ok := idParam(c, "aid")
	if !ok {
		return
	}
	id, err := s.App.MemberIDByNo(c, bid, brand, no)
	if err == nil {
		err = s.App.DeleteMemberAddress(c, id, aid)
	}
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) adminDeleteMemberAddress(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if aid, ok := idParam(c, "aid"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteMemberAddress(c, id, aid))
	}
}
