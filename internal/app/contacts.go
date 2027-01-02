package app

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 联系人 (docs/CONTACTS_DESIGN.md §4): the people a customer keeps at hand
// beside their chats. Two who follow each other are on each other's list by
// themselves; anyone else is put on it by hand, from their card. It is the
// customer's own: the other is not asked and not told, and being on the list
// gives nobody the right to write (dm.go decides that). What it does decide
// is where their first message lands: a contact's among the chats, anyone
// else's under 陌生消息 (strangers.go).

const (
	// contactsMax: how many a customer puts on the list by hand (LX10)
	contactsMax = 2000
	// remarkMax: the letters of the name a customer gives a contact (LX5)
	remarkMax = 20
)

var errNotContact = Err(http.StatusConflict, "NOT_CONTACT", "put them on your contacts first")

// mutualSQL says in a query whether customers a and b follow each other. An
// account of the platform follows and is followed, and is nobody's contact.
func mutualSQL(a, b string) string {
	return `EXISTS (SELECT 1 FROM customer_follows mx JOIN customer_follows my ON my.follower_id = mx.target_id AND my.target_id = mx.follower_id
		WHERE mx.follower_id = ` + a + ` AND mx.target_id = ` + b + ` AND NOT mx.by_ops AND NOT my.by_ops)`
}

// contactSQL says in a query whether person is on owner's list: put there by
// hand, or the two follow each other and the owner did not take them off;
// never one the owner blocked (LX1, LX8, LX9).
func contactSQL(owner, person string) string {
	return `(CASE (SELECT cc.state FROM customer_contacts cc WHERE cc.owner_id = ` + owner + ` AND cc.person_id = ` + person + `)
			WHEN 'added' THEN true WHEN 'hidden' THEN false ELSE ` + mutualSQL(owner, person) + ` END
		AND NOT EXISTS (SELECT 1 FROM customer_blocks cb WHERE cb.customer_id = ` + owner + ` AND cb.blocked_id = ` + person + `))`
}

// remarkSQL is the name a customer gave a person, empty for none.
func remarkSQL(owner, person string) string {
	return `coalesce((SELECT cr.remark FROM customer_contacts cr WHERE cr.owner_id = ` + owner + ` AND cr.person_id = ` + person + `), '')`
}

// Contact is one line of a customer's contacts.
type Contact struct {
	Person PostFace `json:"person"`
	Remark string   `json:"remark,omitempty"`
	Mutual bool     `json:"mutual,omitempty"`
	Bio    string   `json:"bio,omitempty"`
	// Group: a group the two are in now (GroupKind own or fan)
	Group     string `json:"group,omitempty"`
	GroupKind string `json:"group_kind,omitempty"`
	// Can: the reader may write to them now; else Why: off (they take no
	// private messages, or none from the reader), no_group (not in a group
	// together, nor following each other)
	Can bool   `json:"can"`
	Why string `json:"why,omitempty"`
	// TalkedAt: the last message of the two, for "最近聊过"
	TalkedAt *time.Time `json:"talked_at,omitempty"`
}

// Contacts are everyone on a customer's list; the page puts them in the
// order of the reader's language.
func (a *App) Contacts(ctx context.Context, customerID int64) ([]*Contact, error) {
	rows, err := a.DB.Query(ctx, `WITH ids AS (
			SELECT k.person_id AS id FROM customer_contacts k WHERE k.owner_id = $1 AND k.state = 'added'
			UNION
			SELECT x.target_id FROM customer_follows x JOIN customer_follows y ON y.follower_id = x.target_id AND y.target_id = x.follower_id
				WHERE x.follower_id = $1 AND NOT x.by_ops AND NOT y.by_ops)
		SELECT c.id, `+remarkSQL("$1", "c.id")+`, `+mutualSQL("$1", "c.id")+`,
			EXISTS (SELECT 1 FROM customer_blocks k WHERE k.customer_id = c.id AND k.blocked_id = $1),
			CASE WHEN p.off_at IS NULL THEN p.bio ELSE '' END, coalesce(g.name, ''), coalesce(g.kind, ''),
			CASE p.dm_who WHEN 'mates' THEN true WHEN 'contacts' THEN `+contactSQL("c.id", "$1")+` ELSE false END,
			(SELECT t.last_at FROM deal_threads t WHERE t.kind = 'member' AND t.last_sender <> ''
				AND least(t.customer_id, t.seller_id) = least(c.id, $1::bigint) AND greatest(t.customer_id, t.seller_id) = greatest(c.id, $1::bigint))
		FROM ids JOIN customers c ON c.id = ids.id AND c.closed_at IS NULL AND c.ops_at IS NULL
			JOIN community_profiles p ON p.customer_id = c.id
			LEFT JOIN LATERAL (SELECT g.name, g.kind FROM chat_group_members x
				JOIN chat_group_members y ON y.group_id = x.group_id AND y.customer_id = c.id AND y.left_at IS NULL AND y.meetup_until IS NULL
				JOIN chat_groups g ON g.id = x.group_id AND g.status = 'active'
				WHERE x.customer_id = $1 AND x.left_at IS NULL AND x.meetup_until IS NULL
				ORDER BY g.kind = 'own' DESC, g.id DESC LIMIT 1) g ON true
		WHERE `+contactSQL("$1", "c.id")+` ORDER BY c.id`, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, ids := []*Contact{}, []int64{}
	for rows.Next() {
		c := &Contact{}
		var id int64
		var blockedMe, takes bool
		if err := rows.Scan(&id, &c.Remark, &c.Mutual, &blockedMe, &c.Bio, &c.Group, &c.GroupKind, &takes, &c.TalkedAt); err != nil {
			return nil, err
		}
		switch {
		case blockedMe:
			// said as one who takes no private messages: that they blocked
			// the reader is not told here (LX9)
			c.Why, c.Bio = "off", ""
		case c.TalkedAt != nil:
			c.Can = true
		case c.Group == "" && !c.Mutual:
			c.Why = "no_group"
		case !takes:
			c.Why = "off"
		default:
			c.Can = true
		}
		list, ids = append(list, c), append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		list[i].Person = faces[id]
	}
	return list, nil
}

// PersonContact is what a person's card says of them as the reader's contact.
type PersonContact struct {
	In     bool   `json:"in"`
	Mutual bool   `json:"mutual,omitempty"`
	Remark string `json:"remark,omitempty"`
}

func personContact(ctx context.Context, q Querier, me, other int64) (*PersonContact, error) {
	c := &PersonContact{}
	err := q.QueryRow(ctx, `SELECT `+contactSQL("$1::bigint", "$2::bigint")+`, `+mutualSQL("$1", "$2")+`, `+remarkSQL("$1", "$2"), me, other).
		Scan(&c.In, &c.Mutual, &c.Remark)
	return c, err
}

// sharedGroups names the groups two customers are both in now, the ones
// customers made first.
func sharedGroups(ctx context.Context, q Querier, me, other int64, most int) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT g.name FROM chat_group_members x
			JOIN chat_group_members y ON y.group_id = x.group_id AND y.customer_id = $2 AND y.left_at IS NULL
			JOIN chat_groups g ON g.id = x.group_id AND g.status = 'active'
		WHERE x.customer_id = $1 AND x.left_at IS NULL ORDER BY g.kind = 'own' DESC, g.id DESC LIMIT $3`, me, other, most)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ContactIn changes a contact; what is left out stays as it is.
type ContactIn struct {
	// On puts the person on the list, or takes them off it
	On *bool `json:"on"`
	// Remark is the name the customer gives them; '' takes it back
	Remark *string `json:"remark"`
}

// SetContact puts a person on the customer's list, takes them off it, or
// names them. Nobody is told (LX2, LX8).
func (a *App) SetContact(ctx context.Context, customerID int64, handle string, in ContactIn) (*PersonContact, error) {
	if in.Remark != nil {
		r := strings.Join(strings.Fields(*in.Remark), " ")
		if utf8.RuneCountInString(r) > remarkMax {
			return nil, ErrValidation("a name for a contact is at most 20 characters")
		}
		in.Remark = &r
	}
	var out *PersonContact
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var other int64
		err := tx.QueryRow(ctx, `SELECT p.customer_id FROM community_profiles p JOIN customers c ON c.id = p.customer_id
			WHERE p.handle=$1 AND c.closed_at IS NULL AND c.ops_at IS NULL`, handle).Scan(&other)
		if isNoRows(err) {
			return errPersonNotFound
		}
		if err != nil {
			return err
		}
		if other == customerID {
			return ErrValidation("this is you")
		}
		// one change of a customer's list at a time: the number holds
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('contacts:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		now, err := personContact(ctx, tx, customerID, other)
		if err != nil {
			return err
		}
		if in.On != nil && *in.On != now.In {
			if *in.On {
				err = a.addContact(ctx, tx, customerID, other)
			} else {
				err = dropContact(ctx, tx, customerID, other, now.Mutual)
			}
			if err != nil {
				return err
			}
			now.In = *in.On
		}
		if in.Remark != nil {
			if !now.In {
				return errNotContact
			}
			if _, err := tx.Exec(ctx, `INSERT INTO customer_contacts (owner_id, person_id, remark) VALUES ($1, $2, $3)
				ON CONFLICT (owner_id, person_id) DO UPDATE SET remark = excluded.remark, updated_at = now()`, customerID, other, *in.Remark); err != nil {
				return err
			}
		}
		if out, err = personContact(ctx, tx, customerID, other); err != nil {
			return err
		}
		// the customer's own pages, here and on their other devices, read the
		// chat of the two again: its name, and which list it is on
		return contactChanged(ctx, tx, customerID, other)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) addContact(ctx context.Context, tx pgx.Tx, me, other int64) error {
	var blocked bool
	var n int
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1)),
			(SELECT count(*) FROM customer_contacts WHERE owner_id=$1 AND state='added')`, me, other).Scan(&blocked, &n); err != nil {
		return err
	}
	if blocked { // blocked either way: as writing to them, and why is not said
		return errPersonNotFound
	}
	if n >= contactsMax {
		return Err(http.StatusConflict, "CONTACTS_FULL", "the list of contacts is full")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO customer_contacts (owner_id, person_id, state) VALUES ($1, $2, 'added')
		ON CONFLICT (owner_id, person_id) DO UPDATE SET state = 'added', updated_at = now()`, me, other); err != nil {
		return err
	}
	// what they wrote is no stranger's any more, and stays taken should they
	// leave the list again (LX24)
	_, err := tx.Exec(ctx, `UPDATE deal_threads SET other_accepted_at = coalesce(other_accepted_at, now()), other_ignored_at = NULL
		WHERE kind = 'member' AND seller_id = $1 AND customer_id = $2 AND last_sender <> ''`, me, other)
	return err
}

// dropContact takes a person off the list; the name given to them goes too.
// One the customer follows both ways stays off it.
func dropContact(ctx context.Context, tx pgx.Tx, me, other int64, mutual bool) error {
	if mutual {
		_, err := tx.Exec(ctx, `INSERT INTO customer_contacts (owner_id, person_id, state) VALUES ($1, $2, 'hidden')
			ON CONFLICT (owner_id, person_id) DO UPDATE SET state = 'hidden', remark = '', updated_at = now()`, me, other)
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM customer_contacts WHERE owner_id=$1 AND person_id=$2`, me, other)
	return err
}

// contactChanged hints the customer's own pages at the chat they have with
// the person, if there is one.
func contactChanged(ctx context.Context, tx pgx.Tx, me, other int64) error {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM deal_threads WHERE kind = 'member'
		AND least(customer_id, seller_id) = least($1::bigint, $2::bigint) AND greatest(customer_id, seller_id) = greatest($1::bigint, $2::bigint)`, me, other).Scan(&id)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return notify(ctx, tx, Event{CustomerID: me, Conv: inboxKey(InboxDM, id)})
}

// GroupListed is a group on a customer's list of groups (§5): every one they
// are in, whatever became of its conversation in the inbox.
type GroupListed struct {
	MyGroup
	Archived bool `json:"archived,omitempty"`
	Muted    bool `json:"muted,omitempty"`
}

// groupListMax: more groups than anyone is in
const groupListMax = 1000

// GroupList are the groups a customer is in now, the newest message first
// (LX11): the archived and the quiet ones too, not those they left or that
// were closed (LX15).
func (a *App) GroupList(ctx context.Context, customerID int64) ([]GroupListed, error) {
	groups, err := a.myGroupsOf(ctx, customerID, groupListMax)
	if err != nil {
		return nil, err
	}
	prefs, err := inboxPrefs(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := []GroupListed{}
	for _, g := range groups {
		if g.Status == "dissolved" {
			continue
		}
		x := GroupListed{MyGroup: g}
		if p := prefs[inboxKey(InboxGroup, g.ID)]; p != nil {
			x.Archived = p.ArchivedAt != nil
			x.Muted = p.MutedUntil != nil && p.MutedUntil.After(now)
		}
		out = append(out, x)
	}
	return out, nil
}
