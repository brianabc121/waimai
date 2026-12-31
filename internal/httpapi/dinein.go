package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

const (
	tableCookie  = "ts" // scanned phone: token of one table session
	deviceCookie = "td" // paired tablet: long-lived, bound to a table
)

// ---- staff: tables and sessions ----

func (s *Server) listTables(c *gin.Context) {
	bid, ok := branchScope(c, pTable)
	if !ok {
		return
	}
	tables, err := s.App.ListTables(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	// the ordering desk, at each notice: the tables and which are held for a
	// called queue number, nothing more (docs/MERCHANT_PERF_DESIGN.md SD16)
	if c.Query("desk") == "1" {
		holds, err := s.App.TableHolds(c, bid)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, gin.H{"tables": tables, "holds": holds})
		return
	}
	recent, err := s.App.RecentBills(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"tables": tables, "recent": recent})
}

func (s *Server) saveTable(c *gin.Context) {
	bid, ok := branchScope(c, pTableManage)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.TableInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveTable(c, bid, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

// tableScope reads :id as a table and checks the role in its branch.
func (s *Server) tableScope(c *gin.Context, roles []string) (int64, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return 0, false
	}
	bid, err := s.App.TableBranch(c, id)
	if err != nil {
		fail(c, err)
		return 0, false
	}
	return id, allowed(c, bid, roles)
}

// sessionScope reads :id as a table session and checks the role in its branch.
func (s *Server) sessionScope(c *gin.Context, roles []string) (int64, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return 0, false
	}
	bid, err := s.App.SessionBranch(c, id)
	if err != nil {
		fail(c, err)
		return 0, false
	}
	return id, allowed(c, bid, roles)
}

func (s *Server) openTable(c *gin.Context) {
	id, ok := s.tableScope(c, pTable)
	if !ok {
		return
	}
	var in struct {
		Guests int      `json:"guests"`
		Tags   []string `json:"tags"`
		// HandTags are those of Tags written by hand (其他), kept for this
		// staff member to tap next time (docs/NOTE_MEMORY_DESIGN.md Q13)
		HandTags []string `json:"hand_tags"`
	}
	if !bind(c, &in) {
		return
	}
	actor := staffActor(c)
	bill, err := s.App.OpenTable(c, id, in.Guests, in.Tags, actor)
	if err != nil {
		fail(c, err)
		return
	}
	s.App.RememberTableNotes(c, actor, bill, in.HandTags)
	c.JSON(200, bill)
}

func (s *Server) getBill(c *gin.Context) {
	id, ok := s.sessionScope(c, pTable)
	if !ok {
		return
	}
	bill, err := s.App.GetBill(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, bill)
}

func (s *Server) staffBatch(c *gin.Context) {
	id, ok := s.sessionScope(c, pTable)
	if !ok {
		return
	}
	var in app.BatchInput
	if !bind(c, &in) {
		return
	}
	if in.ForceStock {
		bid, err := s.App.SessionBranch(c, id)
		if err != nil {
			fail(c, err)
			return
		}
		if !forceStockOK(c, bid, true) {
			return
		}
	}
	bill, err := s.App.AddBatch(c, id, "staff", c.GetHeader("Idempotency-Key"), in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, bill)
}

func (s *Server) closeTable(c *gin.Context) {
	id, ok := s.sessionScope(c, pTable)
	if !ok {
		return
	}
	var in app.CloseInput
	if !bind(c, &in) {
		return
	}
	if in.Adjust != nil && (in.Adjust.PercentBP != 0 || in.Adjust.Mode != "") {
		bid, err := s.App.SessionBranch(c, id)
		if err != nil {
			fail(c, err)
			return
		}
		if !s.discountOK(c, bid) {
			return
		}
	}
	bill, err := s.App.CloseTable(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, bill)
}

// billItem handles serve (kitchen and desk) and void (desk only) for one line.
func (s *Server) billItem(c *gin.Context) {
	itemID, ok := idParam(c, "id")
	if !ok {
		return
	}
	_, bid, err := s.App.ItemOrder(c, itemID)
	if err != nil {
		fail(c, err)
		return
	}
	var bill *app.Bill
	switch c.Param("action") {
	case "serve":
		if !allowed(c, bid, pKitchen) {
			return
		}
		bill, err = s.App.ServeItem(c, itemID, staffActor(c))
	case "void":
		// The table's void: the desk's people, and a dish already started
		// needs "void dishes already made" or a manager's approval.
		_, canMade, ok := s.voidScope(c, true)
		if !ok {
			return
		}
		var in app.VoidInput
		if !bind(c, &in) {
			return
		}
		// a line of another kind of order is refused before the void is
		// written (review 5b80f72 B30-2)
		var r *app.VoidResult
		if r, err = s.App.VoidTableLine(c, itemID, in, staffActor(c), canMade); err == nil {
			bill, err = s.App.GetBill(c, *r.SessionID)
		}
	case "rush":
		if !allowed(c, bid, pTable) {
			return
		}
		bill, err = s.App.RushItem(c, itemID, staffActor(c))
	default:
		if !allowed(c, bid, pKitchen) {
			return
		}
		err = app.ErrNotFound
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, bill)
}

func (s *Server) pairTableDevice(c *gin.Context) {
	id, ok := s.tableScope(c, pTable)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !bind(c, &in) {
		return
	}
	code, err := s.App.CreateDevicePairing(c, id, in.Name, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"code": code, "expires_in_minutes": 10})
}

func (s *Server) revokeTableDevice(c *gin.Context) {
	bid, ok := branchScope(c, pTable)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.RevokeDevice(c, bid, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// ---- guests: scanned phone or paired tablet ----

func (s *Server) exchangeTableCode(c *gin.Context) {
	var in struct {
		Code string `json:"code"`
	}
	if !bind(c, &in) {
		return
	}
	token, err := s.App.ExchangeTableCode(c, in.Code)
	if err != nil {
		// Whatever the phone held belonged to an earlier sitting.
		s.setCookie(c, tableCookie, "", -1)
		fail(c, err)
		return
	}
	s.setCookie(c, tableCookie, token, int(app.TableSessionTTL.Seconds()))
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) pairDevice(c *gin.Context) {
	var in struct {
		Code string `json:"code"`
	}
	if !bind(c, &in) {
		return
	}
	token, err := s.App.PairDevice(c, in.Code)
	if err != nil {
		fail(c, err)
		return
	}
	s.setCookie(c, deviceCookie, token, int(app.DeviceTTL.Seconds()))
	c.JSON(200, gin.H{"ok": true})
}

// tableAccess resolves the guest credential named by ?via= (device for a
// paired tablet, otherwise the scanned phone's session cookie).
func (s *Server) tableAccess(c *gin.Context) (*app.TableAccess, bool) {
	var acc *app.TableAccess
	var err error
	if c.Query("via") == "device" {
		token, _ := readCookie(c, deviceCookie)
		acc, err = s.App.AccessByDevice(c, token)
	} else {
		token, cerr := readCookie(c, tableCookie)
		if cerr != nil || token == "" {
			err = app.ErrSessionClosed
		} else {
			acc, err = s.App.AccessByToken(c, token)
		}
	}
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return acc, true
}

func (s *Server) currentTable(c *gin.Context) {
	acc, ok := s.tableAccess(c)
	if !ok {
		return
	}
	var bill *app.Bill
	if acc.SessionID != 0 {
		var err error
		if bill, err = s.App.GuestBill(c, acc.SessionID); err != nil {
			fail(c, err)
			return
		}
		guestView(bill)
	}
	// a phone, not the table's tablet, sees its own store balance
	// (docs/BALANCE_FIRST_DESIGN.md §4.4): who is signed in on it, what
	// they hold, what the bill already paid from a balance
	var credit *app.TableCredit
	if acc.Mode == "qr" && acc.SessionID != 0 {
		var err error
		if credit, err = s.App.TableCredit(c, acc.SessionID, s.customerID(c)); err != nil {
			fail(c, err)
			return
		}
	}
	c.JSON(200, gin.H{"access": acc, "bill": bill, "credit": credit})
}

// tableCredit pays the bill from the store balance of the guest signed in
// on the phone ("用余额买单", docs/BALANCE_FIRST_DESIGN.md §4.4): it needs
// the sitting's table code (the cookie) and the guest's sign-in; never the
// table's tablet, which is nobody's.
func (s *Server) tableCredit(c *gin.Context) {
	acc, ok := s.tableAccess(c)
	if !ok {
		return
	}
	if acc.Mode != "qr" {
		fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "the table's tablet does not pay from a balance"))
		return
	}
	if acc.SessionID == 0 {
		fail(c, app.ErrSessionClosed)
		return
	}
	cu, err := s.customer(c)
	if err != nil {
		fail(c, err)
		return
	}
	var in struct {
		Expected int64 `json:"expected"`
	}
	if !bind(c, &in) {
		return
	}
	bill, err := s.App.PayTableFromCredit(c, acc.SessionID, cu.ID, in.Expected, c.GetHeader("Idempotency-Key"))
	if err != nil {
		fail(c, err)
		return
	}
	credit, err := s.App.TableCredit(c, acc.SessionID, cu.ID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"bill": guestView(bill), "credit": credit})
}

func (s *Server) guestBatch(c *gin.Context) {
	acc, ok := s.tableAccess(c)
	if !ok {
		return
	}
	if acc.SessionID == 0 {
		fail(c, app.ErrSessionClosed)
		return
	}
	var in app.BatchInput
	if !bind(c, &in) {
		return
	}
	// a phone that scanned the code while signed in: its notes are kept for
	// the customer (常用备注, Q5); a tablet's are nobody's
	if acc.Mode == "qr" {
		in.Customer = s.customerID(c)
	}
	bill, err := s.App.AddBatch(c, acc.SessionID, acc.Mode, c.GetHeader("Idempotency-Key"), in, app.Actor{Type: "guest"})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, guestView(bill)) // as on the table's page (review 58fcf7d L1)
}

// guestView is the bill as the guests at the table see it: the order as a
// customer sees their own (customerView: no names of the staff who added,
// took off, approved or cooked, no notes of the store's, no shift), without
// the drawer's count, the delivery and what the staff noted about the
// sitting (review 5b80f72 B30-4, B02-4: only the cash, the delivery and the
// cooks were taken out).
func guestView(bill *app.Bill) *app.Bill {
	if bill == nil {
		return nil
	}
	bill.Tags = []string{}
	if bill.Order != nil {
		customerView(bill.Order)
		bill.Order.Delivery = nil
	}
	return bill
}

// tableEvents streams refresh hints. A phone follows its session's order; a
// tablet follows the branch, so it notices when its table is opened or closed.
// Hints carry no data: every screen re-reads what it is allowed to see.
func (s *Server) tableEvents(c *gin.Context) {
	acc, ok := s.tableAccess(c)
	if !ok {
		return
	}
	if acc.Mode == "ipad" {
		s.Hub.serve(c, &subscription{branch: acc.BranchID})
		return
	}
	s.Hub.serve(c, &subscription{order: acc.OrderID})
}

func (s *Server) patchSession(c *gin.Context) {
	id, ok := s.sessionScope(c, pTable)
	if !ok {
		return
	}
	var in app.SessionPatch
	if !bind(c, &in) {
		return
	}
	bill, err := s.App.UpdateSession(c, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, bill)
}

func (s *Server) moveTable(c *gin.Context) {
	id, ok := s.sessionScope(c, pTable)
	if !ok {
		return
	}
	var in struct {
		TableID int64 `json:"table_id"`
	}
	if !bind(c, &in) {
		return
	}
	bill, err := s.App.MoveTable(c, id, in.TableID, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, bill)
}

// releaseTable frees a table that was opened but never ordered from.
func (s *Server) releaseTable(c *gin.Context) {
	id, ok := s.sessionScope(c, pTable)
	if !ok {
		return
	}
	bill, err := s.App.ReleaseTable(c, id, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, bill)
}

// dineDesk is what the desk needs besides the tables: the presets, the
// dishes eaten in most often and the notes staff often write on them.
func (s *Server) dineDesk(c *gin.Context) {
	bid, ok := branchScope(c, pTable)
	if !ok {
		return
	}
	p, err := s.App.GetDinePresets(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	top, err := s.App.DineTop(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	// What staff often write by hand on each item (常写的).
	usual, err := s.App.UsualNotes(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"presets": p, "top": top, "usual": usual})
}

func (s *Server) saveDinePresets(c *gin.Context) {
	bid, ok := branchScope(c, pTableManage)
	if !ok {
		return
	}
	var in app.DinePresets
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveDinePresets(c, bid, in); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
