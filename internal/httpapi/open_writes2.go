package httpapi

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The stable open API's writes of batch 2 中 (docs/OPEN_API_DESIGN.md §6.2):
// the store's hours and pause, the catalogue, members, promotions and
// coupon batches. Each calls what the back office's page calls, with the
// same checks, and answers with the thing as the reads show it.

func (s *Server) openWriteRoutes2(g *gin.RouterGroup) {
	obj := func(props map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": props, "required": required}
	}
	str := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	boolean := map[string]any{"type": "boolean"}
	hhmm := map[string]any{"type": "string", "pattern": "^[0-2][0-9]:[0-5][0-9]$"}
	free := map[string]any{"type": "object", "description": "as the back office's form sends it; see the read for the fields"}

	s.openWrite(g, "PATCH", "/stores/:store", "stores", "Pause or resume taking orders, change the opening hours",
		pSettings, obj(map[string]any{"paused": boolean, "open_time": hhmm, "close_time": hhmm}), s.openPatchStore)

	cat := obj(map[string]any{"name": str, "name_en": str, "sort": integer, "required": boolean}, "name")
	s.openWrite(g, "POST", "/stores/:store/categories", "catalog", "Add a category", pMenuEdit, cat, s.openSaveCategory)
	s.openWrite(g, "PUT", "/stores/:store/categories/:category", "catalog", "Change a category", pMenuEdit, cat, s.openSaveCategory)
	s.openWrite(g, "POST", "/stores/:store/items", "catalog", "Add an item, with its options and prices", pMenuEdit, free, s.openSaveItem)
	s.openWrite(g, "PUT", "/stores/:store/items/:item", "catalog", "Replace an item: everything the form holds, the price too", pMenuEdit, free, s.openSaveItem)
	s.openWrite(g, "PATCH", "/stores/:store/items/:item", "catalog", "Sold out or back, on sale or off",
		pSoldOut, obj(map[string]any{"sold_out": boolean, "published": boolean}), s.openPatchItem)
	s.openWrite(g, "PUT", "/stores/:store/items/:item/local-price", "catalog",
		"A chain store's own price of a head office item and of its choices, within what the head office allows; null goes back to its price",
		pMenuEdit, obj(map[string]any{"price": integer, "options": map[string]any{"type": "array", "items": obj(map[string]any{
			"template_item_id": str, "price": integer}, "template_item_id")}}), s.openLocalPrice)
	ids := map[string]any{"type": "array", "items": str}
	s.openWrite(g, "PUT", "/stores/:store/catalog-order", "catalog",
		"The order of the categories and of the items in each, as dragged on the menu page: every category and item listed once",
		pMenuEdit, obj(map[string]any{"categories": map[string]any{"type": "array", "items": obj(map[string]any{
			"id": str, "item_ids": ids}, "id", "item_ids")}}, "categories"), s.openReorder)

	member := obj(map[string]any{"name": str, "phone": str, "source": str, "contact": str, "address_line": str,
		"address_unit": str, "address_note": str, "place_name": str, "lat": map[string]any{"type": "number"},
		"lng": map[string]any{"type": "number"}, "note": str})
	s.openWrite(g, "POST", "/stores/:store/members", "members", "Add a member (of the brand in ?brand_id, the main one by default)",
		pMemberWrite, member, s.openSaveMember)
	s.openWrite(g, "PATCH", "/stores/:store/members/:no", "members", "Change a member's details: what is sent replaces, the rest stays",
		pMemberWrite, member, s.openSaveMember)

	s.openWrite(g, "POST", "/stores/:store/promotions", "promotions", "Add a promotion", pPromo, free, s.openSavePromotion)
	s.openWrite(g, "PUT", "/stores/:store/promotions/:promotion", "promotions", "Replace a promotion", pPromo, free, s.openSavePromotion)
	status := obj(map[string]any{"status": str}, "status")
	s.openWrite(g, "POST", "/stores/:store/promotions/:promotion/status", "promotions", "Start, pause or end a promotion",
		pPromo, status, s.openPromotionStatus)
	s.openWrite(g, "POST", "/stores/:store/coupon-batches", "promotions", "Add a coupon batch", pPromo, free, s.openSaveBatch)
	s.openWrite(g, "PUT", "/stores/:store/coupon-batches/:batch", "promotions", "Replace a coupon batch", pPromo, free, s.openSaveBatch)
	s.openWrite(g, "POST", "/stores/:store/coupon-batches/:batch/status", "promotions", "Start, pause or end a coupon batch",
		pPromo, status, s.openBatchStatus)
}

// openParam reads a numeric path parameter; none is 0 (a POST that adds).
func openParam(c *gin.Context, name string) (int64, bool) {
	v := c.Param(name)
	if v == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	return id, true
}

// openCreated answers 201 for what a POST added, 200 otherwise.
func openCreated(c *gin.Context, data any) {
	st := 200
	if c.Request.Method == "POST" && !strings.HasSuffix(c.FullPath(), "/status") {
		st = 201
	}
	c.JSON(st, gin.H{"data": data})
}

// ---- the store ----

func (s *Server) openPatchStore(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pSettings)
	var in app.StoreOpenPatch
	if !ok || !bind(c, &in) {
		return
	}
	if err := s.App.PatchStoreOpen(c, bid, in); err != nil {
		fail(c, err)
		return
	}
	s.openStoreOne(c)
}

// ---- the catalogue ----

func (s *Server) openSaveCategory(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := openParam(c, "category")
	var in app.CategoryInput
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.SaveCategory(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	_ = s.App.QueueTranslate(c, bid, false)
	openCreated(c, gin.H{"id": sid(id), "name": in.Name, "name_en": in.NameEn, "sort": in.Sort})
}

// openItemBack answers with one item as GET …/items/{item} shows it.
func (s *Server) openItemBack(c *gin.Context, bid, id int64) {
	cats, err := s.App.OpenCatalog(c, bid, 0, openLang(c))
	if err != nil {
		fail(c, err)
		return
	}
	for i := range cats {
		for j := range cats[i].Items {
			if cats[i].Items[j].ID == id {
				openCreated(c, openItemOf(&cats[i].Items[j], s.storeCurrency(c, bid)))
				return
			}
		}
	}
	// saved but not in the catalogue as the reads show it (archived)
	openCreated(c, gin.H{"id": sid(id)})
}

func (s *Server) openSaveItem(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := openParam(c, "item")
	var in app.ItemInput
	if !ok || !bind(c, &in) {
		return
	}
	in.By = currentUser(c).ID // 上下架记录
	id, err := s.App.SaveItem(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	_ = s.App.QueueTranslate(c, bid, false)
	s.openItemBack(c, bid, id)
}

func (s *Server) openPatchItem(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pSoldOut)
	if !ok {
		return
	}
	id, ok := openParam(c, "item")
	var in struct {
		SoldOut   *bool `json:"sold_out"`
		Published *bool `json:"published"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if in.SoldOut == nil && in.Published == nil {
		fail(c, app.OpenFieldError("sold_out", "send sold_out or published"))
		return
	}
	// on sale or off is the menu editor's, as on the menu page
	if in.Published != nil {
		if err := s.openPerm(c, bid, pMenuEdit); err != nil {
			fail(c, err)
			return
		}
	}
	if err := s.App.PatchItem(c, bid, id, app.ItemPatch{SoldOut: in.SoldOut, Published: in.Published}, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	_ = s.App.QueueTranslate(c, bid, false)
	s.openItemBack(c, bid, id)
}

func (s *Server) openLocalPrice(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pMenuEdit)
	if !ok {
		return
	}
	id, ok := openParam(c, "item")
	var in app.LocalPriceInput
	if !ok || !bind(c, &in) {
		return
	}
	if _, err := s.App.SetLocalPrice(c, bid, id, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	_ = s.App.QueueTranslate(c, bid, false)
	s.openItemBack(c, bid, id)
}

func (s *Server) openReorder(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pMenuEdit)
	if !ok {
		return
	}
	var in struct {
		Categories []app.MenuOrderCategory `json:"categories"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.ReorderMenu(c, bid, in.Categories); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"store_id": sid(bid), "categories": len(in.Categories)}})
}

// ---- members ----

func (s *Server) openSaveMember(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pMemberWrite)
	if !ok {
		return
	}
	brand, ok := s.openBrand(c, bid)
	if !ok || !s.mayUseBrand(c, bid, brand) {
		return
	}
	var in struct {
		Name        *string  `json:"name"`
		Phone       *string  `json:"phone"`
		Source      *string  `json:"source"`
		Contact     *string  `json:"contact"`
		AddressLine *string  `json:"address_line"`
		AddressUnit *string  `json:"address_unit"`
		AddressNote *string  `json:"address_note"`
		PlaceName   *string  `json:"place_name"`
		Lat         *float64 `json:"lat"`
		Lng         *float64 `json:"lng"`
		Note        *string  `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	var m app.MemberInput
	if no := c.Param("no"); no != "" {
		n, err := strconv.Atoi(no)
		if err != nil || n <= 0 {
			fail(c, app.ErrNotFound)
			return
		}
		// what is not sent stays: the member as it is, then the changes
		r, err := s.App.MemberByNo(c, bid, brand, n)
		if err != nil {
			fail(c, err)
			return
		}
		m = app.MemberInputOf(r)
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&m.Name, in.Name)
	set(&m.Phone, in.Phone)
	set(&m.Source, in.Source)
	set(&m.Contact, in.Contact)
	set(&m.AddressLine, in.AddressLine)
	set(&m.AddressUnit, in.AddressUnit)
	set(&m.AddressNote, in.AddressNote)
	set(&m.PlaceName, in.PlaceName)
	set(&m.Note, in.Note)
	if in.Lat != nil || in.Lng != nil {
		m.Lat, m.Lng, m.PlaceID, m.PinSource = in.Lat, in.Lng, "", "staff"
	}
	if m.Source == "" {
		m.Source = "other"
	}
	saved, err := s.App.SaveMember(c, bid, brand, currentUser(c).ID, m)
	if err != nil {
		fail(c, err)
		return
	}
	r, err := s.App.MemberByNo(c, bid, brand, saved.No)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "member", []int64{r.ID})
	}
	openCreated(c, openMemberOf(r, k.PII, true))
}

// ---- promotions and coupon batches ----

func (s *Server) openPromotionBack(c *gin.Context, bid, id int64) {
	l, err := s.App.ListPromotions(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	loc, cur := storeLoc(s.branchTZ(c, bid)), s.storeCurrency(c, bid)
	for i := range l {
		if l[i].ID == id {
			openCreated(c, openPromotionOf(&l[i], loc, cur))
			return
		}
	}
	fail(c, app.ErrNotFound)
}

func (s *Server) openSavePromotion(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pPromo)
	if !ok {
		return
	}
	id, ok := openParam(c, "promotion")
	var in app.PromotionInput
	if !ok || !bind(c, &in) || !s.mayUseBrands(c, bid, in.BrandIDs) {
		return
	}
	id, err := s.App.SavePromotion(c, bid, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	_ = s.App.QueueTranslate(c, bid, false)
	s.openPromotionBack(c, bid, id)
}

func (s *Server) openPromotionStatus(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pPromo)
	if !ok {
		return
	}
	id, ok := openParam(c, "promotion")
	var in struct {
		Status string `json:"status"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if err := s.App.SetPromotionStatus(c, bid, id, in.Status, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	_ = s.App.QueueTranslate(c, bid, false)
	s.openPromotionBack(c, bid, id)
}

func (s *Server) openBatchBack(c *gin.Context, bid, id int64) {
	l, err := s.App.ListStoreBatches(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	for i := range l {
		if l[i].ID == id {
			openCreated(c, openBatchOf(&l[i]))
			return
		}
	}
	fail(c, app.ErrNotFound)
}

func (s *Server) openSaveBatch(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pPromo)
	if !ok {
		return
	}
	id, ok := openParam(c, "batch")
	var in app.CouponBatchInput
	if !ok || !bind(c, &in) || !s.batchMine(c, bid, id) || !s.mayUseBrand(c, bid, in.BrandID) {
		return
	}
	id, err := s.App.SaveStoreBatch(c, bid, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	_ = s.App.QueueTranslate(c, bid, false)
	s.openBatchBack(c, bid, id)
}

func (s *Server) openBatchStatus(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pPromo)
	if !ok {
		return
	}
	id, ok := openParam(c, "batch")
	var in struct {
		Status string `json:"status"`
	}
	if !ok || !bind(c, &in) || !s.batchMine(c, bid, id) {
		return
	}
	if err := s.App.SetStoreBatchStatus(c, bid, id, in.Status, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openBatchBack(c, bid, id)
}
