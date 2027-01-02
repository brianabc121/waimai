package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"hash/crc32"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// A merchant's keys to the open API (docs/OPEN_API_DESIGN.md §5.2). A key
// belongs to the merchant, not to a person: the owner makes it in the back
// office and ticks the stores it reaches and what it may do there, from the
// same permissions a role has. It is shown once; only an HMAC of it is kept.
// Each key acts as an account of its own (users.kind 'api') that cannot sign
// in, so that what a key does is "接口：<name>" in every record, and every
// permission check of the back office applies to it unchanged (§4 rule 2).

const (
	// OpenKeyMax is how many working keys a merchant may have.
	OpenKeyMax = 20
	// OpenKeyGrace is how long the key before "换一把新的" still works.
	OpenKeyGrace = 24 * time.Hour
	// OpenKeyLife is how long a new key works unless the owner says otherwise.
	OpenKeyLife = 365 * 24 * time.Hour
	// EntryAPI is the "sign-in" of a key.
	EntryAPI = "api"
	// RoleAPI is the role a key has in each store it reaches: never the owner.
	RoleAPI = "api"

	openKeyBody  = 34 // random characters after the prefix
	openKeyCheck = 6  // and the check characters that end it
)

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// OpenKeyPrefix is how the keys of a mode begin: hm_live_ on the site,
// hm_test_ on the sandbox (§10).
func OpenKeyPrefix(mode string) string { return "hm_" + mode + "_" }

// newOpenKeyToken makes a key: the prefix, random characters and a check of
// them, so that a scanner can tell a key from noise without asking us.
func newOpenKeyToken(mode string) string {
	prefix := OpenKeyPrefix(mode)
	b := randomBytes(openKeyBody)
	body := make([]byte, openKeyBody)
	for i, x := range b {
		// 256 is not a multiple of 62: the first 62*4 values are even
		for x >= 62*4 {
			x = randomBytes(1)[0]
		}
		body[i] = base62[x%62]
	}
	return prefix + string(body) + openKeyChecksum(prefix+string(body))
}

func openKeyChecksum(s string) string {
	n := big.NewInt(int64(crc32.ChecksumIEEE([]byte(s))))
	out := []byte(n.Text(62))
	// big.Int's base 62 is 0-9a-zA-Z; ours puts upper case first like the body
	for i, c := range out {
		switch {
		case c >= 'a' && c <= 'z':
			out[i] = c - 'a' + 'A'
		case c >= 'A' && c <= 'Z':
			out[i] = c - 'A' + 'a'
		}
	}
	for len(out) < openKeyCheck {
		out = append([]byte{'0'}, out...)
	}
	return string(out)
}

// OpenKeyShape says whether s looks like a key of ours at all: the right
// prefix and length and a check that matches. Anything else is turned away
// without a look in the database.
func OpenKeyShape(s string) (mode string, ok bool) {
	for _, m := range []string{"live", "test"} {
		p := OpenKeyPrefix(m)
		if strings.HasPrefix(s, p) && len(s) == len(p)+openKeyBody+openKeyCheck {
			rest := s[len(p):]
			for i := 0; i < len(rest); i++ {
				if !strings.ContainsRune(base62, rune(rest[i])) {
					return "", false
				}
			}
			if openKeyChecksum(s[:len(s)-openKeyCheck]) != s[len(s)-openKeyCheck:] {
				return "", false
			}
			return m, true
		}
	}
	return "", false
}

func (a *App) openKeyHash(token string) []byte {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("open-key:"))
	m.Write([]byte(token))
	return m.Sum(nil)
}

// OpenKeyHint is how a key shows in lists: its prefix and last four.
func OpenKeyHint(mode, last4 string) string { return OpenKeyPrefix(mode) + "…" + last4 }

// OpenKey is one key as the owner and the platform see it; never the key.
type OpenKey struct {
	ID         int64  `json:"id"`
	MerchantID int64  `json:"merchant_id"`
	Name       string `json:"name"`
	Mode       string `json:"mode"`
	Hint       string `json:"hint"`
	// OldHint is the key it replaced, which works until OldUntil.
	OldHint     string     `json:"old_hint,omitempty"`
	OldUntil    *time.Time `json:"old_until,omitempty"`
	AllBranches bool       `json:"all_branches"`
	BranchIDs   []int64    `json:"branch_ids"`
	// Reach is the stores it reaches now: its own list, or for every
	// store the stores the person who set it owns, those opened later too
	// (review a8647ba A-7)
	Reach []int64  `json:"reach"`
	Perms []string `json:"perms"`
	// HQPerms is what it may do at the head office (§5.2), none for a key of
	// the stores only.
	HQPerms   []string         `json:"hq_perms"`
	Money     bool             `json:"money"`
	MoneyCaps map[string]int64 `json:"money_caps"`
	// MoneyToday is what it moved today against the caps (KF6), by currency;
	// only the keys' list fills it.
	MoneyToday map[string]int64 `json:"money_today,omitempty"`
	PII        bool             `json:"pii"`
	// ReadOnly: whatever its permissions, it only reads (GET); every write
	// is refused at the door (评估 96a6f25 第 6 批).
	ReadOnly   bool       `json:"read_only"`
	AllowedIPs []string   `json:"allowed_ips"`
	ExpiresAt  *time.Time `json:"expires_at"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	RevokeWhy  string     `json:"revoke_reason,omitempty"`
	PausedAt   *time.Time `json:"paused_at,omitempty"`
	PauseWhy   string     `json:"pause_reason,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at"`
	LastUsedIP string     `json:"last_used_ip"`
	State      string     `json:"state"`
	// ExpiresSoon: it expires within 14 days; Unused: nobody used it for
	// 90 days (§5.2). The owner is told of each once (RemindOpenKeys).
	ExpiresSoon bool `json:"expires_soon,omitempty"`
	Unused      bool `json:"unused,omitempty"`
	CanManage   bool `json:"can_manage"`
	// Stranded: it reaches no store now (the one who set it for every store
	// owns none): it calls nothing, and any owner may revoke it.
	Stranded    bool  `json:"stranded,omitempty"`
	UserID      int64 `json:"-"`
	createdByID int64
}

// Key states.
const (
	KeyActive  = "active"
	KeyExpired = "expired"
	KeyRevoked = "revoked"
	KeyPaused  = "paused"
)

func (k *OpenKey) state(now time.Time) string {
	switch {
	case k.RevokedAt != nil:
		return KeyRevoked
	case k.ExpiresAt != nil && !now.Before(*k.ExpiresAt):
		return KeyExpired
	case k.PausedAt != nil:
		return KeyPaused
	}
	return KeyActive
}

const openKeyCols = `k.id, k.merchant_id, k.name, k.mode, k.last4, k.old_last4, k.old_until, k.all_branches, k.branch_ids,
	k.perms, k.money, k.money_caps, k.pii, k.allowed_ips, k.expires_at, k.created_by,
	COALESCE((SELECT u.display_name FROM users u WHERE u.id = k.created_by), ''), k.created_at, k.updated_at,
	k.revoked_at, k.revoke_reason, k.paused_at, k.pause_reason, k.last_used_at, k.last_used_ip, k.user_id, k.hq_perms,
	CASE WHEN k.all_branches THEN open_owned_stores(k.scope_by, k.merchant_id) ELSE k.branch_ids END, k.read_only`

func scanOpenKey(row pgx.Row) (*OpenKey, error) {
	k := &OpenKey{}
	var last4, oldLast4 string
	var caps []byte
	if err := row.Scan(&k.ID, &k.MerchantID, &k.Name, &k.Mode, &last4, &oldLast4, &k.OldUntil, &k.AllBranches, &k.BranchIDs,
		&k.Perms, &k.Money, &caps, &k.PII, &k.AllowedIPs, &k.ExpiresAt, &k.createdByID, &k.CreatedBy, &k.CreatedAt,
		&k.UpdatedAt, &k.RevokedAt, &k.RevokeWhy, &k.PausedAt, &k.PauseWhy, &k.LastUsedAt, &k.LastUsedIP, &k.UserID, &k.HQPerms,
		&k.Reach, &k.ReadOnly); err != nil {
		return nil, err
	}
	k.Hint = OpenKeyHint(k.Mode, last4)
	now := time.Now()
	if k.OldUntil != nil && now.Before(*k.OldUntil) && oldLast4 != "" {
		k.OldHint = OpenKeyHint(k.Mode, oldLast4)
	} else {
		k.OldUntil = nil
	}
	k.MoneyCaps = map[string]int64{}
	_ = json.Unmarshal(caps, &k.MoneyCaps)
	if k.BranchIDs == nil {
		k.BranchIDs = []int64{}
	}
	if k.Reach == nil {
		k.Reach = []int64{}
	}
	if k.Perms == nil {
		k.Perms = []string{}
	}
	if k.AllowedIPs == nil {
		k.AllowedIPs = []string{}
	}
	k.State = k.state(now)
	k.ExpiresSoon, k.Unused = k.expiresSoon(now), k.unused(now)
	return k, nil
}

// OpenKeyInput is what the owner fills in for a key.
type OpenKeyInput struct {
	Name        string   `json:"name"`
	AllBranches bool     `json:"all_branches"`
	BranchIDs   []int64  `json:"branch_ids"`
	Perms       []string `json:"perms"`
	// HQPerms: of OpenKeyHQPerms, for the boss of a chain only.
	HQPerms   []string         `json:"hq_perms"`
	Money     bool             `json:"money"`
	MoneyCaps map[string]int64 `json:"money_caps"`
	PII       bool             `json:"pii"`
	// ReadOnly: the key only reads; it cannot have 动钱 on with it.
	ReadOnly   bool     `json:"read_only"`
	AllowedIPs []string `json:"allowed_ips"`
	// ExpiresAt nil is a year from now; NoExpiry keeps the key until it is revoked.
	ExpiresAt *time.Time `json:"expires_at"`
	NoExpiry  bool       `json:"no_expiry"`
	// Password is the owner's password again (§5.2).
	Password string `json:"password"`
}

var (
	errTwoStepFirst = Err(http.StatusForbidden, "TWO_STEP_REQUIRED", "turn on two-step sign-in before making keys")
	errKeyLimit     = Err(http.StatusConflict, "KEY_LIMIT", "a merchant may have at most 20 working keys")
	errKeyNotYours  = Err(http.StatusForbidden, "OWNER_ONLY", "only the owner of every store the key reaches can change it")
)

// ownerStores are the stores of a merchant the person owns.
func ownerStores(u *User, merchantID int64) []int64 {
	out := []int64{}
	for _, r := range u.Roles {
		if r.MerchantID == merchantID && r.Role == "owner" {
			out = append(out, r.BranchID)
		}
	}
	return out
}

// openStoreIDs are the stores of a merchant still open for business or
// getting ready (not deleted).
func openStoreIDs(ctx context.Context, q Querier, merchantID int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id`, merchantID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// canManageKey: the person owns every store the key reaches.
func canManageKey(u *User, k *OpenKey, all []int64) bool {
	// one with head office work is the chain's boss's (§5.2)
	if len(k.HQPerms) > 0 {
		if h := u.HQRoleOf(k.MerchantID); h == nil || h.Role != HQBoss {
			return false
		}
	}
	own := ownerStores(u, k.MerchantID)
	reach := k.reachOr(all)
	if len(reach) == 0 {
		return false
	}
	for _, b := range reach {
		if !slices.Contains(own, b) {
			return false
		}
	}
	return true
}

// strandedKey is a key for every store whose setter owns no store now. It
// calls nothing (KEY_REVOKED) and still takes one of the merchant's 20, so
// every owner of a store of the merchant sees it and may revoke it, nothing
// else (review 21f1e0c B34+B35-4: nobody could see it or be rid of it).
func strandedKey(u *User, k *OpenKey, all []int64) bool {
	return len(k.reachOr(all)) == 0 && len(ownerStores(u, k.MerchantID)) > 0
}

// reachOr is the stores the key reaches: for every store, the stores the
// person who set it owns (Reach, read with the key), or all when it was
// not read (review a8647ba A-7).
func (k *OpenKey) reachOr(all []int64) []int64 {
	switch {
	case !k.AllBranches:
		return k.BranchIDs
	case k.Reach != nil:
		return k.Reach
	}
	return all
}

// branchMerchant is the merchant of a store.
func branchMerchant(ctx context.Context, q Querier, branchID int64) (int64, error) {
	var m int64
	err := q.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1 AND deleted_at IS NULL`, branchID).Scan(&m)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return m, err
}

// OpenKeys lists the keys of the store's merchant that reach a store the
// person owns, newest first; revoked ones stay 30 days to explain calls
// that start failing.
func (a *App) OpenKeys(ctx context.Context, u *User, branchID int64) ([]*OpenKey, error) {
	mid, err := branchMerchant(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	all, err := openStoreIDs(ctx, a.DB, mid)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+openKeyCols+` FROM api_keys k WHERE k.merchant_id=$1
		AND (k.revoked_at IS NULL OR k.revoked_at > now() - interval '30 days') ORDER BY k.id DESC`, mid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	own := ownerStores(u, mid)
	out := []*OpenKey{}
	for rows.Next() {
		k, err := scanOpenKey(rows)
		if err != nil {
			return nil, err
		}
		switch {
		case strandedKey(u, k, all):
			k.Stranded = true
		case !slices.ContainsFunc(k.reachOr(all), func(b int64) bool { return slices.Contains(own, b) }):
			continue
		default:
			k.CanManage = canManageKey(u, k, all)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	ids := []int64{}
	for _, k := range out {
		if k.Money {
			ids = append(ids, k.ID)
		}
	}
	today, err := keyMoneyToday(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, k := range out {
		if k.Money {
			k.MoneyToday = today[k.ID]
			if k.MoneyToday == nil {
				k.MoneyToday = map[string]int64{}
			}
		}
	}
	return out, nil
}

// OpenKeyHQPerms are the head office permissions a key may have (§5.2):
// the goods and their hand-down, brands, promotions, the joint reports, the
// settings handed down, the stores' groups. Never people (hq.staff), the
// stores' roles (hq.perms), opening and closing stores (hq.open) or the
// wallets (hq.wallet, money: batch 4).
var OpenKeyHQPerms = []string{PermHQStores, PermHQItems, PermHQBrands, PermHQPromos, PermHQFinance, PermHQSettings}

// checkKeyInput tidies the owner's input; all are the merchant's stores.
func checkKeyInput(u *User, mid int64, all []int64, in *OpenKeyInput, currencies map[int64]string) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 40 {
		return ErrValidation("the name is 1 to 40 characters")
	}
	own := ownerStores(u, mid)
	reach := in.BranchIDs
	if in.AllBranches {
		reach = all
		in.BranchIDs = []int64{}
	} else {
		slices.Sort(in.BranchIDs)
		in.BranchIDs = slices.Compact(in.BranchIDs)
		if len(in.BranchIDs) == 0 {
			return ErrValidation("pick at least one store")
		}
	}
	for _, b := range reach {
		if !slices.Contains(own, b) {
			if slices.Contains(all, b) {
				return errKeyNotYours
			}
			return ErrNotFound
		}
	}
	// what the person may do in each store, and nothing a key never has
	for _, p := range in.Perms {
		if _, ok := permDef(p); !ok {
			return ErrValidation("unknown permission " + p)
		}
		for _, b := range reach {
			if !u.Can(b, p) {
				return Err(http.StatusForbidden, "FORBIDDEN", "you cannot give a key what you may not do yourself")
			}
		}
	}
	in.Perms = normalizePerms(RoleAPI, in.Perms)
	if len(in.Perms) == 0 {
		return ErrValidation("tick at least one permission")
	}
	// the head office's work: the boss's to give, and never people, the
	// stores' roles, opening and closing stores or the wallets (§5.2, §6.3)
	hq := []string{}
	for _, p := range in.HQPerms {
		if !slices.Contains(OpenKeyHQPerms, p) {
			return ErrValidation("a key cannot have the head office permission " + p)
		}
		if !slices.Contains(hq, p) {
			hq = append(hq, p)
		}
	}
	if len(hq) > 0 {
		if h := u.HQRoleOf(mid); h == nil || h.Role != HQBoss {
			return Err(http.StatusForbidden, "BOSS_ONLY", "only the boss of a chain gives a key head office work")
		}
	}
	slices.Sort(hq)
	in.HQPerms = hq
	// a key that only reads moves no money
	if in.ReadOnly && in.Money {
		return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "a read-only key cannot move money: turn one of the two off",
			map[string]any{"field": "read_only"})
	}
	caps := map[string]int64{}
	if in.Money {
		for _, b := range reach {
			cur := currencies[b]
			v, ok := in.MoneyCaps[cur]
			if !ok || v <= 0 {
				return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "set how much the key may move a day",
					map[string]any{"field": "money_caps." + cur})
			}
			caps[cur] = v
		}
	}
	in.MoneyCaps = caps
	ips, err := cleanIPs(in.AllowedIPs, "allowed_ips")
	if err != nil {
		return err
	}
	in.AllowedIPs = ips
	switch {
	case in.NoExpiry:
		in.ExpiresAt = nil
	case in.ExpiresAt == nil:
		t := time.Now().Add(OpenKeyLife)
		in.ExpiresAt = &t
	case !in.ExpiresAt.After(time.Now()):
		return ErrValidation("the end date has passed")
	case in.ExpiresAt.After(time.Now().Add(3 * OpenKeyLife)):
		return ErrValidation("a key works at most three years; make a new one then")
	}
	return nil
}

func branchCurrencies(ctx context.Context, q Querier, merchantID int64) (map[int64]string, error) {
	rows, err := q.Query(ctx, `SELECT id, currency FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var c string
		if err := rows.Scan(&id, &c); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// keyGate is what every change of keys asks first: the person owns the
// store the page is of, has two-step sign-in on and typed the password.
func (a *App) keyGate(ctx context.Context, u *User, branchID int64, password string) (int64, error) {
	if u.RoleIn(branchID) != "owner" {
		return 0, Err(http.StatusForbidden, "OWNER_ONLY", "only the owner can do this")
	}
	if !u.TwoStep {
		return 0, errTwoStepFirst
	}
	mid, err := branchMerchant(ctx, a.DB, branchID)
	if err != nil {
		return 0, err
	}
	if err := a.checkPassword(ctx, u.ID, password); err != nil {
		return 0, err
	}
	return mid, nil
}

// CreateOpenKey makes a key; the key itself is returned this once.
func (a *App) CreateOpenKey(ctx context.Context, u *User, branchID int64, in OpenKeyInput) (*OpenKey, string, error) {
	mid, err := a.keyGate(ctx, u, branchID, in.Password)
	if err != nil {
		return nil, "", err
	}
	all, err := openStoreIDs(ctx, a.DB, mid)
	if err != nil {
		return nil, "", err
	}
	curs, err := branchCurrencies(ctx, a.DB, mid)
	if err != nil {
		return nil, "", err
	}
	if err := checkKeyInput(u, mid, all, &in, curs); err != nil {
		return nil, "", err
	}
	mode := a.OpenKeyMode()
	token := newOpenKeyToken(mode)
	caps, _ := json.Marshal(in.MoneyCaps)
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time per merchant, so that two at once cannot pass 20
		if _, err := tx.Exec(ctx, `SELECT 1 FROM merchants WHERE id=$1 FOR UPDATE`, mid); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE merchant_id=$1 AND revoked_at IS NULL
			AND (expires_at IS NULL OR expires_at > now())`, mid).Scan(&n); err != nil {
			return err
		}
		if n >= OpenKeyMax {
			return errKeyLimit
		}
		// the key's own account: no password works ("!" is no bcrypt hash),
		// no role in any store's staff list
		var userID int64
		if err := tx.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name, kind)
			VALUES ($1, '!', $2, 'api') RETURNING id`, "api-"+hexRand(8),
			"接口："+in.Name).Scan(&userID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO api_keys (merchant_id, user_id, name, mode, hash, last4, all_branches, branch_ids,
			perms, money, money_caps, pii, allowed_ips, expires_at, created_by, updated_by, scope_by, hq_perms, read_only)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$15,$15,$16,$17) RETURNING id`,
			mid, userID, in.Name, mode, a.openKeyHash(token), token[len(token)-4:], in.AllBranches, in.BranchIDs, in.Perms,
			in.Money, caps, in.PII, in.AllowedIPs, in.ExpiresAt, u.ID, in.HQPerms, in.ReadOnly).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "open_key.created",
			map[string]any{"key_id": id, "name": in.Name, "perms": in.Perms, "hq_perms": in.HQPerms, "all_branches": in.AllBranches,
				"branch_ids": in.BranchIDs, "money": in.Money, "pii": in.PII, "read_only": in.ReadOnly})
	})
	if err != nil {
		return nil, "", err
	}
	k, err := a.apiKeyByID(ctx, id)
	if err != nil {
		return nil, "", err
	}
	k.CanManage = true
	return k, token, nil
}

func hexRand(n int) string {
	const hexd = "0123456789abcdef"
	b := randomBytes(n)
	out := make([]byte, 2*n)
	for i, x := range b {
		out[2*i], out[2*i+1] = hexd[x>>4], hexd[x&15]
	}
	return string(out)
}

func (a *App) apiKeyByID(ctx context.Context, id int64) (*OpenKey, error) {
	k, err := scanOpenKey(a.DB.QueryRow(ctx, `SELECT `+openKeyCols+` FROM api_keys k WHERE k.id=$1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return k, err
}

// managedKey reads a key of the store's merchant the person may change.
func (a *App) managedKey(ctx context.Context, u *User, mid, keyID int64) (*OpenKey, []int64, error) {
	return a.keyFor(ctx, u, mid, keyID, false)
}

// keyFor reads a key of the store's merchant the person may change, or, to
// revoke it, one that reaches no store now.
func (a *App) keyFor(ctx context.Context, u *User, mid, keyID int64, revoke bool) (*OpenKey, []int64, error) {
	k, err := a.apiKeyByID(ctx, keyID)
	if err != nil {
		return nil, nil, err
	}
	if k.MerchantID != mid {
		return nil, nil, ErrNotFound
	}
	all, err := openStoreIDs(ctx, a.DB, mid)
	if err != nil {
		return nil, nil, err
	}
	if !canManageKey(u, k, all) && !(revoke && strandedKey(u, k, all)) {
		return nil, nil, errKeyNotYours
	}
	if k.RevokedAt != nil {
		return nil, nil, ErrInvalidState("the key was revoked")
	}
	return k, all, nil
}

// UpdateOpenKey changes what a key reaches and may do; the key stays the same.
func (a *App) UpdateOpenKey(ctx context.Context, u *User, branchID, keyID int64, in OpenKeyInput) (*OpenKey, error) {
	mid, err := a.keyGate(ctx, u, branchID, in.Password)
	if err != nil {
		return nil, err
	}
	k, all, err := a.managedKey(ctx, u, mid, keyID)
	if err != nil {
		return nil, err
	}
	curs, err := branchCurrencies(ctx, a.DB, mid)
	if err != nil {
		return nil, err
	}
	if err := checkKeyInput(u, mid, all, &in, curs); err != nil {
		return nil, err
	}
	caps, _ := json.Marshal(in.MoneyCaps)
	now := time.Now()
	// an expired key given a new date works again: one more working key,
	// under the same 20 as a new one (review a8647ba A-6)
	waking := k.ExpiresAt != nil && !now.Before(*k.ExpiresAt) && (in.ExpiresAt == nil || in.ExpiresAt.After(now))
	var narrowed int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if waking {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM merchants WHERE id=$1 FOR UPDATE`, mid); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE merchant_id=$1 AND revoked_at IS NULL
				AND (expires_at IS NULL OR expires_at > now())`, mid).Scan(&n); err != nil {
				return err
			}
			if n >= OpenKeyMax {
				return errKeyLimit
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET name=$2, all_branches=$3, branch_ids=$4, perms=$5, money=$6, money_caps=$7,
			pii=$8, allowed_ips=$9, expires_at=$10, updated_by=$11, scope_by=$11, updated_at=now(), hq_perms=$12, read_only=$13
			WHERE id=$1`,
			k.ID, in.Name, in.AllBranches, in.BranchIDs, in.Perms, in.Money, caps, in.PII, in.AllowedIPs, in.ExpiresAt, u.ID,
			in.HQPerms, in.ReadOnly); err != nil {
			return err
		}
		// the addresses it made narrow with it: its stores, the customers'
		// contacts (review a8647ba D-2; what it may read is checked as each
		// event goes out)
		tag, err := tx.Exec(ctx, `UPDATE webhook_endpoints w SET pii = w.pii AND $2, all_branches = w.all_branches AND $3,
			branch_ids = CASE WHEN $3 THEN w.branch_ids WHEN w.all_branches THEN $4::bigint[]
				ELSE ARRAY(SELECT x FROM unnest(w.branch_ids) x WHERE x = ANY($4::bigint[]) ORDER BY x) END, updated_at = now()
			WHERE w.key_id = $1 AND w.deleted_at IS NULL AND (w.pii AND NOT $2 OR NOT $3 AND (w.all_branches
				OR EXISTS (SELECT 1 FROM unnest(w.branch_ids) x WHERE NOT x = ANY($4::bigint[]))))`, k.ID, in.PII, in.AllBranches, in.BranchIDs)
		if err != nil {
			return err
		}
		narrowed = tag.RowsAffected()
		if _, err := tx.Exec(ctx, `UPDATE users SET display_name=$2 WHERE id=$1`, k.UserID, "接口："+in.Name); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "open_key.updated",
			map[string]any{"key_id": k.ID, "name": in.Name, "perms": in.Perms, "hq_perms": in.HQPerms, "all_branches": in.AllBranches,
				"branch_ids": in.BranchIDs, "money": in.Money, "pii": in.PII, "read_only": in.ReadOnly, "webhooks_narrowed": narrowed,
				"before": map[string]any{
					"perms": k.Perms, "hq_perms": k.HQPerms, "all_branches": k.AllBranches, "branch_ids": k.BranchIDs, "money": k.Money,
					"pii": k.PII, "read_only": k.ReadOnly, "expires_at": k.ExpiresAt}})
	})
	if err != nil {
		return nil, err
	}
	out, err := a.apiKeyByID(ctx, k.ID)
	if err == nil {
		out.CanManage = true
	}
	return out, err
}

// RotateOpenKey gives the key a new value; the old one works OpenKeyGrace
// more, so that the program can be changed before it stops (§5.2). Changed
// again within that day, each value before keeps its own day: the first
// one, which the program may still use, does not stop at once (review
// a8647ba A-5). Two values before still working, a third change waits
// until the oldest one stops (KEY_ROTATING).
func (a *App) RotateOpenKey(ctx context.Context, u *User, branchID, keyID int64, password string) (*OpenKey, string, error) {
	mid, err := a.keyGate(ctx, u, branchID, password)
	if err != nil {
		return nil, "", err
	}
	k, _, err := a.managedKey(ctx, u, mid, keyID)
	if err != nil {
		return nil, "", err
	}
	token := newOpenKeyToken(k.Mode)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var olderUntil *time.Time
		if err := tx.QueryRow(ctx, `SELECT CASE WHEN older_until > now() THEN older_until END FROM api_keys WHERE id=$1 FOR UPDATE`,
			k.ID).Scan(&olderUntil); err != nil {
			return err
		}
		if olderUntil != nil {
			return ErrD(http.StatusConflict, "KEY_ROTATING", "two values before this one still work; change it again once the oldest stops, or revoke the key",
				map[string]any{"older_until": olderUntil})
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET
				older_hash = CASE WHEN old_until > now() THEN old_hash END, older_until = CASE WHEN old_until > now() THEN old_until END,
				old_hash=hash, old_last4=last4, old_until=now() + $2::interval,
			hash=$3, last4=$4, updated_by=$5, updated_at=now() WHERE id=$1`,
			k.ID, OpenKeyGrace.String(), a.openKeyHash(token), token[len(token)-4:], u.ID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "open_key.rotated", map[string]any{"key_id": k.ID})
	})
	if err != nil {
		return nil, "", err
	}
	out, err := a.apiKeyByID(ctx, k.ID)
	if err != nil {
		return nil, "", err
	}
	out.CanManage = true
	return out, token, nil
}

// RevokeOpenKey stops a key at once, the value before it too.
func (a *App) RevokeOpenKey(ctx context.Context, u *User, branchID, keyID int64, reason, password string) error {
	mid, err := a.keyGate(ctx, u, branchID, password)
	if err != nil {
		return err
	}
	k, _, err := a.keyFor(ctx, u, mid, keyID, true)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return ErrValidation("the reason is at most 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET revoked_at=now(), revoked_by=$2, revoke_reason=$3, old_until=NULL, older_until=NULL
			WHERE id=$1 AND revoked_at IS NULL`, k.ID, u.ID, reason); err != nil {
			return err
		}
		// the addresses it made go with it (§6.8)
		if _, err := tx.Exec(ctx, `UPDATE webhook_endpoints SET deleted_at=now() WHERE key_id=$1 AND deleted_at IS NULL`, k.ID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "open_key.revoked",
			map[string]any{"key_id": k.ID, "reason": reason})
	})
}

// OpenKeyMode is the mode of the keys this site makes: live, or test on the
// sandbox (docs/OPEN_API_DESIGN.md §10).
func (a *App) OpenKeyMode() string {
	if a.OpenSandbox {
		return "test"
	}
	return "live"
}

// OpenCaller is who calls the open API with a key: the key, the account it
// acts as and the stores it reaches.
type OpenCaller struct {
	Key  *OpenKey
	User *User
	// Off are the key's stores whose 商家 API is off (F35): it does not
	// reach them, and is told why where it names one
	Off []int64
	// Timezone is the merchant's first store's: its day is the key's day.
	Timezone     string
	MerchantName string
}

// ErrKeyNoStaff: a key never makes a staff account, whichever page's
// function it reaches (§6.3).
var ErrKeyNoStaff = ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "a key may not make a staff account: a person does that in the back office",
	map[string]any{"why": "never", "fields": []string{"add_staff"}})

// Open API sign-in errors (§5.5).
var (
	ErrKeyInvalid = Err(http.StatusUnauthorized, "KEY_INVALID", "the key is not one of ours")
	ErrKeyRevoked = Err(http.StatusUnauthorized, "KEY_REVOKED", "the key was revoked")
	ErrKeyExpired = Err(http.StatusUnauthorized, "KEY_EXPIRED", "the key has expired")
	ErrKeyPaused  = Err(http.StatusForbidden, "KEY_PAUSED", "the platform paused this key; the store owner has been told why")
	ErrKeyMode    = Err(http.StatusUnauthorized, "KEY_WRONG_SITE", "a test key works only on the sandbox, a live key only on the site")
	// ErrOpenAPIOff: the store named, or every store of the key, has 商家
	// API off (docs/MERCHANT_FEATURES_DESIGN.md GJ32)
	ErrOpenAPIOff = ErrD(http.StatusForbidden, "FEATURE_OFF", "the store has its merchant API off: its owner turns it on in 进阶功能 (Advanced features)",
		map[string]any{"feature": "open_api"})
)

// openAPIOnSQL says the store branch (a column) takes calls and sends events:
// 商家 API is on, or it has no 进阶功能 (it only hires or lists homes, GJ20).
func openAPIOnSQL(branch string) string {
	return `(feature_on(` + branch + `, 'open_api') OR EXISTS (SELECT 1 FROM branches ob WHERE ob.id = ` + branch + `
		AND ob.service_modes && '{hire,homes}'))`
}

// OpenAPIOn says the same of one store, now.
func (a *App) OpenAPIOn(ctx context.Context, branchID int64) (bool, error) {
	return featureLive(ctx, a.DB, branchID, "open_api")
}

// OpenCallerByKey finds the key and the stores it reaches. It does not look
// at the caller's address: the HTTP layer does (AllowsIP).
func (a *App) OpenCallerByKey(ctx context.Context, token string) (*OpenCaller, error) {
	mode, ok := OpenKeyShape(token)
	if !ok {
		return nil, ErrKeyInvalid
	}
	if mode != a.OpenKeyMode() {
		return nil, ErrKeyMode
	}
	h := a.openKeyHash(token)
	k, err := scanOpenKey(a.DB.QueryRow(ctx, `SELECT `+openKeyCols+` FROM api_keys k
		WHERE k.hash=$1 OR (k.old_hash=$1 AND (k.old_until > now() OR k.revoked_at IS NOT NULL))
			OR (k.older_hash=$1 AND (k.older_until > now() OR k.revoked_at IS NOT NULL))`, h))
	if isNoRows(err) {
		return nil, ErrKeyInvalid
	} else if err != nil {
		return nil, err
	}
	c, err := a.openCallerOf(ctx, k)
	if errors.Is(err, ErrKeyRevoked) || errors.Is(err, ErrKeyExpired) || errors.Is(err, ErrKeyPaused) || errors.Is(err, ErrOpenAPIOff) {
		var ae *Error
		errors.As(err, &ae)
		return nil, &KeyRefusal{Err: ae, KeyID: k.ID, MerchantID: k.MerchantID}
	}
	return c, err
}

// KeyRefusal is a key of ours that may not be used now: the error it is
// answered with, and which key it was, for the request log — a revoked key
// still being tried is an alert (docs/OPEN_API_DESIGN.md §9.5).
type KeyRefusal struct {
	Err               *Error
	KeyID, MerchantID int64
}

func (r *KeyRefusal) Error() string { return r.Err.Error() }
func (r *KeyRefusal) Unwrap() error { return r.Err }

// OpenCallerByKeyID is the key's caller by its number: what an address it
// made may be sent (docs/OPEN_API_DESIGN.md §6.8).
func (a *App) OpenCallerByKeyID(ctx context.Context, id int64) (*OpenCaller, error) {
	k, err := scanOpenKey(a.DB.QueryRow(ctx, `SELECT `+openKeyCols+` FROM api_keys k WHERE k.id=$1`, id))
	if isNoRows(err) {
		return nil, ErrKeyInvalid
	} else if err != nil {
		return nil, err
	}
	return a.openCallerOf(ctx, k)
}

// openCallerOf is the account a key acts as: its stores with its
// permissions, and the head office's work while the merchant is a chain.
func (a *App) openCallerOf(ctx context.Context, k *OpenKey) (*OpenCaller, error) {
	switch k.State {
	case KeyRevoked:
		return nil, ErrKeyRevoked
	case KeyExpired:
		return nil, ErrKeyExpired
	case KeyPaused:
		return nil, ErrKeyPaused
	}
	c := &OpenCaller{Key: k}
	u := &User{ID: k.UserID, DisplayName: "接口：" + k.Name, Entry: EntryAPI, Roles: []BranchRole{}}
	// the features off, whose writes the key is refused as the back office
	// is (docs/MERCHANT_FEATURES_DESIGN.md GJ8)
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, b.merchant_id, b.slug, b.currency, upper(b.country_code), b.timezone, m.name,
		b.service_modes, ARRAY(SELECT f FROM unnest($3::text[]) f WHERE NOT feature_on(b.id, f))
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND m.deleted_at IS NULL AND b.id = ANY($2)
		ORDER BY b.id`, k.MerchantID, k.Reach, switchableKeys())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r := BranchRole{Role: RoleAPI, Posts: []Post{}, Brands: []BrandRef{}, Perms: k.Perms, StockActs: []string{}}
		var tz string
		var modes, off []string
		if err := rows.Scan(&r.BranchID, &r.BranchName, &r.MerchantID, &r.Slug, &r.Currency, &r.Country, &tz, &c.MerchantName,
			&modes, &off); err != nil {
			return nil, err
		}
		r.Features = roleFeatures(modes, off, nil, nil, a.featureBars(ctx))
		if c.Timezone == "" {
			c.Timezone = tz
		}
		// 商家 API off: the key does not reach the store (GJ32)
		if r.Features != nil && slices.Contains(r.Features.Off, "open_api") {
			c.Off = append(c.Off, r.BranchID)
			continue
		}
		u.Roles = append(u.Roles, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(u.Roles) == 0 && len(c.Off) > 0 {
		return nil, ErrOpenAPIOff
	}
	if len(u.Roles) == 0 {
		// every store it reached is gone: as good as revoked
		return nil, ErrKeyRevoked
	}
	if c.Timezone == "" {
		c.Timezone = "UTC"
	}
	// the head office's work (§5.2): while the merchant is a chain, at the
	// stores the key reaches
	if len(k.HQPerms) > 0 {
		var n int
		var kept bool
		if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL),
			m.hq_kept FROM merchants m WHERE m.id=$1`, k.MerchantID).Scan(&n, &kept); err != nil {
			return nil, err
		}
		if n >= 2 || n == 1 && kept {
			h := HQRole{MerchantID: k.MerchantID, MerchantName: c.MerchantName, Role: RoleAPI, Perms: k.HQPerms,
				GroupIDs: []int64{}, Branches: []int64{}, Stores: n, Groups: []string{}, AllStores: k.AllBranches && len(u.Roles) == n}
			for _, r := range u.Roles {
				h.Branches = append(h.Branches, r.BranchID)
			}
			u.HQ = []HQRole{h}
		}
	}
	// a key is the merchant's: while that can only look for what it owes
	// the platform, so can the key (docs/PLATFORM_FEE_DESIGN.md §4.14)
	lock, err := feeLockOf(ctx, a.DB, k.MerchantID)
	if err != nil {
		return nil, err
	}
	for i := range u.Roles {
		u.Roles[i].FeeLock = lock
	}
	for i := range u.HQ {
		u.HQ[i].FeeLock = lock
	}
	c.User = u
	return c, nil
}

// AllowsIP says whether the key may be used from this address.
func (k *OpenKey) AllowsIP(ip string) bool { return ipAllowed(k.AllowedIPs, ip) }

// TouchOpenKey notes when and from where a key was last used.
func (a *App) TouchOpenKey(ctx context.Context, keyID int64, ip string) error {
	_, err := a.DB.Exec(ctx, `UPDATE api_keys SET last_used_at=now(), last_used_ip=$2 WHERE id=$1`, keyID, ip)
	return err
}

// NotePIIReads leaves the trace of a key reading customers' contact details (Q5).
func (a *App) NotePIIReads(ctx context.Context, keyID int64, kind string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO api_pii_reads (key_id, day, kind, object_id)
		SELECT $1, current_date, $2, x FROM unnest($3::bigint[]) AS x ON CONFLICT DO NOTHING`, keyID, kind, ids)
	return err
}
