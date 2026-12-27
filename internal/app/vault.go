package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/config"
)

// The vault seals the stored sensitive data (docs/SECURITY_DESIGN.md §6.2.3,
// SEC-3, Q4, Q5). Each purpose has a data key a month (or one key, for what
// does not expire), random, kept in data_keys sealed with the master key
// DATA_KEY, which only the servers' environment has. A database, a backup or
// a slow query log alone reads none of it; a month's key destroyed after the
// month is past keeping makes that month unreadable everywhere, old backups
// included.
//
// A sealed value: 1 byte version, 4 bytes data key number, 12 bytes nonce,
// then AES-256-GCM's text and tag. What it is (table, column, row) is bound
// in, so that it cannot be moved to another row.

const vaultV1 = 1

// ErrSealedGone: the data key of a sealed value was destroyed (its month
// is past keeping); the value reads as expired.
var ErrSealedGone = errors.New("vault: the data key was destroyed")

// errSealBroken: a sealed value or a data key that never opens with the keys
// this site has (another APP_SECRET or DATA_KEY, bytes changed), unlike a
// database that did not answer, which a later try gets past
// (review 5b80f72 B12b-8).
var errSealBroken = errors.New("vault: does not open with these keys")

// sealUnreadable is whether err says a sealed value can never be opened
// here, not that reading its key failed for now.
func sealUnreadable(err error) bool {
	return errors.Is(err, ErrSealedGone) || errors.Is(err, errSealBroken)
}

// SealUnreadable is sealUnreadable for the senders outside the package: a
// secret that never opens is the address's own trouble, a database that did
// not answer is ours (review 21f1e0c B34+B35-3).
func SealUnreadable(err error) bool { return sealUnreadable(err) }

// vaultPurpose is what a purpose's keys are for: monthly, and how many days
// after its month ends a key is destroyed (0: never).
type vaultPurpose struct {
	monthly  bool
	keepDays int
}

var vaultPurposes = map[string]vaultPurpose{
	// the keys saved in the back office and the two-step secrets
	"settings": {},
	// receivers' IDs on parcels (docs/PARCEL_DESIGN.md)
	"id": {},
	// a guest's answers on a profile card (service_profiles.go): kept while
	// the card is
	"form": {},
	// what the message assistant keeps of customers: its memories of them
	// (assist_memory.go), kept while they are
	"assist": {},
	// the photos of customers' doors (addresses.go), kept while the address is
	"door": {},
	// the account a person paid their 推广金 from (tgc_wallet.go), the only
	// one it is paid back to: kept while the top-up is
	"payer": {},
	// the papers of homes sent to the platform (homes_verify.go), deleted 30
	// days after it decided
	"house_doc": {},
	// what was sent to the assistant's models and what came back
	// (assist_call_logs), and the placeholders of a batch's requests: a
	// month's key goes once that month's are all past keeping (7 days)
	"assist_log": {monthly: true, keepDays: assistLogDays},
	// the words of conversations (chat_seal.go): a month's key goes once all
	// that month's messages are past keeping (chatKeepDays after the month)
	"chat": {monthly: true, keepDays: chatKeepDays},
	// what outlives its month's key, kept for a report (keepSurvivors): sealed
	// again with this month's evidence key each time its key goes
	"evidence": {monthly: true, keepDays: chatReportKeepDays},
	// a pasted message a customer said was read wrong (address_parse_stats.go):
	// a month's key goes once that month's are all past keeping (7 days)
	"paste": {monthly: true, keepDays: pasteReportDays},
	// the platform's cases made from them, numbers made up: kept while they are
	"paste_case": {},
	// what a delivery platform pushed, as it came (platform_pushes.body,
	// docs/OPEN_API_DESIGN.md §9.3): kept 30 days, its month's key 30 days
	// after the month
	"platform_push": {monthly: true, keepDays: pushBodyDays},
}

// noMonth is the month of a purpose's one key.
var noMonth = time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)

type vault struct {
	mu            sync.Mutex
	master, old   cipher.AEAD
	dev           bool // made from APP_SECRET: no DATA_KEY set
	masterID, oID string
	// the data keys read so far, by number; nil aead: destroyed
	keys map[int32]*dataKey
	// the number of a purpose's key of a month
	current map[string]int32
}

type dataKey struct {
	purpose string
	month   time.Time
	aead    cipher.AEAD
	read    time.Time
}

// A data key read is trusted for this long: the worker may destroy it, and
// the api is then told at its next reading.
const dataKeyFresh = time.Hour

// masterOf turns DATA_KEY into the master key and its name.
func masterOf(master string) (cipher.AEAD, string) {
	m := hmac.New(sha256.New, []byte(master))
	m.Write([]byte("waimai-data-master-v1"))
	key := m.Sum(nil)
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // 32 bytes always make a key
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	id := hmac.New(sha256.New, key)
	id.Write([]byte("id"))
	return aead, hex.EncodeToString(id.Sum(nil))[:16]
}

// devDataKey is the master key where none is set: made from APP_SECRET, so a
// test or demo needs nothing more. A real site refuses to start without
// DATA_KEY (config.ProductionProblems).
func devDataKey(secret []byte) string {
	return "dev-data-key:" + string(secret)
}

func newVault(master, old string) *vault {
	v := &vault{keys: map[int32]*dataKey{}, current: map[string]int32{}}
	v.master, v.masterID = masterOf(master)
	if strings.TrimSpace(old) != "" && old != master {
		v.old, v.oID = masterOf(old)
	}
	return v
}

// UseDataKey sets the master key DATA_KEY, and the one before it while it
// is changed. Empty: one made from APP_SECRET (tests and demos).
func (a *App) UseDataKey(master, old string) {
	dev := strings.TrimSpace(master) == ""
	if dev {
		master = devDataKey(a.Secret)
	}
	a.vault = newVault(master, old)
	a.vault.dev = dev
}

func (a *App) theVault() *vault { return a.vault }

func wrapAAD(purpose string, month time.Time) []byte {
	return []byte("data_keys:" + purpose + ":" + month.Format("2006-01-02"))
}

func gcmOf(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// unwrap opens a stored data key with the master key that sealed it.
func (v *vault) unwrap(purpose string, month time.Time, wrapped []byte, masterID string) (cipher.AEAD, error) {
	m := v.master
	switch masterID {
	case v.masterID:
	case v.oID:
		if v.old == nil {
			return nil, fmt.Errorf("vault: the data key was sealed with another DATA_KEY (%w)", errSealBroken)
		}
		m = v.old
	default:
		return nil, fmt.Errorf("vault: the data key was sealed with another DATA_KEY (%w)", errSealBroken)
	}
	n := m.NonceSize()
	if len(wrapped) < n {
		return nil, fmt.Errorf("vault: stored data key too short (%w)", errSealBroken)
	}
	key, err := m.Open(nil, wrapped[:n], wrapped[n:], wrapAAD(purpose, month))
	if err != nil {
		return nil, fmt.Errorf("vault: the data key does not open: %w (%w)", err, errSealBroken)
	}
	return gcmOf(key)
}

func (v *vault) wrap(purpose string, month time.Time, key []byte) []byte {
	nonce := randomBytes(v.master.NonceSize())
	return v.master.Seal(nonce, nonce, key, wrapAAD(purpose, month))
}

// keyMonth is the month a purpose's key of now seals.
func keyMonth(purpose string, now time.Time) (time.Time, error) {
	p, ok := vaultPurposes[purpose]
	if !ok {
		return time.Time{}, fmt.Errorf("vault: no purpose %q", purpose)
	}
	if !p.monthly {
		return noMonth, nil
	}
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), nil
}

// sealKey is the data key that seals a purpose's data now: made the first
// time a month needs it.
func (a *App) sealKey(ctx context.Context, purpose string) (int32, cipher.AEAD, error) {
	month, err := keyMonth(purpose, time.Now())
	if err != nil {
		return 0, nil, err
	}
	v := a.theVault()
	name := purpose + "/" + month.Format("2006-01")
	v.mu.Lock()
	// this month's key is never destroyed: kept as long as the month lasts
	if id, ok := v.current[name]; ok {
		if k := v.keys[id]; k != nil && k.aead != nil {
			v.mu.Unlock()
			return id, k.aead, nil
		}
	}
	v.mu.Unlock()
	// made by whoever comes first; a key made at the same time by another
	// server is the one used
	_, err = a.DB.Exec(ctx, `INSERT INTO data_keys (purpose, month, wrapped, master_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (purpose, month) DO NOTHING`, purpose, month, v.wrap(purpose, month, randomBytes(32)), v.masterID)
	if err != nil {
		return 0, nil, err
	}
	id, k, err := a.loadDataKey(ctx, `purpose=$1 AND month=$2`, purpose, month)
	if err != nil {
		return 0, nil, err
	}
	if k.aead == nil {
		// destroyed: a month past keeping is never sealed again
		return 0, nil, fmt.Errorf("vault: the key of %s was destroyed", name)
	}
	v.mu.Lock()
	v.current[name] = id
	v.mu.Unlock()
	return id, k.aead, nil
}

// loadDataKey reads one data key and keeps it for a while.
func (a *App) loadDataKey(ctx context.Context, where string, args ...any) (int32, *dataKey, error) {
	var id int32
	var wrapped []byte
	var masterID string
	k := &dataKey{read: time.Now()}
	err := a.DB.QueryRow(ctx, `SELECT id, purpose, month, wrapped, master_id FROM data_keys WHERE `+where, args...).
		Scan(&id, &k.purpose, &k.month, &wrapped, &masterID)
	if err != nil {
		return 0, nil, err
	}
	v := a.theVault()
	if wrapped != nil {
		if k.aead, err = v.unwrap(k.purpose, k.month, wrapped, masterID); err != nil {
			return 0, nil, err
		}
	}
	v.mu.Lock()
	v.keys[id] = k
	v.mu.Unlock()
	return id, k, nil
}

// openKey is the data key of a number.
func (a *App) openKey(ctx context.Context, id int32) (cipher.AEAD, error) {
	v := a.theVault()
	v.mu.Lock()
	k := v.keys[id]
	v.mu.Unlock()
	// a month's key may have been destroyed by the worker since: read again
	// after a while (one key of a purpose never is)
	if k == nil || (k.aead != nil && !k.month.Equal(noMonth) && time.Since(k.read) >= dataKeyFresh) {
		var err error
		if _, k, err = a.loadDataKey(ctx, `id=$1`, id); isNoRows(err) {
			return nil, ErrSealedGone // a database put back without its keys
		} else if err != nil {
			return nil, err
		}
	}
	if k.aead == nil {
		return nil, ErrSealedGone
	}
	return k.aead, nil
}

func sealAAD(what string) []byte { return []byte("v1|" + what) }

// seal seals a value of a purpose; what names where it is kept (table,
// column and row, e.g. "chat_messages.body:123") and must be the same when it
// is opened.
func (a *App) seal(ctx context.Context, purpose, what string, plain []byte) ([]byte, error) {
	id, aead, err := a.sealKey(ctx, purpose)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 5, 5+aead.NonceSize()+len(plain)+aead.Overhead())
	out[0] = vaultV1
	binary.BigEndian.PutUint32(out[1:5], uint32(id))
	nonce := randomBytes(aead.NonceSize())
	out = append(out, nonce...)
	return aead.Seal(out, nonce, plain, sealAAD(what)), nil
}

// open opens what seal sealed, with the same what. ErrSealedGone when its key
// was destroyed.
func (a *App) open(ctx context.Context, what string, sealed []byte) ([]byte, error) {
	if len(sealed) < 5+12+16 || sealed[0] != vaultV1 {
		return nil, fmt.Errorf("vault: not a sealed value (%w)", errSealBroken)
	}
	aead, err := a.openKey(ctx, int32(binary.BigEndian.Uint32(sealed[1:5])))
	if err != nil {
		return nil, err
	}
	n := aead.NonceSize()
	plain, err := aead.Open(nil, sealed[5:5+n], sealed[5+n:], sealAAD(what))
	if err != nil {
		return nil, fmt.Errorf("vault: %s does not open: %w (%w)", what, err, errSealBroken)
	}
	return plain, nil
}

func (a *App) sealString(ctx context.Context, purpose, what, s string) ([]byte, error) {
	return a.seal(ctx, purpose, what, []byte(s))
}

func (a *App) openString(ctx context.Context, what string, sealed []byte) (string, error) {
	b, err := a.open(ctx, what, sealed)
	return string(b), err
}

// sealedKey is the number of the data key a sealed value is under; 0 when it
// is not one.
func sealedKey(sealed []byte) int32 {
	if len(sealed) < 5 || sealed[0] != vaultV1 {
		return 0
	}
	return int32(binary.BigEndian.Uint32(sealed[1:5]))
}

// ---- the master key changed; keys past keeping ----

// DataKeyCheck wraps again, with DATA_KEY, the data keys DATA_KEY_OLD wraps,
// and counts those neither opens: a wrong DATA_KEY (data sealed with it
// would not open), on which a real site does not start.
func (a *App) DataKeyCheck(ctx context.Context) (rewrapped, unknown int, err error) {
	v := a.theVault()
	rows, err := a.DB.Query(ctx, `SELECT id, purpose, month, wrapped, master_id FROM data_keys WHERE wrapped IS NOT NULL AND master_id <> $1`, v.masterID)
	if err != nil {
		return 0, 0, err
	}
	type old struct {
		id       int32
		purpose  string
		month    time.Time
		wrapped  []byte
		masterID string
	}
	olds, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (old, error) {
		var o old
		return o, r.Scan(&o.id, &o.purpose, &o.month, &o.wrapped, &o.masterID)
	})
	if err != nil {
		return 0, 0, err
	}
	for _, o := range olds {
		if v.old == nil || o.masterID != v.oID {
			unknown++
			continue
		}
		n := v.old.NonceSize()
		// a row cut short (a bad restore) is one not known, not a panic at
		// start (review 5b80f72 B12a-13)
		if len(o.wrapped) < n {
			unknown++
			continue
		}
		key, err := v.old.Open(nil, o.wrapped[:n], o.wrapped[n:], wrapAAD(o.purpose, o.month))
		if err != nil {
			unknown++
			continue
		}
		tag, err := a.DB.Exec(ctx, `UPDATE data_keys SET wrapped=$2, master_id=$3 WHERE id=$1 AND master_id=$4`,
			o.id, v.wrap(o.purpose, o.month, key), v.masterID, o.masterID)
		if err != nil {
			return rewrapped, unknown, err
		}
		rewrapped += int(tag.RowsAffected())
	}
	if rewrapped > 0 {
		log.Printf("vault: %d data keys wrapped again with the new DATA_KEY; DATA_KEY_OLD can be removed", rewrapped)
	}
	return rewrapped, unknown, nil
}

// startVault sets DATA_KEY, wraps the data keys again after it changed, and
// seals with it the keys saved in the back office before it. A real site
// does not start when DATA_KEY opens none of the data keys there are: what
// is sealed would read as nothing, and new data could not be sealed.
func (a *App) startVault(ctx context.Context, cfg config.Config) error {
	a.UseDataKey(cfg.DataKey, cfg.DataKeyOld)
	_, unknown, err := a.DataKeyCheck(ctx)
	if err != nil {
		return fmt.Errorf("vault: %w", err)
	}
	if unknown > 0 {
		msg := fmt.Sprintf("DATA_KEY does not open %d of the data keys: it is not the one the data was sealed with (put the one before in DATA_KEY_OLD while changing it, docs/DEPLOY.md §3)", unknown)
		if cfg.Production() {
			return errors.New("REFUSED: " + msg)
		}
		log.Print("WARNING: " + msg)
	}
	if n, err := a.resealSettings(ctx); err != nil {
		log.Printf("WARNING: settings: sealing the saved keys with DATA_KEY: %v", err)
	} else if n > 0 {
		log.Printf("settings: %d saved keys sealed with DATA_KEY", n)
	}
	return nil
}

// destroyDataKeys destroys the keys of months past keeping (a daily job):
// a month's data is unreadable from then on, in backups too.
func (a *App) destroyDataKeys(ctx context.Context, now time.Time) (int, error) {
	n := 0
	for purpose, p := range vaultPurposes {
		if !p.monthly || p.keepDays <= 0 {
			continue
		}
		// a month is past keeping keepDays after its last day
		rows, err := a.DB.Query(ctx, `SELECT id FROM data_keys
			WHERE purpose=$1 AND wrapped IS NOT NULL AND (month + interval '1 month' + make_interval(days => $2)) < $3`,
			purpose, p.keepDays, now)
		if err != nil {
			return n, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
		if err != nil || len(ids) == 0 {
			if err != nil {
				return n, err
			}
			continue
		}
		// what is still kept under them (a reported conversation) is sealed
		// again first, with a key that stays
		if err := a.keepSurvivors(ctx, ids); err != nil {
			return n, err
		}
		if err := a.keepFileSurvivors(ctx, ids); err != nil {
			return n, err
		}
		tag, err := a.DB.Exec(ctx, `UPDATE data_keys SET wrapped=NULL, destroyed_at=now() WHERE id = ANY($1) AND wrapped IS NOT NULL`, ids)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}
