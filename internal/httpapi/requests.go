package httpapi

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Staff requests (docs/STAFF_REQUEST_DESIGN.md §17.2): the back office's
// "员工 → 申请审批", and the workbench's "我的" block (the back office's
// "我的申请" uses the same).

var (
	pRequests   = need(app.PermRequestApprove)
	pStaffPay   = need(app.PermRequestPay)
	pStaffMoney = need(app.PermStaffMoney)
)

func (s *Server) requestRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid"
	auth.GET(b+"/requests", s.withBranch(pRequests, s.requestBox))
	auth.GET(b+"/requests/badge", s.withBranch(pAny, s.requestBadge))
	auth.GET(b+"/requests/:id", s.withBranch(pRequests, s.boxRequest))
	auth.POST(b+"/requests", s.withBranch(pRequests, s.fileRequest))
	auth.POST(b+"/requests/:id/decide", s.withBranch(pRequests, s.decideRequest))
	auth.POST(b+"/requests/:id/comment", s.withBranch(pRequests, s.boxComment))
	auth.GET(b+"/request-files/:fid", s.withBranch(pRequests, s.boxRequestFile))
	auth.GET(b+"/leave", s.withBranch(pRequests, s.leavePeople))
	auth.GET(b+"/leave/:uid", s.withBranch(pRequests, s.leaveRecord))
	auth.POST(b+"/leave-adjust", s.withBranch(pOwner, s.adjustLeave))
	auth.GET(b+"/leave-types", s.withBranch(pRequests, s.leaveTypes))
	auth.POST(b+"/leave-types", s.withBranch(pOwner, s.saveLeaveType))
	auth.PUT(b+"/leave-types/:id", s.withBranch(pOwner, s.saveLeaveType))
	auth.GET(b+"/request-settings", s.withBranch(pRequests, s.requestSettings))
	auth.PUT(b+"/request-settings", s.withBranch(pOwner, s.saveRequestSettings))
	// money (§7.4, §7.5): paying out and taking back, the staff's accounts
	auth.GET(b+"/receipts/:rid/photo", s.withBranch(pRequests, s.boxReceiptPhoto))
	auth.POST(b+"/staff-money/pay", s.withBranch(pStaffPay, s.payStaff))
	auth.POST(b+"/staff-money/receive", s.withBranch(pStaffPay, s.receiveFromStaff))
	auth.POST(b+"/staff-money/:mid/cancel", s.withBranch(pStaffPay, s.cancelStaffMove))
	auth.GET(b+"/staff-ledger", s.withBranch(pStaffMoney, s.staffLedger))
	auth.GET(b+"/staff-ledger/:uid", s.withBranch(pStaffMoney, s.staffLedgerPerson))
	auth.POST(b+"/requests/:id/settle", s.withBranch(pRequests, s.checkPurchase))
	auth.POST(b+"/staff-money/supplier", s.withBranch(pStaffPay, s.paySupplier))
	auth.POST(b+"/staff-money/supplier/:pid/cancel", s.withBranch(pStaffPay, s.cancelSupplierPay))
	auth.GET(b+"/payroll", s.withBranch(pStaffMoney, s.payrollSheet))
	auth.POST(b+"/payroll/:month/settle", s.withBranch(pStaffMoney, s.settlePayroll))
	auth.POST(b+"/payroll/lines/:lid/undo", s.withBranch(pStaffMoney, s.undoPayroll))

	// the person's own: what is checked is in app (their role in the store,
	// their own requests)
	auth.GET("/work/requests", s.myRequests)
	auth.POST("/work/requests", s.newRequest)
	auth.GET("/work/requests/:id", s.myRequest)
	auth.PUT("/work/requests/:id", s.resubmitRequest)
	auth.POST("/work/requests/:id/withdraw", s.withdrawRequest)
	auth.POST("/work/requests/:id/answer", s.answerSwap)
	auth.POST("/work/requests/:id/revoke", s.askRevoke)
	auth.POST("/work/requests/:id/comment", s.myComment)
	auth.POST("/work/requests/:id/files", s.addRequestFile)
	auth.GET("/work/request-files/:id", s.myRequestFile)
	auth.DELETE("/work/request-files/:id", s.deleteRequestFile)
	auth.POST("/work/requests/:id/receipts/:rid/photo", s.addReceiptPhoto)
	auth.PUT("/work/requests/:id/receipts", s.purchaseReceipts)
	auth.POST("/work/requests/:id/settle", s.settlePurchase)
	auth.GET("/work/receipts/:rid/photo", s.myReceiptPhoto)
	auth.GET("/work/ledger", s.myLedger)
	auth.POST("/work/money/:mid/answer", s.answerMoney)
	auth.GET("/work/leave-balance", s.myLeaveBalance)
	auth.GET("/work/leave-preview", s.leavePreview)
}

func answer(c *gin.Context, v any, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

// ---- the back office ----

func (s *Server) requestBox(c *gin.Context, bid int64) {
	q := app.RequestQuery{Box: c.Query("box"), Kind: c.Query("kind"), Status: c.Query("status"), From: c.Query("from"), To: c.Query("to")}
	if v := c.Query("user"); v != "" {
		id, ok := idValue(v)
		if !ok {
			fail(c, app.ErrValidation("user is a number"))
			return
		}
		q.UserID = id
	}
	v, err := s.App.RequestBoxOf(c, currentUser(c), bid, q, reqLang(c), time.Now())
	answer(c, v, err)
}

func (s *Server) requestBadge(c *gin.Context, bid int64) {
	n, err := s.App.RequestBadge(c, currentUser(c), bid)
	answer(c, gin.H{"todo": n}, err)
}

// branchRequest reads :id and checks the request is the store's.
func (s *Server) branchRequest(c *gin.Context, bid int64) (*app.StaffRequest, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return nil, false
	}
	r, err := s.App.RequestOf(c, currentUser(c), id, reqLang(c), time.Now())
	if err == nil && r.BranchID != bid {
		err = app.ErrNotFound
	}
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return r, true
}

func (s *Server) boxRequest(c *gin.Context, bid int64) {
	if r, ok := s.branchRequest(c, bid); ok {
		c.JSON(200, r)
	}
}

func (s *Server) fileRequest(c *gin.Context, bid int64) {
	var in app.RequestInput
	if !bind(c, &in) {
		return
	}
	in.BranchID = bid
	if in.UserID == 0 {
		fail(c, app.ErrValidation("user_id is required"))
		return
	}
	v, err := s.App.NewRequest(c, currentUser(c), in, time.Now())
	answer(c, v, err)
}

func (s *Server) decideRequest(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	// approving a leave: what becomes of each shift it takes (§6.4); a
	// claim: the word on each receipt (§7.2)
	var in app.DecideInput
	if !bind(c, &in) {
		return
	}
	in.IdemKey = c.GetHeader("Idempotency-Key")
	v, err := s.App.DecideRequestFull(c, currentUser(c), bid, id, in, time.Now())
	answer(c, v, err)
}

func (s *Server) boxComment(c *gin.Context, bid int64) {
	if _, ok := s.branchRequest(c, bid); ok {
		s.myComment(c)
	}
}

func (s *Server) boxRequestFile(c *gin.Context, bid int64) {
	id, ok := idParam(c, "fid")
	if !ok {
		return
	}
	f, err := s.App.RequestFileOf(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) leavePeople(c *gin.Context, bid int64) {
	v, err := s.App.LeavePeopleOf(c, currentUser(c), bid, reqLang(c), time.Now())
	answer(c, v, err)
}

func (s *Server) leaveRecord(c *gin.Context, bid int64) {
	uid, ok := idParam(c, "uid")
	if !ok {
		return
	}
	v, err := s.App.LeaveRecord(c, currentUser(c), bid, uid)
	answer(c, gin.H{"entries": v}, err)
}

func (s *Server) adjustLeave(c *gin.Context, bid int64) {
	var in app.LeaveAdjust
	if !bind(c, &in) {
		return
	}
	err := s.App.AdjustLeave(c, currentUser(c), bid, in)
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) leaveTypes(c *gin.Context, bid int64) {
	v, err := s.App.LeaveTypes(c, bid, reqLang(c))
	answer(c, gin.H{"types": v}, err)
}

func (s *Server) saveLeaveType(c *gin.Context, bid int64) {
	var in app.LeaveType
	if !bind(c, &in) {
		return
	}
	in.ID = 0
	if c.Param("id") != "" {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		in.ID = id
	}
	v, err := s.App.SaveLeaveType(c, currentUser(c), bid, in)
	answer(c, v, err)
}

func (s *Server) requestSettings(c *gin.Context, bid int64) {
	v, err := s.App.RequestSettingsOf(c, bid)
	answer(c, v, err)
}

func (s *Server) saveRequestSettings(c *gin.Context, bid int64) {
	var in app.RequestSettings
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveRequestSettings(c, currentUser(c), bid, in)
	answer(c, v, err)
}

// ---- the person's own ----

func branchQuery(c *gin.Context) (int64, bool) {
	bid, ok := idValue(c.Query("branch"))
	if !ok {
		fail(c, app.ErrValidation("branch is required"))
	}
	return bid, ok
}

func (s *Server) myRequests(c *gin.Context) {
	bid, ok := branchQuery(c)
	if !ok {
		return
	}
	v, err := s.App.MyRequestsOf(c, currentUser(c), bid, reqLang(c), time.Now())
	answer(c, v, err)
}

func (s *Server) newRequest(c *gin.Context) {
	var in app.RequestInput
	if !bind(c, &in) {
		return
	}
	in.UserID = 0
	v, err := s.App.NewRequest(c, currentUser(c), in, time.Now())
	answer(c, v, err)
}

func (s *Server) myRequest(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.RequestOf(c, currentUser(c), id, reqLang(c), time.Now())
	answer(c, v, err)
}

func (s *Server) resubmitRequest(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.RequestInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ResubmitRequest(c, currentUser(c), id, in, time.Now())
	answer(c, v, err)
}

func (s *Server) withdrawRequest(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	err := s.App.WithdrawRequest(c, currentUser(c), id, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

// answerSwap: the colleague a swap or a shift given waits for says yes or no.
func (s *Server) answerSwap(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Yes bool `json:"yes"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.AnswerSwap(c, currentUser(c), id, in.Yes, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) askRevoke(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		From string `json:"from"`
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.AskRevoke(c, currentUser(c), id, in.From, in.Note, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) myComment(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.CommentRequest(c, currentUser(c), id, in.Note)
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) addRequestFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	up, ok := incoming(c, uploadActor(c, "rider"), app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	fid, err := s.App.AddRequestFile(c, currentUser(c), id, up)
	answer(c, gin.H{"id": fid}, err)
}

func (s *Server) myRequestFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.RequestFileOf(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) deleteRequestFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	err := s.App.DeleteRequestFile(c, currentUser(c), id)
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) myLeaveBalance(c *gin.Context) {
	bid, ok := branchQuery(c)
	if !ok {
		return
	}
	v, err := s.App.MyLeaveBalance(c, currentUser(c), bid, reqLang(c), time.Now())
	answer(c, gin.H{"balances": v}, err)
}

func (s *Server) leavePreview(c *gin.Context) {
	bid, ok := branchQuery(c)
	if !ok {
		return
	}
	in := app.LeaveAsk{Unit: c.Query("unit"), From: c.Query("from"), To: c.Query("to"), Half: c.Query("half"),
		Start: c.Query("start"), End: c.Query("end")}
	in.TypeID, _ = strconv.ParseInt(c.Query("type"), 10, 64)
	v, err := s.App.LeavePreview(c, currentUser(c), bid, in, reqLang(c), time.Now())
	answer(c, v, err)
}

// ---- money ----

func (s *Server) boxReceiptPhoto(c *gin.Context, bid int64) {
	id, ok := idParam(c, "rid")
	if !ok {
		return
	}
	f, err := s.App.ReceiptPhotoOf(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) payStaff(c *gin.Context, bid int64) {
	var in app.StaffMoveInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.PayStaff(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), time.Now())
	answer(c, v, err)
}

func (s *Server) receiveFromStaff(c *gin.Context, bid int64) {
	var in app.StaffMoveInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ReceiveFromStaff(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), time.Now())
	answer(c, v, err)
}

func (s *Server) cancelStaffMove(c *gin.Context, bid int64) {
	id, ok := idParam(c, "mid")
	if !ok {
		return
	}
	err := s.App.CancelMove(c, currentUser(c), bid, id, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) staffLedger(c *gin.Context, bid int64) {
	v, err := s.App.StaffLedgerOf(c, currentUser(c), bid)
	answer(c, v, err)
}

func (s *Server) staffLedgerPerson(c *gin.Context, bid int64) {
	uid, ok := idParam(c, "uid")
	if !ok {
		return
	}
	v, err := s.App.StaffLedgerPerson(c, currentUser(c), bid, uid, time.Now())
	answer(c, v, err)
}

func (s *Server) addReceiptPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	up, ok := incoming(c, uploadActor(c, "rider"), app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	err := s.App.AddReceiptPhoto(c, currentUser(c), id, rid, up)
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) myReceiptPhoto(c *gin.Context) {
	id, ok := idParam(c, "rid")
	if !ok {
		return
	}
	f, err := s.App.ReceiptPhotoOf(c, currentUser(c), id)
	sendPhoto(c, f, err)
}

func (s *Server) myLedger(c *gin.Context) {
	bid, ok := branchQuery(c)
	if !ok {
		return
	}
	v, err := s.App.MyLedger(c, currentUser(c), bid, time.Now())
	answer(c, v, err)
}

func (s *Server) answerMoney(c *gin.Context) {
	id, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in struct {
		Got bool `json:"got"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.AnswerMoney(c, currentUser(c), id, in.Got, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

// ---- buying for the store, the month's sheet (third batch, second half) ----

func (s *Server) purchaseReceipts(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.ExpenseAsk
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SavePurchaseReceipts(c, currentUser(c), id, in, time.Now())
	answer(c, v, err)
}

func (s *Server) settlePurchase(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.SettlePurchase(c, currentUser(c), id, time.Now())
	answer(c, v, err)
}

func (s *Server) checkPurchase(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.DecideInput
	if !bind(c, &in) {
		return
	}
	in.IdemKey = c.GetHeader("Idempotency-Key")
	v, err := s.App.CheckPurchase(c, currentUser(c), bid, id, in, time.Now())
	answer(c, v, err)
}

func (s *Server) paySupplier(c *gin.Context, bid int64) {
	var in app.SupplierPayInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.PaySupplier(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), time.Now())
	answer(c, v, err)
}

func (s *Server) cancelSupplierPay(c *gin.Context, bid int64) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	err := s.App.CancelSupplierPay(c, currentUser(c), bid, id, time.Now())
	answer(c, gin.H{"ok": true}, err)
}

func (s *Server) payrollSheet(c *gin.Context, bid int64) {
	v, err := s.App.PayrollSheetOf(c, currentUser(c), bid, c.Query("month"), time.Now())
	if err == nil && wantsXLSX(c) {
		payrollXLSX(c, v)
		return
	}
	answer(c, v, err)
}

func (s *Server) settlePayroll(c *gin.Context, bid int64) {
	var in app.PayrollInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SettlePayroll(c, currentUser(c), bid, c.Param("month"), in, c.GetHeader("Idempotency-Key"), time.Now())
	answer(c, v, err)
}

func (s *Server) undoPayroll(c *gin.Context, bid int64) {
	id, ok := idParam(c, "lid")
	if !ok {
		return
	}
	err := s.App.UndoPayroll(c, currentUser(c), bid, id, time.Now())
	answer(c, gin.H{"ok": true}, err)
}
