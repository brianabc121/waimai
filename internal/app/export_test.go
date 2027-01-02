package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/fx"
	"github.com/brianabc121/waimai/internal/media"
)

// ReadImportImage lets the tests run the reading of one picture without the
// job queue around it.
func (a *App) ReadImportImage(ctx context.Context, imageID int64) error {
	return a.readImportImage(ctx, imageID)
}

// NewsPushAt is the worker's news push as if it were then: the morning news
// goes out at eight in each country.
func (a *App) NewsPushAt(ctx context.Context, now time.Time) (int, error) {
	return a.newsPushAt(ctx, now)
}

// MakeCityListsAt works out every city's lists as if it were then; due:
// only those whose day has come, as the worker does (docs/GEO_DESIGN.md §6.7).
func (a *App) MakeCityListsAt(ctx context.Context, now time.Time, due bool) (int, error) {
	return a.makeCityLists(ctx, now, !due)
}

// MakeCityReportsAt is the worker's monthly data as if it were then, with a
// city needing only so many orders and stores (§7).
func (a *App) MakeCityReportsAt(ctx context.Context, now time.Time, orders, stores int) (int, error) {
	return a.makeCityReports(ctx, now, cityDataNeed{orders, stores})
}

// OnDays and BillOnDays are how the money pages ask for a store's days.
var (
	OnDays     = onDays
	BillOnDays = billOnDays
)

// OwedBackSQL is the condition for the orders that took in too much, and
// OwedBackPlain the same without the help for the index.
var (
	OwedBackSQL   = owedBackSQL
	OwedBackPlain = `(` + prepaidSQL + ` AND ` + overpaidSQL + ` > ` + overpaidBackSQL + `)`
)

// OrdersOut and OrdersMade are the orders behind the riders' bar and the
// finished tab of the kitchen's progress.
func (a *App) OrdersOut(ctx context.Context, branchID int64) ([]*Order, error) {
	return a.ordersOut(ctx, branchID)
}

func (a *App) OrdersMade(ctx context.Context, branchID int64, from, to time.Time) ([]*Order, error) {
	return a.ordersMade(ctx, branchID, from, to)
}

// ForgetSales is what happens to the sales shown on the stores' pages when
// they are too old.
func (a *App) ForgetSales() {
	a.sales.Forget(nil)
	a.monthly.Forget(nil)
}

// SetAIRetryWait shortens the wait before the model gateway sends again.
func SetAIRetryWait(d time.Duration) { aiRetryWait = d }

// batchEcho is a kind of batch work for the tests: the reader keeps each
// answer's text (or error) by the job's id.
var (
	batchEchoMu    sync.Mutex
	batchEchoGot   = map[string]string{}
	batchEchoReads = map[string]int{}
	batchEchoFail  = map[string]int{}
)

func init() {
	aiBatchReaders["test_echo"] = func(ctx context.Context, a *App, ref json.RawMessage, res *aiResult, err error) error {
		var id string
		_ = json.Unmarshal(ref, &id)
		batchEchoMu.Lock()
		defer batchEchoMu.Unlock()
		batchEchoReads[id]++
		if batchEchoFail[id] > 0 {
			batchEchoFail[id]--
			return errors.New("the answer could not be saved")
		}
		if err != nil {
			batchEchoGot[id] = "error: " + err.Error()
		} else {
			batchEchoGot[id] = res.Text
		}
		return nil
	}
}

// BatchEcho sends one piece of batch work per id, asking the model to say it.
func (a *App) BatchEcho(ctx context.Context, model string, batch bool, ids ...string) error {
	batchEchoMu.Lock()
	clear(batchEchoGot)
	clear(batchEchoReads)
	batchEchoMu.Unlock()
	var jobs []aiBatchJob
	for _, id := range ids {
		jobs = append(jobs, aiBatchJob{ID: id, Use: AIUse{Feature: "chat_assistant", Step: "learn", ActorKind: "system", Detail: "echo " + id},
			Ref: id, Req: aiRequest{Model: model, MaxTokens: 100, System: "Say the word.", Parts: []aiPart{{Text: id}}}})
	}
	return a.aiBatch(ctx, "test_echo", batch, jobs)
}

// BatchEchoFailOnce makes the reader fail the next time it is given the id.
func BatchEchoFailOnce(id string) {
	batchEchoMu.Lock()
	defer batchEchoMu.Unlock()
	batchEchoFail[id]++
}

// BatchEchoReads is how often the reader was given each id.
func BatchEchoReads() map[string]int {
	batchEchoMu.Lock()
	defer batchEchoMu.Unlock()
	return maps.Clone(batchEchoReads)
}

// SetBatchSave sets how often a batch the service took is saved before it
// is called off, and the wait between tries.
func SetBatchSave(tries int, wait time.Duration) {
	batchSaveTries, batchSaveWait = tries, wait
}

// BatchEchoGot is what the reader was given, by id.
func BatchEchoGot() map[string]string {
	batchEchoMu.Lock()
	defer batchEchoMu.Unlock()
	return maps.Clone(batchEchoGot)
}

// AICostOf is a call's price at the model's list price.
func AICostOf(model string, in, out int64) (float64, bool) { return aiCost(model, in, out, 0, 0) }

// SaveRawSetting saves a setting as an older version did, without the
// checks of the keys page (the relay pool's move of the old settings).
func (a *App) SaveRawSetting(ctx context.Context, key, value string) error {
	sealed, err := a.sealSetting(ctx, key, value)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO platform_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, sealed)
	return err
}

// MigrateRelaySettings runs the move of the old settings again.
func (a *App) MigrateRelaySettings(ctx context.Context) error { return a.migrateRelaySettings(ctx) }

// StoreTextOK counts one text the store is about to send (newstore.go).
func (a *App) StoreTextOK(ctx context.Context, branchID int64) (bool, error) {
	return storeTextOK(ctx, a.DB, branchID)
}

// AssistEvalWeekly runs the weekly evaluation's check now, whatever the
// day and the hour (the worker does it on Monday night).
func (a *App) AssistEvalWeekly(ctx context.Context) error { return a.assistEvalWeekly(ctx) }

// RunJobLane runs one turn of the quick lane of jobs, or of the long one.
func (a *App) RunJobLane(ctx context.Context, long bool) (int, error) {
	if long {
		return a.runLane(ctx, laneLong)
	}
	return a.runLane(ctx, laneQuick)
}

// SetMallCandidateCap changes how many stores one mall listing looks at.
func SetMallCandidateCap(n int) (old int) { old, mallCandidateCap = mallCandidateCap, n; return }

// AssistOfferKinds are the kinds and texts of the offers the assistant is
// given for a store's customer (brand 0: the main one), the store's switch
// to bring offers up as set.
func (a *App) AssistOfferKinds(ctx context.Context, branchID, brandID, customerID int64, promote bool) ([][2]string, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	w := &assistWorld{branch: b, c: &assistCase{Kind: "store", BranchID: branchID, BrandID: brandID, CustomerID: customerID},
		settings: &AssistSettings{Promote: promote}}
	os, err := a.assistOffersOf(ctx, w)
	out := [][2]string{}
	for _, o := range os {
		out = append(out, [2]string{o.Kind, o.Text})
	}
	return out, err
}

// PostImageBytes reads a picture of a post as the model is given it.
func (a *App) PostImageBytes(ctx context.Context, url string) []byte {
	return a.postImageBytes(ctx, url)
}

// SetReconcileOrphansMax sets how many files without a row one storage
// comparison notes.
func SetReconcileOrphansMax(n int) { reconcileOrphansMax = n }

// PostTestJournal writes one journal of kind through postJournal, moving
// amount from one account to another, under the store branchID (0: none).
func (a *App) PostTestJournal(ctx context.Context, kind string, branchID int64, currency string, from, to, amount int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		_, _, err := postJournal(ctx, tx, journal{Kind: kind, Idem: fmt.Sprintf("test_journal:%d", time.Now().UnixNano()),
			BranchID: branchID, Currency: currency, Actor: Actor{Type: "system"}},
			posting{Account: from, Amount: -amount}, posting{Account: to, Amount: amount})
		return err
	})
}

// TellOrderDelivered leaves the customer of an order the message of its
// delivery.
func (a *App) TellOrderDelivered(ctx context.Context, orderID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		return a.tellOrder(ctx, tx, orderID, "order.delivered", "订单已送达，欢迎评价", "Your order was delivered. Tell us how it was.")
	})
}

// SetMapLimit makes the delivery map's most addresses n; the returned
// function puts it back.
func SetMapLimit(n int) func() {
	was := mapLimit
	mapLimit = n
	return func() { mapLimit = was }
}

// SetSEOBatches sets how many jobs a run tells Google and how many
// addresses a request to IndexNow takes; the func puts them back.
func SetSEOBatches(jobs, indexNow int) func() {
	j, i := googleJobsPerRun, indexNowMax
	googleJobsPerRun, indexNowMax = jobs, indexNow
	return func() { googleJobsPerRun, indexNowMax = j, i }
}

// TrashUploadLate moves a file to the trash as a second worker would that
// read it before first() (another worker) did the same (review 2e50bcc M04).
func (a *App) TrashUploadLate(ctx context.Context, token string, first func()) (bool, error) {
	u, err := scanUpload(a.DB.QueryRow(ctx, `SELECT `+uploadCols+` FROM uploads WHERE token=$1`, token))
	if err != nil {
		return false, err
	}
	first()
	return a.trashUpload(ctx, a.objects(), u)
}

// CircleHasAt runs the two SQL tests of a circle (circleSQL with the middle
// known, circleHasSQL with a city's row) on one point, and circleKm's in Go,
// for the tests to compare (review 2e50bcc L04).
func (a *App) CircleHasAt(ctx context.Context, c LatLng, km float64, at LatLng) (known, row, goes bool, err error) {
	args := []any{at[0], at[1]}
	arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
	if err = a.DB.QueryRow(ctx, `SELECT `+circleSQL("$1::float8", "$2::float8", c, km, arg), args...).Scan(&known); err != nil {
		return
	}
	err = a.DB.QueryRow(ctx, `SELECT `+circleHasSQL("$1::float8", "$2::float8")+` FROM (SELECT $3::float8 lat, $4::float8 lng, $5::float8 km,
		greatest(0.1, cos(radians($3::float8))) cos) z`, at[0], at[1], c[0], c[1], km).Scan(&row)
	return known, row, circleKm(c, at) <= km, err
}

// SetListChunk makes the first step of the lists of the channels read about n
// things until the test ends, or with 0 has the area read whole at once.
func SetBillPage(n int) func() {
	old := billPageRows
	billPageRows = n
	return func() { billPageRows = old }
}

// SetFeeMonthGrace makes a month be over so long after its last moment.
func SetFeeMonthGrace(d time.Duration) func() {
	old := feeMonthGrace
	feeMonthGrace = d
	return func() { feeMonthGrace = old }
}

func SetListChunk(n int) func() {
	old := listChunk
	listChunk = n
	return func() { listChunk = old }
}

// PerHour is what a job pays an hour.
func PerHour(amount int64, unit string, gigHours int) float64 { return perHour(amount, unit, gigHours) }

// PlazaGrid is where the plaza measures a reader from.
func PlazaGrid(at LatLng) LatLng { return plazaGrid(at) }

// SetNow sets the clock a GeoTally counts the day by.
func (g *GeoTally) SetNow(now func() time.Time) { g.now = now }

// GeoCheckDueAt is the worker's turn of the AI check at a time.
func (a *App) GeoCheckDueAt(ctx context.Context, now time.Time) (int, error) {
	return a.geoCheckDue(ctx, now)
}

// GeoCitiesOnly keeps the AI check to these cities (the test database has
// many from other tests).
func (a *App) GeoCitiesOnly(ids ...int64) { a.geoCitiesOnly = ids }

// GeoNextAt is when the AI check's next scheduled run starts.
func GeoNextAt(now time.Time) time.Time { return geoNextAt(now) }

// SetLineStatsMin lets a test show a line's real times with fewer
// shipments; the returned func puts it back.
func SetLineStatsMin(n int) func() {
	was := lineStatsMin
	lineStatsMin = n
	return func() { lineStatsMin = was }
}

// NextDeparture is nextDeparture for the tests.
func NextDeparture(l *ParcelLine, tz *time.Location, now time.Time) *Departure {
	return nextDeparture(l, tz, now)
}

// RunParcelPush sends a customer's parcel reminder now, as its job would.
func (a *App) RunParcelPush(ctx context.Context, customerID int64, since time.Time) error {
	return a.runParcelPush(ctx, parcelPushJob{CustomerID: customerID, Since: since})
}

// ForgetReceivers is the worker deleting the receivers' IDs kept long enough.
func (a *App) ForgetReceivers(ctx context.Context) error { return a.forgetReceivers(ctx) }

// The vault (vault.go), for its tests.
func (a *App) Seal(ctx context.Context, purpose, what string, plain []byte) ([]byte, error) {
	return a.seal(ctx, purpose, what, plain)
}
func (a *App) Open(ctx context.Context, what string, sealed []byte) ([]byte, error) {
	return a.open(ctx, what, sealed)
}
func (a *App) StartVault(ctx context.Context, cfg config.Config) error { return a.startVault(ctx, cfg) }
func (a *App) DestroyDataKeys(ctx context.Context, now time.Time) (int, error) {
	return a.destroyDataKeys(ctx, now)
}
func SealedKey(sealed []byte) int32 { return sealedKey(sealed) }

// VaultPurpose adds a purpose for a test; undo takes it away.
func VaultPurpose(name string, monthly bool, keepDays int) (undo func()) {
	vaultPurposes[name] = vaultPurpose{monthly: monthly, keepDays: keepDays}
	return func() { delete(vaultPurposes, name) }
}

// SaveLegacySetting saves a key as it was sealed before DATA_KEY.
func (a *App) SaveLegacySetting(ctx context.Context, key, value string) error {
	gcm, err := a.legacyCipher()
	if err != nil {
		return err
	}
	nonce := randomBytes(gcm.NonceSize())
	_, err = a.DB.Exec(ctx, `INSERT INTO platform_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, gcm.Seal(nonce, nonce, []byte(value), []byte(key)))
	return err
}

// StoredWords is a message's words as the database keeps them: body, and
// sealed opened (chat_seal.go); plain is what body holds as it is.
func (a *App) StoredWords(ctx context.Context, table string, id int64) (words, plain string, err error) {
	var sealed []byte
	if err := a.DB.QueryRow(ctx, `SELECT body, sealed FROM `+table+` WHERE id=$1`, id).Scan(&plain, &sealed); err != nil {
		return "", "", err
	}
	return a.words(ctx, table, id, plain, sealed), plain, nil
}

func (a *App) ClearRecalled(ctx context.Context) error { return a.clearRecalled(ctx) }

// OldDataKey makes a purpose's data key of a past month (replacing one a run
// before made), as that month would have; SealWith seals under it.
func (a *App) OldDataKey(ctx context.Context, purpose string, month time.Time) (int32, error) {
	if _, err := a.DB.Exec(ctx, `DELETE FROM data_keys WHERE purpose=$1 AND month=$2`, purpose, month); err != nil {
		return 0, err
	}
	v := a.theVault()
	var id int32
	err := a.DB.QueryRow(ctx, `INSERT INTO data_keys (purpose, month, wrapped, master_id) VALUES ($1, $2, $3, $4) RETURNING id`,
		purpose, month, v.wrap(purpose, month, randomBytes(32)), v.masterID).Scan(&id)
	return id, err
}

func (a *App) SealWith(ctx context.Context, keyID int32, what string, plain []byte) ([]byte, error) {
	aead, err := a.openKey(ctx, keyID)
	if err != nil {
		return nil, err
	}
	out := []byte{vaultV1, byte(keyID >> 24), byte(keyID >> 16), byte(keyID >> 8), byte(keyID)}
	nonce := randomBytes(aead.NonceSize())
	out = append(out, nonce...)
	return aead.Seal(out, nonce, plain, sealAAD(what)), nil
}

func MsgWhat(table string, id int64) string  { return msgWhat(table, id) }
func LastWhat(table string, id int64) string { return lastWhat(table, id) }

func (a *App) Words(ctx context.Context, table string, id int64, body string, sealed []byte) string {
	return a.words(ctx, table, id, body, sealed)
}

// The sealed files of conversations (file_seal.go), for their tests.
func FileWhat(table, col, token string) string { return fileWhat(table, col, token) }
func IsSealedFile(b []byte) bool               { return isSealedFile(b) }
func (a *App) SealFileWith(ctx context.Context, keyID int32, what string, plain []byte) ([]byte, error) {
	aead, err := a.openKey(ctx, keyID)
	if err != nil {
		return nil, err
	}
	return fileKey{keyID, aead}.seal(what, plain), nil
}

// LastWords is a conversation list's last line as it reads (chat_seal.go).
func (a *App) LastWords(ctx context.Context, table string, id int64, text string, sealed []byte) string {
	return a.lastWords(ctx, table, id, text, sealed)
}

// PlanChecklistsAt, CloseChecklistsAt and RemindChecklistsAt are the worker's
// minute of the daily checklists of a store as if it were then.
func (a *App) PlanChecklistsAt(ctx context.Context, branchID int64, now time.Time) (int, error) {
	return a.planBranch(ctx, branchID, now)
}

func (a *App) CloseChecklistsAt(ctx context.Context, now time.Time) (int, error) {
	return a.closeChecklists(ctx, now)
}

func (a *App) RemindChecklistsAt(ctx context.Context, now time.Time) (int, error) {
	return a.remindChecklists(ctx, now)
}

// SummarizeChecklistsAt is the owners' evening summaries as if it were then.
func (a *App) SummarizeChecklistsAt(ctx context.Context, now time.Time) (int, error) {
	return a.summarizeChecklists(ctx, now)
}

// GrantLeaveAt 按给定时间发年假（员工申请第一批）。
func (a *App) GrantLeaveAt(ctx context.Context, now time.Time) (int, error) {
	return a.grantLeaveAt(ctx, now)
}

// RemindRequestsAt 按给定时间提醒没批的申请、清过期证明照片。
func (a *App) RemindRequestsAt(ctx context.Context, now time.Time) (int, error) {
	return a.remindRequestsAt(ctx, now)
}

// RotaOpenNoticeAt 按给定时间让没人回复的换班作废、推缺人班（员工申请第二批下）。
func (a *App) RotaOpenNoticeAt(ctx context.Context, now time.Time) (int, error) {
	return a.rotaOpenNoticeAt(ctx, now)
}

// CarryOutResignsAt 按给定时间让离职日过了的人离店（员工申请第三批下）。
func (a *App) CarryOutResignsAt(ctx context.Context, now time.Time) (int, error) {
	return a.carryOutResigns(ctx, now)
}

// RemindActionsAt 按给定时间提醒最后警告说明期快到、到期复核（员工申请第四批上）。
func (a *App) RemindActionsAt(ctx context.Context, now time.Time) (int, error) {
	return a.remindActions(ctx, now)
}

// StockDailyAt and StockAlertsAt run the inventory tasks as at a time.
func (a *App) StockDailyAt(ctx context.Context, now time.Time) (int, error) {
	return a.stockDailyAt(ctx, now)
}

func (a *App) StockAlertsAt(ctx context.Context, now time.Time) (int, error) {
	return a.stockAlertsAt(ctx, now)
}

// OrderDueAt runs 到订货日提醒 as at now.
func (a *App) OrderDueAt(ctx context.Context, now time.Time) (int, error) {
	return a.orderDueAt(ctx, now)
}

// StockSellBatch takes what an order batch's lines take from stock now, as
// placing it does (codex review 08d6ec0 M02: a gift the books cannot give at
// that moment is left out, the order goes on).
func (a *App) StockSellBatch(ctx context.Context, batchID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error { return stockSell(ctx, tx, batchID, Actor{Type: "system"}, false) })
}

// CheckStockTampered writes one move by hand inside a transaction, checks
// the store's books there and rolls back: stock moves can't be taken away,
// so a test that writes one wrong must not leave it behind.
func (a *App) CheckStockTampered(ctx context.Context, branchID int64, tamper string, args ...any) ([]string, error) {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, tamper, args...); err != nil {
		return nil, err
	}
	return checkStock(ctx, tx, branchID)
}

// AssistKBQuestions are the questions a store's assistant answers from (0:
// the platform's), as assistKB reads them for a reply.
func (a *App) AssistKBQuestions(ctx context.Context, branchID, brandID int64) ([]string, error) {
	ps, err := a.assistKB(ctx, branchID, brandID)
	out := []string{}
	for _, p := range ps {
		out = append(out, p.q)
	}
	return out, err
}

// StockTodoAt is the workbench's 库存待办 as at now.
func (a *App) StockTodoAt(ctx context.Context, u *User, branchID int64, now time.Time) (*StockTodo, error) {
	return a.stockTodoAt(ctx, u, branchID, now)
}

// NotesTidyAt runs the putting away of supplier notes not taken in as at now.
func (a *App) NotesTidyAt(ctx context.Context, now time.Time) (int, error) {
	return a.notesTidyAt(ctx, now)
}

// CountSnapshot is the book of a stock item at a moment (nil: now) as a
// count line written then keeps it (27.18): book, not made, being made,
// wastes waiting, count_seq.
func (a *App) CountSnapshot(ctx context.Context, branchID, itemID int64, at *time.Time) ([5]int64, error) {
	s, err := countSnapshot(ctx, a.DB, branchID, itemID, at)
	return [5]int64{s.book, s.pending, s.making, s.waiting, s.seq}, err
}

// SetCreditEntriesMax makes the store's balance page list so many entries,
// until the returned func puts the number back.
func SetCreditEntriesMax(n int) func() {
	was := creditEntriesMax
	creditEntriesMax = n
	return func() { creditEntriesMax = was }
}

// SetSupplierStatementMax makes a supplier's statement list so many entries
// at most, until the returned func puts the number back.
func SetSupplierStatementMax(n int) func() {
	was := supplierStatementMax
	supplierStatementMax = n
	return func() { supplierStatementMax = was }
}

// TypingHeld says a writer's "正在输入…" was told a moment ago and is still
// held back (typing.go): what a message that went lets go.
func TypingHeld(key string) bool {
	v, ok := typingSeen.Load(key)
	return ok && time.Since(v.(time.Time)) < TypingGap
}

// ExpiresOn is the last day a warning counts (审查 5b80f72 B16-23).
func ExpiresOn(now time.Time, loc *time.Location, months int) string {
	return expiresOn(now, loc, months)
}

// ---- review 5b80f72, batch 10: the assistant's learning and upkeep (B22b) ----

// MemoryKeepItems keeps a customer's memory to items, as a reading does.
func (a *App) MemoryKeepItems(ctx context.Context, scope, brand, customerID int64, items int) error {
	return a.inTx(ctx, func(tx pgx.Tx) error { return memoryKeepItems(ctx, tx, scope, brand, customerID, items) })
}

// AssistNightFor is one store's night as if it were then.
func (a *App) AssistNightFor(ctx context.Context, branchID int64, now time.Time) error {
	return a.assistNight(ctx, branchID, now)
}

// RunAssistWeekly makes a week's report as the job does; last: its last try.
func (a *App) RunAssistWeekly(ctx context.Context, branchID int64, week string, last bool) error {
	if last {
		ctx = context.WithValue(ctx, jobTryKey{}, jobMaxAttempts)
	}
	return a.runAssistWeekly(ctx, weeklyJob{Branch: branchID, Week: week})
}

// LearnApplyStage is the stage of a judged learning not yet written.
var LearnApplyStage = "apply"

// PutLearnWork writes a learning's work as it stands at a stage.
func (a *App) PutLearnWork(ctx context.Context, branchID, caseID int64, stage, state string) (int64, error) {
	var st learnState
	if err := json.Unmarshal([]byte(state), &st); err != nil {
		return 0, err
	}
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO assist_learn_work (branch_id, case_id, stage) VALUES ($1,$2,$3) RETURNING id`,
		branchID, caseID, stage).Scan(&id); err != nil {
		return 0, err
	}
	return id, a.saveLearnState(ctx, id, &st)
}

// LearnApplyWork writes a judged learning, as the end of its judging does.
func (a *App) LearnApplyWork(ctx context.Context, workID int64) error {
	return a.learnAfter(ctx, workID, "judge")
}

// EvalTotals counts an evaluation's items.
func (a *App) EvalTotals(ctx context.Context, r *AssistDebugRun, items []AssistDebugItem) (*AssistEvalSummary, error) {
	return a.evalTotals(ctx, r, items)
}

// DebugJudge grades one item with the model named.
func (a *App) DebugJudge(ctx context.Context, kind string, branch int64, model string, it AssistDebugItem) error {
	return a.debugJudge(ctx, kind, branch, AssistStep{Model: model}, it, "test")
}

// KeyOffAfterSyncRead is this process turning a key off after a sync read
// the key's row (review 5b80f72 B23-13).
func (a *App) KeyOffAfterSyncRead(keyID int64, state string) {
	g := a.aiGateway()
	g.rt.mu.Lock()
	defer g.rt.mu.Unlock()
	k := g.rt.key(keyID)
	k.state, k.stateReason, k.stateAt = state, state+": test", time.Now().Add(time.Minute)
}

// DropGateway leaves the app with no model service, as when the settings
// could not be read.
func (a *App) DropGateway() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.gateway = nil
}

// InTxAfterCommit runs fn in a transaction of inTx, with f to run after its
// commit (review 5b80f72 B25-13); fail rolls it back.
func (a *App) InTxAfterCommit(ctx context.Context, f func(), fail bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		afterCommit(tx, f)
		if fail {
			return errors.New("rolled back")
		}
		return nil
	})
}

// AfterCommitNow is afterCommit outside a transaction.
func (a *App) AfterCommitNow(f func()) { afterCommit(a.DB, f) }

// SetSitemapMax sets how many addresses a sitemap holds and forgets the
// counts the index kept (review 5b80f72 B28a-9); the func puts them back.
func SetSitemapMax(n int) func() {
	old := sitemapMax
	forget := func() {
		sitemapCounts.Lock()
		sitemapCounts.m = map[string]sitemapCount{}
		sitemapCounts.Unlock()
	}
	sitemapMax = n
	forget()
	return func() {
		sitemapMax = old
		forget()
	}
}

// UndoMoveSince takes back what a move into a test's own store did: the rows
// whose files it copied there are "not copied" again and its uploads are
// deleted, so that a later move does not look in another store for them.
func (a *App) UndoMoveSince(ctx context.Context, afterUpload int64) error {
	for _, s := range moveSources {
		if _, err := a.DB.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = NULL WHERE %s IN
			(SELECT token FROM uploads WHERE actor_type='move' AND id > $1)`, s.table, s.object, s.object), afterUpload); err != nil {
			return err
		}
	}
	_, err := a.DB.Exec(ctx, `UPDATE uploads SET state='deleted', deleted_at=now() WHERE actor_type='move' AND id > $1 AND state <> 'deleted'`, afterUpload)
	return err
}

// MoveColumns lists the columns the move to the object store fills, as
// "table.column", and the kinds of upload of the sources that are not one.
func MoveColumns() (cols []string, unknownKinds []string) {
	for _, s := range moveSources {
		cols = append(cols, s.table+"."+s.object)
		if uploadKinds[s.kind].bucket == "" {
			unknownKinds = append(unknownKinds, s.name+": "+s.kind)
		}
	}
	return cols, unknownKinds
}

// ObjectRefColumns lists the columns that hold the token of an object, as "table.column".
func ObjectRefColumns() []string {
	var out []string
	for _, r := range objectRefs {
		out = append(out, r[0]+"."+r[1])
	}
	return out
}

// BizDayOf is the store's business day at t (YYYY-MM-DD), for the tests to
// hold the SQL branch_biz_day to it.
func (b *Branch) BizDayOf(t time.Time) string { return dateOf(b.businessDay(t)) }

// CloseForTest closes an order whatever state it is in, as a lost parcel's
// claim paid out or a delivery platform's cancel does (closeOrder): the
// tests reach a closed order on the road without the long way round
// (review 4985cb9 C-5).
func (a *App) CloseForTest(ctx context.Context, orderID int64, reason string, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		return a.closeOrder(ctx, tx, o, "cancelled", reason, actor)
	})
}

// ForgetPresence lets a test write a seat again at once (presence.go writes
// one that stays the same at most every 20 seconds).
func ForgetPresence() {
	presenceWrote.Range(func(k, _ any) bool { presenceWrote.Delete(k); return true })
}

// ForgetThemePresetAsk lets the next look naming a colour scheme this
// process does not know send it to the database at once (the tests do not
// wait out themePresetsAfterBad).
func ForgetThemePresetAsk() {
	themePresetsMu.Lock()
	themePresetsLast = nil
	clear(themePresetsUnknown)
	themePresetsMu.Unlock()
}

// AskThemePresets is what a look naming a colour scheme this process does
// not know does; it says whether they were read again.
func AskThemePresets() bool { return readPresetsSince(themePresetsFrom.Load()) }

// ExpandPDFStep puts a PDF's pages where its step is in a manual's draft.
func (a *App) ExpandPDFStep(ctx context.Context, manualID, fileID int64, pages []int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error { return expandPDFStep(ctx, tx, manualID, fileID, pages) })
}

// TagNewsLeads is one turn of the model reading the inbox's leads.
func (a *App) TagNewsLeads(ctx context.Context) (int, error) { return a.tagNewsLeads(ctx) }

// PresenceMarks is how many seats this process remembers having written;
// AgePresenceMarks makes them, and the last sweep, that much older.
func PresenceMarks() (n int) {
	presenceWrote.Range(func(_, _ any) bool { n++; return true })
	return
}

func AgePresenceMarks(d time.Duration) {
	presenceWrote.Range(func(k, v any) bool {
		m := v.(presenceMark)
		m.at = m.at.Add(-d)
		presenceWrote.Store(k, m)
		return true
	})
	presenceSwept.Store(presenceSwept.Load() - int64(d))
}

// ---- 代码审查 R11 第 7 批 ----

// SetImageLinkWaits 改图片链接的两个时限：等对方网站多久、等媒体服务画多久。
func SetImageLinkWaits(link, draw time.Duration) func() {
	l, d := imageLinkWait, imageDrawWait
	imageLinkWait, imageDrawWait = link, draw
	return func() { imageLinkWait, imageDrawWait = l, d }
}

// SetMedia 换掉媒体服务（测试里放一个慢的、或者挂掉的）。
func (a *App) SetMedia(w media.Worker) func() {
	old := a.media
	a.media = w
	return func() { a.media = old }
}

// MediaWorker 现在用的媒体服务。
func (a *App) MediaWorker() media.Worker { return a.media }

// OrderToken is the customer's link to an order, minted anew from its nonce.
func (a *App) OrderToken(nonce []byte) string { return a.orderToken(nonce) }

// FeeStatementNotesAt sends one merchant the note of last month's fee
// statement as it would be sent at a moment (docs/PLATFORM_FEE_DESIGN.md §4.5).
func (a *App) FeeStatementNotesAt(ctx context.Context, now time.Time, merchantID int64) (int, error) {
	return a.feeStatementNotesAt(ctx, now, merchantID)
}

// FeeStatementText is the note of a month's fee statement.
func FeeStatementText(s *FeeStatement) string { return feeStatementText(s) }

// BeginFeeLimitsTx is BeginFeeLimits in the caller's transaction: the limits
// are the whole test database's, so the test tries it on a table it emptied
// and rolls everything back.
func BeginFeeLimitsTx(ctx context.Context, tx pgx.Tx, username string) ([]FeeLimit, error) {
	return beginFeeLimits(ctx, tx, username)
}

// FeeSignupRatesTx is FeeSignupRates in the caller's transaction: a
// country's rates are the whole test database's, so the test saves them in
// a transaction it rolls back.
func FeeSignupRatesTx(ctx context.Context, tx pgx.Tx, country string, modes []string) (*FeeLinkRates, error) {
	return feeLinkRates(ctx, tx, 0, country, feeKindOf(&Branch{ServiceModes: modes}))
}

// BookStatementWhole puts a coupon statement into its merchant's balance
// whole and marks its orders, as it was before the coupons went in order by
// order: the journal 00400 wrote for every statement (mb_coupon:<id>), and
// the mark 00401 put on the orders behind a statement booked so. For the
// tests of what was there before.
func (a *App) BookStatementWhole(ctx context.Context, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var merchantID, branchID, amount int64
		var currency, month string
		if err := tx.QueryRow(ctx, `SELECT b.merchant_id, s.branch_id, s.currency, s.amount, to_char(s.month, 'YYYY-MM')
			FROM platform_settlements s JOIN branches b ON b.id = s.branch_id WHERE s.id = $1 AND s.booked_at IS NULL FOR UPDATE OF s`, id).
			Scan(&merchantID, &branchID, &currency, &amount, &month); err != nil {
			return err
		}
		bal, in, err := mbPair(ctx, tx, acctMBCoupon, merchantID, branchID, currency)
		if err != nil {
			return err
		}
		if err := postNew(ctx, tx, journal{Kind: "mb_coupon", Idem: fmt.Sprintf("mb_coupon:%d", id), BranchID: branchID, Currency: currency,
			Actor: Actor{Type: "system"}, Note: "coupon statement " + month}, posting{bal.ID, amount}, posting{in.ID, -amount}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE platform_settlements SET booked_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE orders o SET subsidy_statement_id = s.id
			FROM platform_settlements s JOIN branches b ON b.id = s.branch_id
			WHERE s.id = $1 AND o.branch_id = s.branch_id AND o.currency = s.currency AND `+settlementOrderSQL, id)
		return err
	})
}

// SubsidyWaits is what SubsidyReturnBeforeCompletion saw.
type SubsidyWaits struct {
	// Waited: the refund's row was written and not booked while the order
	// was not completed; BalanceThen is the merchant's balance at that moment.
	Waited      bool
	BalanceThen int64
	// Once the order is completed: the merchant's balance, what the coupons
	// brought in and what refunds took back, whether the row is booked, and
	// what the order's check says.
	Balance, Brought, Back int64
	Booked                 bool
	Problems               []string
}

// SubsidyReturnBeforeCompletion runs, in a transaction that is rolled back,
// a refund that leaves the platform's coupons only now of an order that is
// not completed yet, and then the order's completion (W72): the refund's
// row waits, and leaves the merchant's balance the moment the coupons go
// in. No order with platform coupons is refunded by dish before it is
// completed today (only a shipment lost on the way is, and shipments take
// no platform coupons, D12); the books are ready for one all the same.
func (a *App) SubsidyReturnBeforeCompletion(ctx context.Context, orderID, now int64) (*SubsidyWaits, error) {
	var out SubsidyWaits
	undo := errors.New("undo")
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var refundID, merchantID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_refunds (order_id, branch_id, lines, amount, method, reason, reason_kind, cash_part)
			SELECT o.id, o.branch_id, '[]', 1, 'x', 'x', 'store', 1 FROM orders o WHERE o.id = $1 RETURNING id`, orderID).Scan(&refundID); err != nil {
			return err
		}
		if err := returnOrderSubsidy(ctx, tx, orderID, refundID, now, Actor{Type: "system"}); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT b.merchant_id, (SELECT r.booked_at IS NULL FROM order_subsidy_returns r WHERE r.refund_id = $2)
			FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.id = $1`, orderID, refundID).Scan(&merchantID, &out.Waited); err != nil {
			return err
		}
		read := func(bal, in, back *int64) error {
			return tx.QueryRow(ctx, `SELECT COALESCE(sum(balance) FILTER (WHERE kind = 'mb_balance'), 0),
					-COALESCE(sum(balance) FILTER (WHERE kind = 'mb_coupon'), 0), COALESCE(sum(balance) FILTER (WHERE kind = 'mb_back'), 0)
				FROM wallet_accounts WHERE merchant_id = $1 AND starts_with(kind, 'mb_')`, merchantID).Scan(bal, in, back)
		}
		var in, back int64
		if err := read(&out.BalanceThen, &in, &back); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status = 'picked_up', completed_at = now() WHERE id = $1`, orderID); err != nil {
			return err
		}
		if err := bookOrderSubsidy(ctx, tx, orderID); err != nil {
			return err
		}
		if err := read(&out.Balance, &out.Brought, &out.Back); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT booked_at IS NOT NULL FROM order_subsidy_returns WHERE refund_id = $1`, refundID).Scan(&out.Booked); err != nil {
			return err
		}
		var err error
		if out.Problems, err = checkOrderSubsidy(ctx, tx, orderID); err != nil {
			return err
		}
		return undo
	})
	if errors.Is(err, undo) {
		err = nil
	}
	return &out, err
}

// ChangeCustomerForTest is the account the change of an order is kept for,
// made when the number has none.
func (a *App) ChangeCustomerForTest(ctx context.Context, orderID int64) (id int64, err error) {
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		id, err = a.changeCustomer(ctx, tx, orderID)
		return err
	})
	return id, err
}

// LevelCostCodes are the countries of the rules tried, in the order a
// number of a shared calling code is counted for.
var LevelCostCodes = levelCostCodes

// CheckOrdersBooks checks the orders the way the check of the whole books
// does: all of them together.
func CheckOrdersBooks(ctx context.Context, q Querier, ids []int64) (map[int64][]string, error) {
	p := orderProblems{}
	err := checkOrdersBooks(ctx, q, ids, p)
	return p, err
}

// TickSlowForTest runs the worker's housekeeping once, without the lane of
// the money books beside it.
func (w *Worker) TickSlowForTest(ctx context.Context) { w.tickSlow(ctx) }

// DropSmalls is the daily clean-up's part of the small pictures.
func (a *App) DropSmalls(ctx context.Context) error { return a.dropSmalls(ctx) }

// TgSlots are the places for ads in a list of n cards (TG3).
var TgSlots = tgSlots

// TgBidderForTest is a plan in an auction: its merchant, its score and
// the place of its card in the list without ads.
type TgBidderForTest struct {
	Merchant int64
	Score    int64
	Card     int
}

// TgPlaceForTest puts bidders (best first) at the places of a list of n
// cards: who won which place, and who was next after each (-1: none).
func TgPlaceForTest(bs []TgBidderForTest, n int, slots []int) [][3]int {
	in := make([]tgBidder, len(bs))
	for i, b := range bs {
		in[i] = tgBidder{merchant: b.Merchant, score: b.Score, card: b.Card, spot: i}
	}
	var out [][3]int
	for _, w := range tgPlace(in, n, slots) {
		out = append(out, [3]int{w.bidder, w.slot, w.next})
	}
	return out
}

// TgSearchSlots are the places for ads in a search of n results (TG4).
var TgSearchSlots = tgSearchSlots

// TgSeenForTest is what a list keeps of the ads the pages before showed (TG67).
func TgSeenForTest(codes []string) map[string]bool { return tgSeenCodes(codes) }

// TgRates works C out as the day's first hourly run does (TG22).
func (a *App) TgRates(ctx context.Context) error { return a.tgRates(ctx) }

// TgCardOf reads an ad's token as a click would.
func (a *App) TgCardOf(token string) (kind, term string, slot int, bid int64, e, c, r, q int, price int64, ok bool) {
	x, ok := a.tgRead(token)
	if !ok {
		return
	}
	return x.Kind, x.Term, x.Slot, x.Bid, x.E, x.C, x.R, x.Q, x.Price, true
}

// TgChargeUntil books the paid clicks made before until, by their hours.
func (a *App) TgChargeUntil(ctx context.Context, until time.Time) (int, error) {
	return a.tgChargeUntil(ctx, until)
}

// TgCardForTest is what an ad's card says, to sign a token as the auction
// would have (the samples of a day's clicks at set prices): E and C at
// 1.00, so that R is the quality; Age is how long ago it was shown.
type TgCardForTest struct {
	Plan, Merchant, Branch, Brand int64
	Currency                      string
	Slot                          int
	Bid, Floor, Price, Next       int64
	Q                             int
	Age                           time.Duration
	// Kind and Term: nearby when not said
	Kind, Term string
	// a listing's of the plaza: its channel, what it is and which
	Ch, Tk string
	Ti     int64
	// a person's 推一推 (Plan, Merchant, Branch, Brand none)
	Boost, Person int64
}

// TgTokenForTest signs a card.
func (a *App) TgTokenForTest(c TgCardForTest) string {
	kind := c.Kind
	if kind == "" {
		kind = tgNearby
	}
	return a.tgSign(tgCard{Plan: c.Plan, Merchant: c.Merchant, Branch: c.Branch, Brand: c.Brand, Currency: c.Currency, Kind: kind, Term: c.Term,
		Slot: c.Slot, Bid: c.Bid, E: 100, C: 100, R: c.Q, Q: c.Q, Next: c.Next, Floor: c.Floor, Price: c.Price,
		Shown: time.Now().Add(-c.Age).Unix(), Nonce: tgNonce(), Ch: c.Ch, Tk: c.Tk, Ti: c.Ti, Boost: c.Boost, Person: c.Person})
}

// FxForgetForTest drops the rates page's cached answers and version.
func FxForgetForTest() { fxForget() }

// FxPublicForTest has a test's server answer for Open Exchange Rates
// (/latest.json) and the public Frankfurter (/v2/…), until back is called.
func FxPublicForTest(addr string) (back func()) {
	fxClientsMu.Lock()
	defer fxClientsMu.Unlock()
	was, had := fxClients[""]
	fxOXRBase, fxClients[""] = addr, fx.NewFrankfurter(addr+"/v2")
	return func() {
		fxClientsMu.Lock()
		defer fxClientsMu.Unlock()
		if fxOXRBase = ""; had {
			fxClients[""] = was
		} else {
			delete(fxClients, "")
		}
	}
}

// CheckWalletSince is the hourly check: what was written after a journal
// and a posting.
func (a *App) CheckWalletSince(ctx context.Context, journal, posting int64) ([]string, error) {
	return a.checkWalletSince(ctx, journal, posting)
}

// FeeLineKinds are the kinds of journal the fee pages know.
var FeeLineKinds = feeLineKinds

// NightOf is when the night a moment belongs to started; OrdersToCheck are
// the orders a night's check looks at.
var NightOf = nightOf

func (a *App) OrdersToCheck(ctx context.Context, since time.Time, part int) ([]int64, error) {
	return a.ordersToCheck(ctx, since, part)
}

// FollowSweepAt is the worker's sweep of following as if it were then: the
// pushes keep to the reader's clock (docs/FOLLOW_DESIGN.md GS62).
func (a *App) FollowSweepAt(ctx context.Context, now time.Time) (int, error) {
	return a.followSweepAt(ctx, now)
}

// CustomerZoneOf is the clock a customer lives by.
func (a *App) CustomerZoneOf(ctx context.Context, customerID int64) (*time.Location, error) {
	return a.customerZone(ctx, customerID, map[int64]*time.Location{})
}

// FollowCountFaults compares every kept number of following with its rows,
// as the night's check does, and answers how many were not right.
func (a *App) FollowCountFaults(ctx context.Context) (int, error) {
	_, faults, err := a.checkFollowCounts(ctx, time.Now(), -1)
	return len(faults), err
}

// HashTokenOf is how a session's token is kept, for a test that makes a
// session no page would hand out.
func HashTokenOf(token string) []byte { return hashToken(token) }

// HouseAlertRoundAt tells the searches kept and the wants of homes as if
// it were then (homes_alerts.go); HouseQuietAt says whether then is night
// at a place.
func (a *App) HouseAlertRoundAt(ctx context.Context, now time.Time) (int, error) {
	return a.houseAlertRound(ctx, now, 0)
}

// HouseAlertRoundSettled is the round as the worker runs it, with homes out
// for less than settle left for the next.
func (a *App) HouseAlertRoundSettled(ctx context.Context, now time.Time, settle time.Duration) (int, error) {
	return a.houseAlertRound(ctx, now, settle)
}

// JobAlertRoundAt tells the cards with 有新的告诉我 on of new jobs as if it
// were then (hire_alerts.go).
func (a *App) JobAlertRoundAt(ctx context.Context, now time.Time) (int, error) {
	return a.jobAlertRound(ctx, now, 0)
}

func HouseQuietAt(now time.Time, cc string, lat, lng float64) bool {
	return houseQuietNow(now, cc, lat, lng)
}

// TasteOrdersAt is TasteOrders as it would run at that time.
func (a *App) TasteOrdersAt(ctx context.Context, now time.Time) (int, error) {
	return a.tasteOrdersAt(ctx, now)
}

// PostSimilarAt is RunPostSimilar as it would run at that time: for all the
// posts (mode 1), or for those with something new alone (-1).
func (a *App) PostSimilarAt(ctx context.Context, now time.Time, mode int) (int, error) {
	return a.postSimilarAt(ctx, now, mode)
}

// SetRecoCity sets how many of a city's own posts a pool of "推荐" takes
// (its newest, and the best of two weeks beside), and answers what puts
// the numbers back.
func SetRecoCity(newest, good int) func() {
	n, g := recoCityNew, recoCityGood
	recoCityNew, recoCityGood = newest, good
	return func() { recoCityNew, recoCityGood = n, g }
}

// the words of a sheet of homes (homes_import.go)
var (
	HouseAmountForTest   = houseAmount
	HouseAgentFeeForTest = houseAgentFeeOf
	HouseDayForTest      = houseDayOf
)

// RunCommunityReviewOf has the model read one post or comment, as its job does.
func (a *App) RunCommunityReviewOf(ctx context.Context, kind string, id int64) error {
	return a.runCommunityReview(ctx, communityReviewJob{Kind: kind, ID: id})
}

// AIPicsForTest says what the model is told of some pictures given on a
// sheet, and how many pictures it is given (moderation.go aiPics).
func AIPicsForTest(ctx context.Context, r CommunityRules, shots [][]byte, all int) (said string, pictures int) {
	for _, p := range aiPics(ctx, r, shots, all) {
		if p.Text != "" {
			said = p.Text
		} else {
			pictures++
		}
	}
	return said, pictures
}

// SetPlazaWindowForTest has the newest posts of a city looked at so many at
// a time, and so many times at most (docs/PLAZA_PERF_DESIGN.md PF3; 0 times:
// asked of all there are at once), until the function it answers with is called.
func SetPlazaWindowForTest(size, times int) func() {
	n, k := plazaWindow, plazaWindows
	plazaWindow, plazaWindows = size, times
	return func() { plazaWindow, plazaWindows = n, k }
}

// The lists of what may travel are made with the heat, of posts that go by
// their numbers of then: tests write the numbers themselves, and have the
// posts themselves asked unless they say otherwise (SetRecoTogetherForTest).
// So do they have "推荐" found anew each time it is opened (SetRecoAgainForTest).
func init() {
	plazaPicksFor, recoReopen = 0, 0
}

// SetRecoAgainForTest has "推荐" opened again go on with what was found for
// so long, until the function it answers with is called.
func SetRecoAgainForTest(reopen time.Duration) func() {
	d := recoReopen
	recoReopen = reopen
	return func() { recoReopen = d }
}

// SetRecoTogetherForTest has the places "推荐" finds its candidates in asked
// all at once, of so many posts at the head of each (docs/PLAZA_PERF_DESIGN.md
// PF13), going by the lists made with the heat or not; or (0) each by
// itself, of all there are; until the function it answers with is called.
func SetRecoTogetherForTest(lead int, lists bool) func() {
	l, on, d := recoLead, recoTogether, plazaPicksFor
	recoTogether = lead > 0
	if lead > 0 {
		recoLead = lead
	}
	if plazaPicksFor = 0; lists {
		plazaPicksFor = time.Hour
	}
	return func() { recoLead, recoTogether, plazaPicksFor = l, on, d }
}

// RecoFoundForTest is what "推荐" of a city finds for a reader before it is
// mixed: each post with the place it was found in, in that order, and
// whether there is more than was taken.
func (a *App) RecoFoundForTest(ctx context.Context, v PostViewer, plazaID int64, q PlazaQuery) ([]string, bool, error) {
	p, err := loadPlaza(ctx, a.DB, plazaID)
	if err != nil {
		return nil, false, err
	}
	stores, _, err := plazaStores(ctx, a.DB, plazaID)
	if err != nil {
		return nil, false, err
	}
	hr, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, false, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, false, err
	}
	pool, err := a.recoFind(ctx, v, p, stores, hr, rr, q, nil, time.Now(), nil, nil)
	if err != nil {
		return nil, false, err
	}
	var out []string
	for _, c := range pool.C {
		out = append(out, fmt.Sprintf("%s %d %s %.3f %v%s", c.Src, c.ID, c.Ring, c.Q, c.Trial, c.By))
	}
	return out, pool.Capped, nil
}

// MakePlazaPicksForTest makes the lists shared by every reader, as the heat's run does.
func (a *App) MakePlazaPicksForTest(ctx context.Context) error {
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	return a.makePlazaPicks(ctx, rr)
}

// HeatOfDirtyForTest is the heat's run between two full ones: only the
// posts something happened to.
func (a *App) HeatOfDirtyForTest(ctx context.Context) (int, error) { return a.postHeat(ctx, false) }

// HeatRoundsForTest is the worker's heat run, to be called turn by turn.
func (a *App) HeatRoundsForTest() func(ctx context.Context) (int, error) {
	h := &heatRound{}
	return func(ctx context.Context) (int, error) { return h.run(ctx, a) }
}

// BlurPoint is the point shown of one who goes to people (blurPoint).
func (a *App) BlurPoint(owner string, lat, lng float64) (float64, float64) {
	return a.blurPoint(owner, lat, lng)
}

// Parts is the red number of the inbox by kind.
func (in *Inbox) Parts() map[string]int { return in.parts }

// TellForTest leaves a notice for a customer.
func (a *App) TellForTest(ctx context.Context, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error { return tell(ctx, tx, customerID, Message{Kind: "order", Title: "通知"}) })
}

// what came of an item of a batch, and the alerts' ways (review 1184f67 b6)
func (a *App) OpsItemDone(ctx context.Context, jobID int64, seq int, status string) error {
	return a.opsItemDone(ctx, jobID, seq, status, nil, nil, nil, "", "")
}

var (
	SendAlertForTest = sendAlert
	YpSpansApartTest = ypSpansApart
)

// SchemeAddedElsewhere is the same of one scheme by its name.
func SchemeAddedElsewhere(theme, key string) bool { return schemeAddedElsewhere(theme, key) }

// FeatureHidden is featureHidden: what the platform has closed to every store.
func (a *App) FeatureHidden() []string { return a.featureHidden(context.Background()) }

// ForgetPlatformFeatures drops the kept platform_features (features_platform.go).
func (a *App) ForgetPlatformFeatures() { a.platformFeaturesSaved() }

// TipRuleKeys are the features of the system's suggestions, in their order
// (features_tips.go).
func TipRuleKeys() []string {
	out := []string{}
	for _, r := range tipRules {
		out = append(out, r.key)
	}
	return out
}

// TryTipRule asks one rule of the suggestions of a store, whatever it has on.
func (a *App) TryTipRule(ctx context.Context, branchID int64, key string) (bool, string, []int, error) {
	for _, r := range tipRules {
		if r.key == key {
			var yes bool
			var why string
			nums := []int{}
			err := a.DB.QueryRow(ctx, r.sql, branchID).Scan(&yes, &why, &nums)
			return yes, why, nums, err
		}
	}
	return false, "", nil, ErrNotFound
}

// StrangerSweepAt is the worker's task of 陌生消息 as if it were then, and
// CustomerZone the clock it goes by.
func (a *App) StrangerSweepAt(ctx context.Context, now time.Time) (int, error) {
	return a.strangerSweepAt(ctx, now)
}

func (a *App) CustomerZone(ctx context.Context, customerID int64) (*time.Location, error) {
	return a.customerZone(ctx, customerID, map[int64]*time.Location{})
}
