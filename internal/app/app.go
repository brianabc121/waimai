// Package app holds the business use cases. HTTP handlers and the worker call
// into it; it never sees gin.Context.
package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/brianabc121/waimai/internal/keep"
	"github.com/brianabc121/waimai/internal/storage"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/media"
)

// NotifyChannel is the PostgreSQL NOTIFY channel used for refresh hints.
const NotifyChannel = "waimai_events"

// SMSSender delivers a text message. Implementations for real providers live
// in internal/sms; the default only logs that a message was produced.
type SMSSender interface {
	Send(ctx context.Context, phone, message string) error
}

type LogSMS struct{}

func (LogSMS) Send(_ context.Context, phone, _ string) error {
	log.Printf("sms: message for phone ending %s not sent (no SMS provider configured)", last4(phone))
	return nil
}

func last4(s string) string {
	if len(s) <= 4 {
		return "****"
	}
	return s[len(s)-4:]
}

type App struct {
	DB     *pgxpool.Pool
	Secret []byte
	// vault seals the stored sensitive data with DATA_KEY (vault.go)
	vault *vault
	// plaza is what every reading of the plaza asks for, in memory (plaza_kept.go)
	plaza *plazaKept
	// channels: what its other channels ask for each time (plaza_channels.go)
	channels *channelsKept
	// emptiedDone: this worker looked for the orders given back whole before
	// 00402 (bookMerchantBalances)
	emptiedDone int32 // atomic
	// media runs ffmpeg and reads uploaded spreadsheets: in the media
	// container when MEDIA_URL is set (docs/SECURITY_DESIGN.md Q18)
	media      media.Worker
	SMS        SMSSender // read with smsSender()
	OTPDevEcho bool
	// OpenSandbox: this is the open API's sandbox site, whose keys are
	// hm_test_ (docs/OPEN_API_DESIGN.md §10).
	OpenSandbox bool
	// Push delivers reminders to riders, by device platform (android, ios,
	// web). A platform with no sender is skipped.
	Push map[string]PushSender
	// PublicBaseURL is the customer-facing origin, used for order links in SMS.
	PublicBaseURL string
	// SiteURL is the company website's address: the platform's Organization
	// has its @id there (docs/GEO_DESIGN.md §11.2); "" while there is none.
	SiteURL string
	// SiteDomain is the domain of the stores' own pages when the App is not
	// built from a configuration (tests); see siteDomain().
	SiteDomain string
	// geoCitiesOnly, in a test, are the only cities the AI check asks about.
	geoCitiesOnly []int64
	// SEONoIndex keeps the whole site out of search engines: true, false, or
	// "" for "when there is no PublicBaseURL" (SiteNoIndex, docs/SEO_DESIGN.md).
	SEONoIndex string
	// NewsFetchLocal lets the news's sources be on this machine or network
	// (the tests' own feeds); never on a server.
	NewsFetchLocal bool
	// ImageLinkLocal lets the pictures of links (image_links.go) be http and
	// on this machine or network (the tests' own server); never on a server.
	ImageLinkLocal bool
	// WebhookLocal lets the open API's webhook addresses be http and on
	// this machine or network (the tests' own receivers); never on a server.
	WebhookLocal bool
	// TelegramAPI is where the bots' requests go instead of Telegram (the
	// tests' own server).
	TelegramAPI string
	telegram    *telegramHold
	// CaptchaVerify checks the sign-up's human check; nil asks Cloudflare
	// Turnstile (tests put their own).
	CaptchaVerify CaptchaVerifier
	// LookupCNAME looks up a merchant's domain; nil uses the system resolver.
	LookupCNAME func(ctx context.Context, host string) (string, error)
	// MapsOff is set when the platform has no map key. Customers cannot pin
	// an address then, so every store behaves as "pick a zone from a list".
	MapsOff bool
	// Router plans a rider's round trip on real roads. Without one the
	// planned route of a trip is a straight-line estimate.
	Router Router
	// Translator translates menus; nil when no service is set up.
	Translator Translator
	// Objects is the object store new files go to; nil keeps them in the
	// database (docs/OBJECT_STORAGE_DESIGN.md). Read with objects().
	Objects storage.Store
	// objectsOn says new files go there; without it Objects only serves the
	// files it already holds.
	objectsOn bool
	// objectsFixed keeps Objects as set (tests) when the settings are read again.
	objectsFixed bool
	// MenuReader reads goods off a picture of a price list; PriceChecker
	// is the optional second reading that prices are compared with.
	MenuReader   MenuReader
	PriceChecker PriceChecker
	// track follows the parcel stores' last mile (17TRACK); nil without a key.
	track trackClient
	// gateway is the model service every model call goes through.
	gateway *modelGateway
	// indexing tells Google's Indexing API about jobs (seo_notify.go); nil
	// without a service account.
	indexing *googleAccount
	// aiLearned: what each model service turned down, by service
	aiLearned map[string]*aiLearned
	// relayRT is what the relay pool learned of each key; it outlives
	// every rebuild of the pool.
	relayRT *relayRuntime
	// ReadBackoff, when set, replaces the wait between two tries at reading
	// one picture (tests).
	ReadBackoff time.Duration
	// SendTap, when set, stands around each message this system sends by
	// itself (the assistant's answers, a sending of cards, the notes to a
	// store): it calls send to let it go, or returns an error instead (tests
	// watch what went out, or play a failure).
	SendTap func(from, to, kind, text, ex string, send func() error) error

	// The four fields above are rebuilt when an administrator saves a key
	// (settings.go); mu guards them. base is the configuration from the
	// environment and effective the one in use, with the saved keys over it.
	mu          *sync.RWMutex
	base        config.Config
	effective   *config.Config
	settingsSig string

	// fixed caches the language page's corrections of system texts.
	fixed *sysFixCache
	// sales keeps the sales shown on the stores' pages, monthly the month's
	// of every brand on the mall's cards.
	sales *keep.Store[storeSales]
	// the store pages' "最早可约" (booking_soon.go)
	soon    *keep.Store[*BookingSoon]
	monthly *keep.Store[map[int64]int]
	// users keeps who is signed in, for the requests that only read.
	users *userCache
	// helper keeps what the platform added to the helper's catalog
	// (helper_admin.go).
	helper *helperPlatform
	// views adds up how often entries and jobs were opened (view_counts.go).
	views *viewCounts
	// platformFeats keeps the platform's settings of 进阶功能 (features_platform.go).
	platformFeats *platformFeatureCache

	// JobLease and JobRenewEvery override how long a claimed job is held and
	// how often a running one renews; zero means the defaults. Tests shorten them.
	JobLease, JobRenewEvery time.Duration
}

// forCustomer applies platform-wide limits to a store as customers use it.
func (a *App) forCustomer(b *Branch) *Branch {
	if a.mapsOff() {
		b.ZoneMode = "list"
	}
	return b
}

// New makes the App; the stored data is sealed with a master key made from
// the secret until UseDataKey sets DATA_KEY.
func New(pool *pgxpool.Pool, secret string) *App {
	a := &App{DB: pool, Secret: []byte(secret), SMS: LogSMS{}, mu: &sync.RWMutex{}, fixed: &sysFixCache{}, sales: newSales(), soon: newSoon(), monthly: newMonthSales(), users: &userCache{}, helper: &helperPlatform{}, views: &viewCounts{}, platformFeats: &platformFeatureCache{}, telegram: &telegramHold{},
		relayRT: newRelayRuntime(), media: media.Local{}}
	a.UseDataKey("", "")
	a.KeepPlaza(false)
	return a
}

// Error is a business error with a stable code that the HTTP layer maps 1:1.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func Err(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

func ErrD(status int, code, msg string, details any) *Error {
	return &Error{Status: status, Code: code, Message: msg, Details: details}
}

var (
	ErrNotFound     = Err(http.StatusNotFound, "NOT_FOUND", "resource not found")
	ErrInvalidState = func(msg string) *Error { return Err(http.StatusConflict, "INVALID_STATE", msg) }
	ErrValidation   = func(msg string) *Error { return Err(http.StatusUnprocessableEntity, "VALIDATION", msg) }
	ErrVersion      = Err(http.StatusConflict, "VERSION_CONFLICT", "the order changed, reload and retry")
)

// Querier is satisfied by both the pool and a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// inTx runs fn in a transaction and commits when fn returns nil.
// inTx runs fn in a transaction. One that PostgreSQL cancelled as a
// deadlock or a serialization failure is run once more from the start: its
// work was all rolled back, and the other side has finished by then
// (docs/BALANCE_REVIEW.md M4).
func (a *App) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	err := a.inTxOnce(ctx, fn)
	if retryableTx(err) && ctx.Err() == nil {
		err = a.inTxOnce(ctx, fn)
	}
	return err
}

// retryableTx says whether err is a deadlock or a serialization failure.
func retryableTx(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40P01" || pg.Code == "40001")
}

func (a *App) inTxOnce(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	hooks := &txHooks{}
	txAfter.Store(tx, hooks)
	defer txAfter.Delete(tx)
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	hooks.mu.Lock()
	fs := hooks.fs
	hooks.mu.Unlock()
	for _, f := range fs {
		f()
	}
	return nil
}

// txHooks are what to do once a transaction of inTx has committed.
type txHooks struct {
	mu sync.Mutex
	fs []func()
}

var txAfter sync.Map // pgx.Tx → *txHooks

// afterCommit runs f once q's transaction has committed, never when it is
// rolled back; outside a transaction of inTx, now. A cache is cleared so:
// cleared before the commit, a reader could fill it again from the rows as
// they were (review 5b80f72 B25-13).
func afterCommit(q Querier, f func()) {
	if tx, ok := q.(pgx.Tx); ok {
		if v, ok := txAfter.Load(tx); ok {
			h := v.(*txHooks)
			h.mu.Lock()
			h.fs = append(h.fs, f)
			h.mu.Unlock()
			return
		}
	}
	f()
}

// Actor identifies who performed a command, for the audit log.
type Actor struct {
	Type string // customer, staff, rider, system
	ID   int64
	// Via is where a kitchen action was tapped: "work" is the person's own
	// workbench, "board" the shared kitchen screen, "" unknown. Only what is
	// done on the workbench is certain to be this person's own work.
	Via string
	// ApprovedBy is the manager who approved this one action for someone whose
	// role may not do it (docs/STAFF_ACCESS_DESIGN.md §7).
	ApprovedBy int64
}

func audit(ctx context.Context, tx pgx.Tx, branchID, orderID int64, actor Actor, action string, detail any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	b, _ := json.Marshal(detail)
	var actorID *int64
	if actor.ID != 0 {
		actorID = &actor.ID
	}
	// Staff actions keep the role the person had then (docs/STAFF_ACCESS_DESIGN.md §5.3).
	_, err := tx.Exec(ctx, `INSERT INTO audit_logs (branch_id, order_id, actor_type, actor_id, action, detail, actor_role, approved_by)
		VALUES ($1,NULLIF($2::bigint, 0),$3,$4,$5,$6,
			(SELECT role FROM user_branch_roles WHERE $3 = 'staff' AND user_id = $4 AND branch_id = $1), NULLIF($7::bigint, 0))`,
		branchID, orderID, actor.Type, actorID, action, b, actor.ApprovedBy)
	return err
}

// Event is the NOTIFY payload. It carries identifiers only; screens re-read
// the snapshot they are allowed to see.
type Event struct {
	BranchID int64   `json:"b"`
	OrderID  int64   `json:"o,omitempty"`
	RiderIDs []int64 `json:"r,omitempty"`
	// CustomerID is for what a customer hears about wherever they are on the
	// site: a message or a call from the rider.
	CustomerID int64 `json:"c,omitempty"`
	// Conv names what the customer's hint is about, as their inbox does
	// ("deal:12", "rider:<order's number>", "notices"): the inbox then reads
	// that row alone, and pages of other conversations read nothing
	// (docs/IM_PERF_DESIGN.md LT9). Empty: anything may have changed.
	// With BranchID it is one of the store's conversations and nothing else
	// ("store:<customer>", "support", "hiring:<application>", "house:<talk>",
	// LT8): who may not see it, and the store's other pages, read nothing.
	Conv string `json:"k,omitempty"`
	// RiderTalk is the store whose customer and rider wrote to each other
	// about OrderID: its read-only page of these conversations hears of it,
	// its other pages do not (docs/MERCHANT_PERF_DESIGN.md SD12).
	RiderTalk int64 `json:"rt,omitempty"`
	// GroupID is for the pages of one customer group, GroupBranch for the
	// store's group desk (docs/CUSTOMER_GROUP_DESIGN.md §17.1).
	GroupID     int64 `json:"g,omitempty"`
	GroupBranch int64 `json:"gb,omitempty"`
	// GroupFor: the group's hint is for these members' pages only (the
	// store read their messages, docs/READ_RECEIPT_DESIGN.md §7)
	GroupFor []int64 `json:"gf,omitempty"`
	// Platform is for the administrators' support desk.
	Platform bool `json:"p,omitempty"`
	// Typing is a "正在输入…" hint (typing.go): the pages that hear it
	// show it and fetch nothing.
	Typing *Typing `json:"t,omitempty"`
	// Chat: a conversation has new messages or was read, with this system
	// as the chat engine (chat_engine.go); the pages fetch what is new.
	Chat *ChatHint `json:"m,omitempty"`
	// Brand is the brand of the store's conversation a Typing or Chat hint
	// is about (0: not known, or not a customer's chat): the store's staff
	// who work on some brands only hear those of theirs (review 2e50bcc M05).
	Brand int64 `json:"bd,omitempty"`
	// Reauth: what these people may do at the store changed (their role,
	// brands, the store's permissions of roles; ReauthAll: everyone's): their
	// back office's open streams there end, and are opened again with what
	// they may hear now (codex review 08d6ec0 M07).
	Reauth    []int64 `json:"ra,omitempty"`
	ReauthAll bool    `json:"raa,omitempty"`
	// SignedOut: these people's sign-ins ended (they signed out, were
	// stopped, changed the password): nobody answers them from memory
	// (user_cache.go).
	SignedOut []int64 `json:"so,omitempty"`
	// Forget: the platform changed something: pages kept in memory for a
	// while are worked out anew (internal/httpapi/kept.go).
	Forget bool `json:"fg,omitempty"`
	// ForgetOf: the same of these people's and stores' pages only.
	ForgetOf []string `json:"fo,omitempty"`
}

// storeChatEvent is the hint that one of the store's conversations with its
// customers changed, or the assistant's inquiry in it (LT8).
func storeChatEvent(branchID, customerID int64) Event {
	return Event{BranchID: branchID, Conv: "store:" + idStr(customerID)}
}

// supportEvent is the same of the store's messages with the platform.
func supportEvent(branchID int64) Event { return Event{BranchID: branchID, Conv: "support"} }

// HintArea says what part of a store's work a Typing or Chat hint for the
// store is about, so that only those allowed to see it hear it (review
// 2e50bcc M05): "chat" a customer's conversation with the store, "support"
// the store's with the platform, "job" an application to one of its jobs;
// "" anything else.
func (ev Event) HintArea() string {
	if ev.Typing != nil {
		switch ev.Typing.Kind {
		case InboxStore:
			return "chat"
		case InboxSupport:
			return "support"
		case InboxJob:
			return "job"
		}
		return ""
	}
	if ev.Chat != nil {
		switch kind, _ := imParty(ev.Chat.To); kind {
		case "store":
			return "chat"
		case "desk":
			return "support"
		}
	}
	return ""
}

func notify(ctx context.Context, q Querier, ev Event) error {
	b, _ := json.Marshal(ev)
	_, err := q.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, string(b))
	return err
}

// TellForget tells every process to forget the pages it keeps in memory. One
// that does not hear it shows them for a few minutes more, with their time.
// With of, only the pages of these.
func (a *App) TellForget(ctx context.Context, of ...string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := notify(ctx, a.DB, Event{Forget: len(of) == 0, ForgetOf: of}); err != nil {
		log.Printf("forget kept pages: %v", err)
	}
}

// ---- idempotency ----

// idemBegin claims (scope,key). When the key was already used with the same
// request it unmarshals the stored response into out and returns replayed=true.
// A concurrent holder of the same key blocks this insert until it commits.
func idemBegin(ctx context.Context, tx pgx.Tx, scope, key string, reqHash []byte, out any) (bool, error) {
	// An approval that was spent on this request before only finds what the
	// request did then; it does not pay for doing it again.
	spent := Err(http.StatusForbidden, "APPROVAL_INVALID", "the approval was used or has expired; ask again")
	if key == "" {
		if approvalReplayOnly(ctx) {
			return false, spent
		}
		return false, nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO idempotency_records (scope, key, request_hash)
		VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, scope, key, reqHash)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		if approvalReplayOnly(ctx) {
			return false, spent
		}
		return false, nil
	}
	var storedHash []byte
	var resp []byte
	if err := tx.QueryRow(ctx, `SELECT request_hash, response FROM idempotency_records
		WHERE scope=$1 AND key=$2`, scope, key).Scan(&storedHash, &resp); err != nil {
		return false, err
	}
	if !hmac.Equal(storedHash, reqHash) {
		return false, Err(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "idempotency key reused with a different request")
	}
	if resp == nil {
		return false, Err(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "original request has no stored result")
	}
	return true, json.Unmarshal(resp, out)
}

func idemSave(ctx context.Context, tx pgx.Tx, scope, key string, resp any) error {
	if key == "" {
		return nil
	}
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE idempotency_records SET response=$3 WHERE scope=$1 AND key=$2`, scope, key, b)
	return err
}

// idemOnce runs do once for a button's Idempotency-Key: asked again with the
// same key and the same request — the answer was lost, the button pressed
// again — do is not run again, and the caller answers with what is there
// now, as the first time did. For what changes a state once (a request
// approved, a letter confirmed, reviewed or taken back): done again without
// the key it is refused as done already, which a person waiting for a lost
// answer cannot tell from a failure (review 5b80f72 F09b-18).
func idemOnce(ctx context.Context, tx pgx.Tx, scope, key string, req any, do func() error) error {
	var done bool
	if replayed, err := idemBegin(ctx, tx, scope, key, hashJSON(req), &done); err != nil || replayed {
		return err
	}
	if err := do(); err != nil {
		return err
	}
	return idemSave(ctx, tx, scope, key, true)
}

func hashJSON(v any) []byte {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return h[:]
}

// ---- tokens ----

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func newToken() (token string, hash []byte) {
	token = base64.RawURLEncoding.EncodeToString(randomBytes(32))
	return token, hashToken(token)
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// orderToken derives the customer's order access token from a per-order nonce
// and the server secret, so it can be re-issued on an idempotent replay while
// the database only stores its hash.
func (a *App) orderToken(nonce []byte) string {
	return a.derive("order-access:", nonce)
}

// derive computes a purpose-bound token from a stored nonce and the server secret.
func (a *App) derive(purpose string, nonce []byte) string {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte(purpose))
	m.Write(nonce)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	var ae *Error
	if errors.As(err, &ae) {
		return err
	}
	return fmt.Errorf("%s: %w", op, err)
}
