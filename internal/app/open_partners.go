package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 外卖平台接入方 (docs/OPEN_API_DESIGN.md §5.3, §5.4): a delivery platform or
// an aggregator that pushes orders into the stores that agreed to it. The
// platform's administrators make one on 开放平台 → 接入方 and hand over its
// client id and secret; it trades them for a token of an hour (OAuth 2
// client credentials, Q6). A store's owner makes a binding code for a
// brand's shop on a platform; the partner sends it back with the
// platform's number of the shop, and from then on its orders for that
// number come into that store (Q7).

const (
	// PartnerTokenLife is how long a token works (§5.3).
	PartnerTokenLife = time.Hour
	// PartnerSecretGrace is how long the secret before 换一把新的 still works.
	PartnerSecretGrace = 24 * time.Hour
	// BindingCodeLife is how long a binding code works; it works once.
	BindingCodeLife = 30 * time.Minute

	partnerTokenPrefix  = "hp_tok_"
	partnerSecretPrefix = "hp_sec_"
	partnerClientPrefix = "hp_cli_"
	// bindingAlphabet leaves out what reads like something else (0 O 1 I)
	bindingAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
)

// Partner errors (§5.5).
var (
	ErrPartnerInvalid = Err(http.StatusUnauthorized, "TOKEN_INVALID", "the token is not one of ours or has expired; get a new one at /platform/v1/oauth/token")
	// errPartnerTokenOld is a token of ours whose hour is over: the same
	// answer, but not a guess (review a8647ba A-3)
	errPartnerTokenOld = Err(http.StatusUnauthorized, "TOKEN_INVALID", "the token has expired; get a new one at /platform/v1/oauth/token")
	ErrPartnerClient   = Err(http.StatusUnauthorized, "CLIENT_INVALID", "the client id or secret is wrong")
	ErrPartnerPaused   = Err(http.StatusForbidden, "PARTNER_PAUSED", "the platform paused this partner; ask the platform's administrators")
	ErrPartnerDisabled = Err(http.StatusUnauthorized, "PARTNER_DISABLED", "this partner was turned off")
	ErrPartnerMode     = Err(http.StatusUnauthorized, "PARTNER_WRONG_SITE", "test credentials work only on the sandbox, live ones only on the site")
	ErrStoreNotBound   = Err(http.StatusForbidden, "STORE_NOT_BOUND", "no store is connected to this shop number for you; the store makes a binding code first")
	errBindingCode     = Err(http.StatusNotFound, "BINDING_CODE_INVALID", "the binding code is wrong, used or past its 30 minutes; ask the store for a new one")
)

// randBase62 is n random letters and digits.
func randBase62(n int) string {
	out := make([]byte, n)
	for i := range out {
		x := randomBytes(1)[0]
		for x >= 62*4 {
			x = randomBytes(1)[0]
		}
		out[i] = base62[x%62]
	}
	return string(out)
}

func (a *App) partnerHash(kind, s string) []byte {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("open-partner-" + kind + ":"))
	m.Write([]byte(s))
	return m.Sum(nil)
}

// cleanIPs checks a list of addresses and ranges (CIDR) and puts them in order.
func cleanIPs(list []string, field string) ([]string, error) {
	ips := []string{}
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			ips = append(ips, p.Masked().String())
		} else if ad, err := netip.ParseAddr(s); err == nil {
			ips = append(ips, ad.Unmap().String())
		} else {
			return nil, OpenFieldError(field, "not an address or a range: "+s)
		}
	}
	if len(ips) > 20 {
		return nil, OpenFieldError(field, "at most 20 addresses")
	}
	slices.Sort(ips)
	return slices.Compact(ips), nil
}

// ipAllowed says whether ip is in the list; an empty list allows any.
func ipAllowed(list []string, ip string) bool {
	if len(list) == 0 {
		return true
	}
	ad, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	ad = ad.Unmap()
	for _, s := range list {
		if p, err := netip.ParsePrefix(s); err == nil {
			if p.Contains(ad) {
				return true
			}
		} else if a2, err := netip.ParseAddr(s); err == nil && a2 == ad {
			return true
		}
	}
	return false
}

// OpenPartner is a partner as the platform's page shows it; never its secret.
type OpenPartner struct {
	ID            int64             `json:"id"`
	Name          string            `json:"name"`
	Contact       string            `json:"contact"`
	PlatformIDs   []int64           `json:"platform_ids"`
	Platforms     []PartnerPlatform `json:"platforms"`
	Mode          string            `json:"mode"`
	ClientID      string            `json:"client_id"`
	SecretHint    string            `json:"secret_hint"`
	OldSecretHint string            `json:"old_secret_hint,omitempty"`
	OldUntil      *time.Time        `json:"old_until,omitempty"`
	AcceptMode    string            `json:"accept_mode"`
	AllowedIPs    []string          `json:"allowed_ips"`
	CallbackURL   string            `json:"callback_url"`
	// CallbackHint is the end of what signs the callbacks; CallbackSecret
	// is the whole of it, only in the answer that made it (shown once).
	CallbackHint     string     `json:"callback_hint"`
	OldCallbackUntil *time.Time `json:"old_callback_until,omitempty"`
	CallbackSecret   string     `json:"callback_secret,omitempty"`
	Status           string     `json:"status"`
	StatusReason     string     `json:"status_reason"`
	StatusAt         *time.Time `json:"status_at"`
	CreatedAt        time.Time  `json:"created_at"`
	LastUsedAt       *time.Time `json:"last_used_at"`
	LastUsedIP       string     `json:"last_used_ip"`
	// Shops is how many shops are connected through it now.
	Shops int `json:"shops"`
}

// PartnerPlatform is a delivery platform a partner pushes for.
type PartnerPlatform struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
}

// AllowsIP says whether the partner may call from this address.
func (p *OpenPartner) AllowsIP(ip string) bool { return ipAllowed(p.AllowedIPs, ip) }

// HasPlatform says whether the partner pushes for the platform.
func (p *OpenPartner) HasPlatform(id int64) bool { return slices.Contains(p.PlatformIDs, id) }

const partnerCols = `p.id, p.name, p.contact, p.platform_ids, p.mode, p.client_id, p.secret_last4, p.old_secret_last4,
	p.old_until, p.accept_mode, p.allowed_ips, p.callback_url, p.status, p.status_reason, p.status_at, p.created_at,
	p.last_used_at, p.last_used_ip, p.callback_last4, p.old_callback_until,
	(SELECT count(*) FROM branch_platforms bp WHERE bp.partner_id = p.id),
	COALESCE((SELECT jsonb_agg(jsonb_build_object('id', d.id, 'name', d.name, 'prefix', d.prefix) ORDER BY d.sort, d.id)
		FROM delivery_platforms d WHERE d.id = ANY(p.platform_ids)), '[]')`

func scanPartner(row pgx.Row, extra ...any) (*OpenPartner, error) {
	var p OpenPartner
	var last4, oldLast4, cbLast4 string
	var plats []PartnerPlatform
	if err := row.Scan(append([]any{&p.ID, &p.Name, &p.Contact, &p.PlatformIDs, &p.Mode, &p.ClientID, &last4, &oldLast4, &p.OldUntil,
		&p.AcceptMode, &p.AllowedIPs, &p.CallbackURL, &p.Status, &p.StatusReason, &p.StatusAt, &p.CreatedAt, &p.LastUsedAt,
		&p.LastUsedIP, &cbLast4, &p.OldCallbackUntil, &p.Shops, &plats}, extra...)...); err != nil {
		return nil, err
	}
	if cbLast4 != "" {
		p.CallbackHint = "whsec_…" + cbLast4
	}
	if p.OldCallbackUntil != nil && !p.OldCallbackUntil.After(time.Now()) {
		p.OldCallbackUntil = nil
	}
	p.SecretHint = partnerSecretPrefix + "…" + last4
	if oldLast4 != "" && p.OldUntil != nil && p.OldUntil.After(time.Now()) {
		p.OldSecretHint = partnerSecretPrefix + "…" + oldLast4
	} else {
		p.OldUntil = nil
	}
	if p.AllowedIPs == nil {
		p.AllowedIPs = []string{}
	}
	p.Platforms = plats
	if p.Platforms == nil {
		p.Platforms = []PartnerPlatform{}
	}
	return &p, nil
}

func (a *App) partnerByID(ctx context.Context, q Querier, id int64) (*OpenPartner, error) {
	p, err := scanPartner(q.QueryRow(ctx, `SELECT `+partnerCols+` FROM open_partners p WHERE p.id=$1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// AdminOpenPartners lists the partners, the newest first.
func (a *App) AdminOpenPartners(ctx context.Context) ([]*OpenPartner, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+partnerCols+` FROM open_partners p ORDER BY p.status = 'disabled', p.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OpenPartner{}
	for rows.Next() {
		p, err := scanPartner(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AdminOpenPartner is one partner.
func (a *App) AdminOpenPartner(ctx context.Context, id int64) (*OpenPartner, error) {
	return a.partnerByID(ctx, a.DB, id)
}

// OpenPartnerInput is what the platform's page sets of a partner.
type OpenPartnerInput struct {
	Name        string   `json:"name"`
	Contact     string   `json:"contact"`
	PlatformIDs []int64  `json:"platform_ids"`
	AcceptMode  string   `json:"accept_mode"`
	AllowedIPs  []string `json:"allowed_ips"`
	CallbackURL string   `json:"callback_url"`
}

func (a *App) checkPartnerInput(ctx context.Context, in *OpenPartnerInput) error {
	in.Name, in.Contact, in.CallbackURL = strings.TrimSpace(in.Name), strings.TrimSpace(in.Contact), strings.TrimSpace(in.CallbackURL)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 60 {
		return OpenFieldError("name", "the name is 1 to 60 characters")
	}
	if utf8.RuneCountInString(in.Contact) > 200 {
		return OpenFieldError("contact", "at most 200 characters")
	}
	slices.Sort(in.PlatformIDs)
	in.PlatformIDs = slices.Compact(in.PlatformIDs)
	if len(in.PlatformIDs) == 0 || len(in.PlatformIDs) > 20 {
		return OpenFieldError("platform_ids", "pick the delivery platforms it pushes orders for")
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM delivery_platforms WHERE id = ANY($1)`, in.PlatformIDs).Scan(&n); err != nil {
		return err
	}
	if n != len(in.PlatformIDs) {
		return OpenFieldError("platform_ids", "no such delivery platform")
	}
	if in.AcceptMode == "" {
		in.AcceptMode = "auto"
	}
	if in.AcceptMode != "auto" && in.AcceptMode != "store" {
		return OpenFieldError("accept_mode", "auto or store")
	}
	ips, err := cleanIPs(in.AllowedIPs, "allowed_ips")
	if err != nil {
		return err
	}
	in.AllowedIPs = ips
	if in.CallbackURL != "" {
		u, err := a.checkWebhookURL(in.CallbackURL)
		if err != nil {
			return OpenFieldError("callback_url", "an https:// address on the internet (not this network) of at most 500 characters, with no user name or password")
		}
		in.CallbackURL = u
	}
	return nil
}

// AdminCreatePartner makes a partner; its secret is returned this once.
func (a *App) AdminCreatePartner(ctx context.Context, actor AdminActor, in OpenPartnerInput) (*OpenPartner, string, error) {
	if err := a.checkPartnerInput(ctx, &in); err != nil {
		return nil, "", err
	}
	secret := partnerSecretPrefix + randBase62(40)
	client := partnerClientPrefix + randBase62(20)
	cb := newWebhookSecret()
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO open_partners (name, contact, platform_ids, mode, client_id, secret_hash,
			secret_last4, accept_mode, allowed_ips, callback_url, created_by, callback_last4) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			RETURNING id`,
			in.Name, in.Contact, in.PlatformIDs, a.OpenKeyMode(), client, a.partnerHash("secret", secret), secret[len(secret)-4:],
			in.AcceptMode, in.AllowedIPs, in.CallbackURL, actor.ID, cb[len(cb)-4:]).Scan(&id); err != nil {
			return err
		}
		sealed, err := a.sealString(ctx, "settings", callbackWhat(id, false), cb)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE open_partners SET callback_secret=$2 WHERE id=$1`, id, sealed); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "open_partner.created", "open_partner", id,
			map[string]any{"name": in.Name, "platform_ids": in.PlatformIDs, "accept_mode": in.AcceptMode})
	})
	if err != nil {
		return nil, "", err
	}
	p, err := a.partnerByID(ctx, a.DB, id)
	if p != nil {
		p.CallbackSecret = cb
	}
	return p, secret, err
}

// AdminUpdatePartner changes a partner's name, platforms, how its orders
// are taken, its addresses and its callback address.
func (a *App) AdminUpdatePartner(ctx context.Context, actor AdminActor, id int64, in OpenPartnerInput) (*OpenPartner, error) {
	if err := a.checkPartnerInput(ctx, &in); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE open_partners SET name=$2, contact=$3, platform_ids=$4, accept_mode=$5, allowed_ips=$6,
			callback_url=$7, updated_at=now() WHERE id=$1 AND status <> 'disabled'`,
			id, in.Name, in.Contact, in.PlatformIDs, in.AcceptMode, in.AllowedIPs, in.CallbackURL)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// a platform taken off: its shops are no longer connected through it
		if _, err := tx.Exec(ctx, `UPDATE branch_platforms SET partner_id=NULL, bound_at=NULL
			WHERE partner_id=$1 AND NOT platform_id = ANY($2)`, id, in.PlatformIDs); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "open_partner.updated", "open_partner", id,
			map[string]any{"name": in.Name, "platform_ids": in.PlatformIDs, "accept_mode": in.AcceptMode, "allowed_ips": in.AllowedIPs,
				"callback_url": in.CallbackURL})
	})
	if err != nil {
		return nil, err
	}
	return a.partnerByID(ctx, a.DB, id)
}

// AdminRenewPartnerSecret makes a new secret; the old one works 24 hours more.
func (a *App) AdminRenewPartnerSecret(ctx context.Context, actor AdminActor, id int64) (*OpenPartner, string, error) {
	secret := partnerSecretPrefix + randBase62(40)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE open_partners SET old_secret_hash=secret_hash, old_secret_last4=secret_last4,
			old_until=now() + make_interval(secs => $4), secret_hash=$2, secret_last4=$3, updated_at=now()
			WHERE id=$1 AND status <> 'disabled'`, id, a.partnerHash("secret", secret), secret[len(secret)-4:],
			PartnerSecretGrace.Seconds())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "open_partner.secret_renewed", "open_partner", id, nil)
	})
	if err != nil {
		return nil, "", err
	}
	p, err := a.partnerByID(ctx, a.DB, id)
	return p, secret, err
}

// AdminPartnerAction pauses, resumes or turns off a partner, with a reason.
// Turned off is for good: its tokens go and its shops are disconnected.
func (a *App) AdminPartnerAction(ctx context.Context, actor AdminActor, id int64, action, reason string) (*OpenPartner, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 2 || n > 200 {
		return nil, OpenFieldError("reason", "say why, in 2 to 200 characters")
	}
	status := map[string]string{"pause": "paused", "resume": "active", "disable": "disabled"}[action]
	if status == "" {
		return nil, ErrNotFound
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE open_partners SET status=$2, status_reason=$3, status_at=now(), status_by=$4,
			updated_at=now() WHERE id=$1 AND status <> 'disabled'`, id, status, reason, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if status == "disabled" {
			for _, q := range []string{`DELETE FROM open_partner_tokens WHERE partner_id=$1`,
				`UPDATE branch_platforms SET partner_id=NULL, bound_at=NULL WHERE partner_id=$1`} {
				if _, err := tx.Exec(ctx, q, id); err != nil {
					return err
				}
			}
		}
		return adminAudit(ctx, tx, actor, "open_partner."+action, "open_partner", id, map[string]any{"reason": reason})
	})
	if err != nil {
		return nil, err
	}
	return a.partnerByID(ctx, a.DB, id)
}

// ---- signing in ----

// PartnerToken is what /platform/v1/oauth/token answers.
type PartnerToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

func partnerState(p *OpenPartner) error {
	switch p.Status {
	case "paused":
		return ErrPartnerPaused
	case "disabled":
		return ErrPartnerDisabled
	}
	return nil
}

// PartnerSignIn trades a partner's client id and secret for a token of an hour.
func (a *App) PartnerSignIn(ctx context.Context, clientID, secret, ip string) (*PartnerToken, *OpenPartner, error) {
	if !strings.HasPrefix(clientID, partnerClientPrefix) || !strings.HasPrefix(secret, partnerSecretPrefix) ||
		len(clientID) > 60 || len(secret) > 100 {
		return nil, nil, ErrPartnerClient
	}
	h := a.partnerHash("secret", secret)
	p, err := scanPartner(a.DB.QueryRow(ctx, `SELECT `+partnerCols+` FROM open_partners p WHERE p.client_id=$1
		AND (p.secret_hash=$2 OR (p.old_secret_hash=$2 AND p.old_until > now()))`, clientID, h))
	if isNoRows(err) {
		return nil, nil, ErrPartnerClient
	} else if err != nil {
		return nil, nil, err
	}
	if p.Mode != a.OpenKeyMode() {
		return nil, nil, ErrPartnerMode
	}
	if err := partnerState(p); err != nil {
		return nil, p, err
	}
	if !p.AllowsIP(ip) {
		return nil, p, ErrD(http.StatusForbidden, "IP_NOT_ALLOWED", "the partner may not call from this address", map[string]any{"ip": ip})
	}
	token := partnerTokenPrefix + randBase62(40)
	if _, err := a.DB.Exec(ctx, `INSERT INTO open_partner_tokens (hash, partner_id, expires_at, ip)
		VALUES ($1, $2, now() + make_interval(secs => $3), $4)`, a.partnerHash("token", token), p.ID, PartnerTokenLife.Seconds(), ip); err != nil {
		return nil, nil, err
	}
	return &PartnerToken{AccessToken: token, TokenType: "Bearer", ExpiresIn: int(PartnerTokenLife.Seconds())}, p, nil
}

// PartnerByToken is the partner a token was given to, while it works.
func (a *App) PartnerByToken(ctx context.Context, token string) (*OpenPartner, error) {
	if !strings.HasPrefix(token, partnerTokenPrefix) || len(token) != len(partnerTokenPrefix)+40 {
		return nil, ErrPartnerInvalid
	}
	var live bool
	p, err := scanPartner(a.DB.QueryRow(ctx, `SELECT `+partnerCols+`, t.expires_at > now() FROM open_partner_tokens t
		JOIN open_partners p ON p.id = t.partner_id WHERE t.hash=$1`, a.partnerHash("token", token)), &live)
	if isNoRows(err) {
		return nil, ErrPartnerInvalid
	} else if err != nil {
		return nil, err
	}
	if !live {
		return nil, errPartnerTokenOld
	}
	if err := partnerState(p); err != nil {
		return nil, err
	}
	return p, nil
}

// PartnerGuess says a refused platform sign-in was a guess: a token or a
// client none of ours, or a wrong secret; not a token whose hour is over, a
// partner turned off or the other site's credentials, which are a program
// to be fixed (review a8647ba A-3).
func PartnerGuess(err error) bool {
	return errors.Is(err, ErrPartnerInvalid) || errors.Is(err, ErrPartnerClient)
}

// TouchPartner notes when and from where a partner last called.
func (a *App) TouchPartner(ctx context.Context, id int64, ip string) error {
	_, err := a.DB.Exec(ctx, `UPDATE open_partners SET last_used_at=now(), last_used_ip=$2 WHERE id=$1`, id, ip)
	return err
}

// ---- connecting a store (§5.4) ----

// PlatformBinding is a brand's shop on a platform and how it is connected.
type PlatformBinding struct {
	BrandID      int64  `json:"brand_id"`
	BrandName    string `json:"brand_name"`
	PlatformID   int64  `json:"platform_id"`
	PlatformName string `json:"platform_name"`
	Enabled      bool   `json:"enabled"`
	ShopRef      string `json:"shop_ref"`
	PartnerID    *int64 `json:"partner_id"`
	PartnerName  string `json:"partner_name"`
	// AcceptMode is the partner's: auto (accepted when pushed) or store.
	AcceptMode string     `json:"accept_mode"`
	BoundAt    *time.Time `json:"bound_at"`
	// CodeUntil is when the newest code not used yet stops working.
	CodeUntil *time.Time `json:"code_until"`
	// StoreDelivery: the store takes this platform's orders that it delivers
	// itself (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.4, SetStoreDelivery).
	StoreDelivery bool `json:"store_delivery"`
}

// PlatformBindings are the store's brands' shops on the platforms: those it
// turned on, with what is connected through a partner.
func (a *App) PlatformBindings(ctx context.Context, branchID int64) ([]PlatformBinding, error) {
	rows, err := a.DB.Query(ctx, `SELECT bp.brand_id, br.name, bp.platform_id, d.name, bp.enabled, bp.shop_ref, bp.partner_id,
		COALESCE(p.name, ''), COALESCE(p.accept_mode, ''), bp.bound_at,
		(SELECT max(c.expires_at) FROM open_binding_codes c WHERE c.branch_id = bp.branch_id AND c.brand_id = bp.brand_id
			AND c.platform_id = bp.platform_id AND c.used_at IS NULL AND c.expires_at > now()), bp.store_delivery
		FROM branch_platforms bp JOIN brands br ON br.id = bp.brand_id JOIN delivery_platforms d ON d.id = bp.platform_id
		LEFT JOIN open_partners p ON p.id = bp.partner_id
		WHERE bp.branch_id = $1 AND (bp.enabled OR bp.partner_id IS NOT NULL)
		ORDER BY br.is_main DESC, br.id, d.sort, d.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlatformBinding{}
	for rows.Next() {
		var b PlatformBinding
		if err := rows.Scan(&b.BrandID, &b.BrandName, &b.PlatformID, &b.PlatformName, &b.Enabled, &b.ShopRef, &b.PartnerID,
			&b.PartnerName, &b.AcceptMode, &b.BoundAt, &b.CodeUntil, &b.StoreDelivery); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// BindingCode is a code made for a shop: shown once.
type BindingCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

func normBindingCode(s string) string {
	s = strings.ToUpper(s)
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, s)
}

// NewBindingCode makes the owner a code for a brand's shop on a platform
// (the shop must be turned on), 30 minutes, used once. Codes made before
// for the shop stop working.
func (a *App) NewBindingCode(ctx context.Context, u *User, branchID, brandID, platformID int64, password string) (*BindingCode, error) {
	if _, err := a.keyGate(ctx, u, branchID, password); err != nil {
		return nil, err
	}
	brand, err := orderBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 8)
	for i := range b {
		b[i] = bindingAlphabet[randomBytes(1)[0]%byte(len(bindingAlphabet))]
	}
	code := string(b)
	out := &BindingCode{Code: code[:4] + "-" + code[4:]}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var on bool
		err := tx.QueryRow(ctx, `SELECT enabled FROM branch_platforms WHERE brand_id=$1 AND platform_id=$2 FOR UPDATE`,
			brand.ID, platformID).Scan(&on)
		if isNoRows(err) || err == nil && !on {
			return Err(http.StatusUnprocessableEntity, "PLATFORM_OFF", "turn the platform on for this brand first (settings, delivery platforms)")
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE open_binding_codes SET expires_at=now() WHERE brand_id=$1 AND platform_id=$2
			AND used_at IS NULL AND expires_at > now()`, brand.ID, platformID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO open_binding_codes (code_hash, branch_id, brand_id, platform_id, created_by, expires_at)
			VALUES ($1,$2,$3,$4,$5, now() + make_interval(secs => $6)) RETURNING expires_at`,
			a.partnerHash("binding", code), branchID, brand.ID, platformID, u.ID, BindingCodeLife.Seconds()).Scan(&out.ExpiresAt); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "platform_binding.code",
			map[string]any{"brand_id": brand.ID, "platform_id": platformID})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UnbindShop disconnects a brand's shop on a platform from its partner: the
// owner's 断开. Its orders are refused from then on (STORE_NOT_BOUND).
func (a *App) UnbindShop(ctx context.Context, u *User, branchID, brandID, platformID int64) error {
	if u.RoleIn(branchID) != "owner" {
		return Err(http.StatusForbidden, "OWNER_ONLY", "only the owner can do this")
	}
	brand, err := orderBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var partner int64
		var ref string
		err := tx.QueryRow(ctx, `SELECT partner_id, shop_ref FROM branch_platforms WHERE brand_id=$1 AND platform_id=$2
			AND partner_id IS NOT NULL FOR UPDATE`, brand.ID, platformID).Scan(&partner, &ref)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// the platform hears it: its orders for the shop are refused from now
		if _, err := tx.Exec(ctx, `SELECT partner_tell($1, $2, $3, $4, 'store.status_changed', $2, '{"status": "disconnected"}')`,
			partner, branchID, platformID, ref); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE branch_platforms SET partner_id=NULL, bound_at=NULL WHERE brand_id=$1 AND platform_id=$2`,
			brand.ID, platformID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "platform_binding.removed",
			map[string]any{"brand_id": brand.ID, "platform_id": platformID, "partner_id": partner, "shop_ref": ref})
	})
}

// SetStoreDelivery is the owner saying the store takes, or no longer takes,
// the orders of a brand's shop on a platform that the store delivers itself
// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.4, Q2). Off: such an order is
// refused when pushed (STORE_DELIVERY_OFF); those taken already are
// delivered as they were. The partner is told the store's status changed
// and reads it again (the trigger partner_shop_terms).
func (a *App) SetStoreDelivery(ctx context.Context, u *User, branchID, brandID, platformID int64, on bool) error {
	if u.RoleIn(branchID) != "owner" {
		return Err(http.StatusForbidden, "OWNER_ONLY", "only the owner can do this")
	}
	brand, err := orderBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var was bool
		err := tx.QueryRow(ctx, `SELECT store_delivery FROM branch_platforms WHERE brand_id=$1 AND platform_id=$2
			AND (enabled OR partner_id IS NOT NULL) FOR UPDATE`, brand.ID, platformID).Scan(&was)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if was == on {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE branch_platforms SET store_delivery=$3 WHERE brand_id=$1 AND platform_id=$2`,
			brand.ID, platformID, on); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "platform_binding.store_delivery",
			map[string]any{"brand_id": brand.ID, "platform_id": platformID, "on": on})
	})
}

var shopRefRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}\-_#.:]{0,59}$`)

// PartnerShop is a shop connected through a partner, as the partner sees it.
type PartnerShop struct {
	ShopRef    string `json:"shop_ref"`
	Platform   string `json:"platform"`
	StoreName  string `json:"store_name"`
	BrandName  string `json:"brand_name"`
	Currency   string `json:"currency"`
	Timezone   string `json:"timezone"`
	AcceptMode string `json:"accept_mode"`
	// StoreDelivery: the store takes the platform's orders that it delivers
	// itself (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.4): only then may an
	// order be pushed with delivery.by store.
	StoreDelivery bool `json:"store_delivery"`

	branchID, brandID, platformID int64
	enabled                       bool
}

// Branch is the store's id, for the request log only.
func (s *PartnerShop) Branch() int64 { return s.branchID }

// BindShop connects the shop of a binding code to the platform's number of
// it (§5.4 step 3). A number of a platform is one shop here: another store
// that has it already answers SHOP_TAKEN.
func (a *App) BindShop(ctx context.Context, p *OpenPartner, code, shopRef string) (*PartnerShop, error) {
	shopRef = strings.TrimSpace(shopRef)
	if !shopRefRe.MatchString(shopRef) {
		return nil, OpenFieldError("shop_ref", "the platform's number of the shop: 1 to 60 letters, digits or - _ # . :")
	}
	code = normBindingCode(code)
	if len(code) != 8 {
		return nil, errBindingCode
	}
	var shop *PartnerShop
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var id, branchID, brandID, platformID int64
		err := tx.QueryRow(ctx, `SELECT id, branch_id, brand_id, platform_id FROM open_binding_codes
			WHERE code_hash=$1 AND used_at IS NULL AND expires_at > now() FOR UPDATE`, a.partnerHash("binding", code)).
			Scan(&id, &branchID, &brandID, &platformID)
		if isNoRows(err) {
			return errBindingCode
		} else if err != nil {
			return err
		}
		if !p.HasPlatform(platformID) {
			return Err(http.StatusForbidden, "PLATFORM_NOT_YOURS", "the code is for a platform you do not push orders for")
		}
		var other int64
		err = tx.QueryRow(ctx, `SELECT brand_id FROM branch_platforms WHERE platform_id=$1 AND shop_ref=$2
			AND partner_id IS NOT NULL AND brand_id <> $3`, platformID, shopRef, brandID).Scan(&other)
		if err == nil {
			return Err(http.StatusConflict, "SHOP_TAKEN", "another store is connected to this shop number; it disconnects first")
		} else if !isNoRows(err) {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE branch_platforms SET shop_ref=$3, partner_id=$4, bound_at=now()
			WHERE brand_id=$1 AND platform_id=$2`, brandID, platformID, shopRef, p.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errBindingCode
		}
		if _, err := tx.Exec(ctx, `UPDATE open_binding_codes SET used_at=now(), used_by=$2 WHERE id=$1`, id, p.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, partnerActor(p), "platform_binding.connected",
			map[string]any{"partner_id": p.ID, "partner": p.Name, "brand_id": brandID, "platform_id": platformID, "shop_ref": shopRef}); err != nil {
			return err
		}
		// the shop just connected, of the code's platform (another of the
		// partner's platforms may use the same number: review a8647ba E-2)
		shop, err = partnerShopIn(ctx, tx, p, platformID, shopRef)
		return err
	})
	return shop, err
}

// ShopRef is a shop a partner names: its number, and which of its
// platforms when two of them gave the same number (review a8647ba E-2).
type ShopRef struct {
	Ref      string
	Platform string
}

// partnerShopOf is the shop of a partner's number; without the platform, a
// number two of the partner's platforms use is not guessed (PLATFORM_NEEDED).
func partnerShopOf(ctx context.Context, q Querier, p *OpenPartner, ref ShopRef) (*PartnerShop, error) {
	var platformID int64
	if strings.TrimSpace(ref.Platform) != "" {
		var err error
		if platformID, err = pushPlatform(ctx, q, p, ref.Platform); err != nil {
			return nil, err
		}
	}
	return partnerShopIn(ctx, q, p, platformID, ref.Ref)
}

// PartnerUnbind is the partner taking a shop off (the store closed on the
// platform): its number is no longer connected.
func (a *App) PartnerUnbind(ctx context.Context, p *OpenPartner, ref ShopRef) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		shop, err := partnerShopOf(ctx, tx, p, ref)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE branch_platforms SET partner_id=NULL, bound_at=NULL WHERE brand_id=$1 AND platform_id=$2`,
			shop.brandID, shop.platformID); err != nil {
			return err
		}
		return audit(ctx, tx, shop.branchID, 0, partnerActor(p), "platform_binding.removed",
			map[string]any{"partner_id": p.ID, "partner": p.Name, "brand_id": shop.brandID, "platform_id": shop.platformID, "shop_ref": shop.ShopRef})
	})
}

// shopStatus is open, paused or closed (PartnerShopStatus).
func (a *App) shopStatus(ctx context.Context, shop *PartnerShop) (string, error) {
	b, err := a.BranchByID(ctx, shop.branchID)
	if err != nil {
		return "", err
	}
	switch {
	case !b.takesOrders() || !shop.enabled:
		return "paused", nil
	case !b.isOpen(time.Now()):
		return "closed", nil
	}
	return "open", nil
}

// partnerActor is a partner in the records: the system, by way of the platform.
func partnerActor(p *OpenPartner) Actor { return Actor{Type: "system", Via: "platform"} }

// partnerShopIn finds the shop a partner pushes for under a number: of one
// platform when platformID is not 0. Not connected: STORE_NOT_BOUND; the
// platform not said and two of the partner's platforms use the number:
// PLATFORM_NEEDED, not the first one's (review a8647ba E-2).
func partnerShopIn(ctx context.Context, q Querier, p *OpenPartner, platformID int64, shopRef string) (*PartnerShop, error) {
	rows, err := q.Query(ctx, `SELECT bp.shop_ref, d.name, b.name, br.name, b.currency, b.timezone, bp.branch_id, bp.brand_id, bp.platform_id,
			bp.enabled, bp.store_delivery
		FROM branch_platforms bp JOIN branches b ON b.id = bp.branch_id JOIN brands br ON br.id = bp.brand_id
		JOIN delivery_platforms d ON d.id = bp.platform_id
		WHERE bp.partner_id=$1 AND bp.shop_ref=$2 AND ($3 = 0 OR bp.platform_id = $3) AND bp.platform_id = ANY($4)
			AND b.deleted_at IS NULL
		ORDER BY bp.platform_id LIMIT 2`, p.ID, strings.TrimSpace(shopRef), platformID, p.PlatformIDs)
	if err != nil {
		return nil, err
	}
	shops, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PartnerShop, error) {
		var s PartnerShop
		err := r.Scan(&s.ShopRef, &s.Platform, &s.StoreName, &s.BrandName, &s.Currency, &s.Timezone, &s.branchID, &s.brandID,
			&s.platformID, &s.enabled, &s.StoreDelivery)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	switch len(shops) {
	case 0:
		return nil, ErrStoreNotBound
	case 2:
		return nil, ErrD(http.StatusConflict, "PLATFORM_NEEDED", "two of your platforms use this shop number: say which with ?platform=",
			map[string]any{"field": "platform"})
	}
	s := shops[0]
	s.AcceptMode = p.AcceptMode
	return &s, nil
}

// PartnerShopStatus is a connected store's state for the partner (§7.3):
// open, paused (not taking orders for a while, or the store stopped selling
// on the platform) or closed (outside its hours, or not open yet).
func (a *App) PartnerShopStatus(ctx context.Context, p *OpenPartner, ref ShopRef) (map[string]any, error) {
	shop, err := partnerShopOf(ctx, a.DB, p, ref)
	if err != nil {
		return nil, err
	}
	status, err := a.shopStatus(ctx, shop)
	if err != nil {
		return nil, err
	}
	return map[string]any{"shop_ref": shop.ShopRef, "platform": shop.Platform, "store_name": shop.StoreName,
		"brand_name": shop.BrandName, "status": status, "currency": shop.Currency, "timezone": shop.Timezone,
		"store_delivery": shop.StoreDelivery}, nil
}
