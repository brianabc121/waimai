package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Own groups, what happens to them by themselves (docs/USER_GROUP_DESIGN.md
// §14.5): a group left to its owner alone in which nothing happened for 30
// days closes (ZQ16), the groups of a country closed to them close 30 days
// after it was (ZQ28), a group whose owner the platform muted for good goes
// to the next one (ZQ16), and the record of a group for those who keep it
// (§8).

const (
	// ownIdleDays: a group with nobody but its owner closes after this long
	// with nothing said and nobody coming or going (ZQ16)
	ownIdleDays = 30
	// ownCountryDays: the groups of a closed country are read this long (ZQ28)
	ownCountryDays = 30
	// OwnLogDays: how far back a group's owner and admins read its record (§8)
	OwnLogDays = 30
	// ownSweepBatch: the groups one run closes of each kind; the next takes the rest
	ownSweepBatch = 200
)

// ownCountryCloses is when the groups of a country closed to own groups
// close for good: nil while the country is open.
func ownCountryCloses(ctx context.Context, q Querier, cc string) (*time.Time, error) {
	var at *time.Time
	err := q.QueryRow(ctx, `SELECT own_closed_at FROM group_countries WHERE country_code=$1 AND own_mode='closed'`, cc).Scan(&at)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if at == nil {
		return nil, nil
	}
	t := at.Add(ownCountryDays * 24 * time.Hour)
	return &t, nil
}

// OwnGroupSweep closes the own groups whose time has come (ZQ16, ZQ28) and
// says so to those who were in them. It gives how many it closed.
func (a *App) OwnGroupSweep(ctx context.Context) (int, error) {
	n := 0
	// alone and silent
	// (a meetup's group waits for its sign-ups: it closes with the meetup, meetup_group.go)
	idle := `g.kind='own' AND g.status='active' AND g.members <= 1 AND g.created_at < now() - make_interval(days => $1)
		AND g.meetup_state NOT IN ('live', 'keep')
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages x WHERE x.group_id = g.id AND x.created_at > now() - make_interval(days => $1))
		AND NOT EXISTS (SELECT 1 FROM chat_group_log l WHERE l.group_id = g.id AND l.at > now() - make_interval(days => $1))`
	m, err := a.ownSweepClose(ctx, idle, ownIdleDays, "idle", "群里只有群主一个人，30 天没有动静", func(name string) Message {
		return Message{Kind: "community", Key: "own.idle_closed", Link: "/messages",
			Title: "一个群已自动解散", TitleEn: "A group of yours was closed",
			Body:   fmt.Sprintf("群“%s”里只有你一个人，%d 天没有动静，已自动解散。想再用可以新建一个。", name, ownIdleDays),
			BodyEn: fmt.Sprintf("You were alone in “%s” and nothing happened in it for %d days, so it was closed. You can make a new one any time.", name, ownIdleDays),
			Args:   map[string]string{"name": name, "days": fmt.Sprint(ownIdleDays)}}
	})
	n += m
	if err != nil {
		return n, err
	}
	// their country closed to own groups long enough ago
	country := `g.kind='own' AND g.status='active' AND EXISTS (SELECT 1 FROM group_countries c WHERE c.country_code = g.country_code
		AND c.own_mode = 'closed' AND c.own_closed_at < now() - make_interval(days => $1))`
	m, err = a.ownSweepClose(ctx, country, ownCountryDays, "country", "所在国家或地区不再开放群聊", func(name string) Message {
		return Message{Kind: "community", Key: "own.country_closed", Link: "/messages",
			Title: "一个群已解散", TitleEn: "A group you were in was closed",
			Body:   fmt.Sprintf("群“%s”所在的国家或地区不再开放群聊，已解散。", name),
			BodyEn: fmt.Sprintf("Group chats are no longer open where “%s” was made, so it was closed.", name),
			Args:   map[string]string{"name": name}}
	})
	return n + m, err
}

// ownSweepClose closes the groups the condition names (its $1 the days),
// each in a transaction of its own that looks again under the group's lock.
func (a *App) ownSweepClose(ctx context.Context, where string, days int, why, note string, msg func(name string) Message) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT g.id FROM chat_groups g WHERE `+where+fmt.Sprintf(` ORDER BY g.id LIMIT %d`, ownSweepBatch), days)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		closed := false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			g, err := loadOwnGroup(ctx, tx, id, true)
			if err != nil {
				return err
			}
			var still bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_groups g WHERE g.id = $2 AND `+where+`)`, days, id).Scan(&still); err != nil || !still {
				return err
			}
			if err := ownDissolveAs(ctx, tx, g, why, note); err != nil {
				return err
			}
			closed = true
			return a.ownClosedTell(ctx, tx, id, msg(cutText(strings.TrimSpace(g.Name), 30)))
		})
		if err != nil {
			return n, err
		}
		if closed {
			n++
		}
	}
	return n, nil
}

// ownClosedTell tells everyone who was in a group that just closed.
func (a *App) ownClosedTell(ctx context.Context, tx pgx.Tx, groupID int64, m Message) error {
	rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND left_how='dissolved'
		AND left_at > now() - interval '1 minute' ORDER BY customer_id`, groupID)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, c := range people {
		if err := tell(ctx, tx, c, m); err != nil {
			return err
		}
	}
	return nil
}

// ownOwnerMuted hands on the groups of an owner the platform muted for good
// (ZQ16: the nearest this system has to an account closed by the platform):
// to the admin who came first, or else the member who came first. They stay
// in the group, a member who reads. A group they are alone in, or with
// nobody who may look after one (ownNextOwner), stays theirs: nothing is
// said in it, and it closes with the silent ones. A meetup's group goes to
// nobody: it closes (review d70f746 B48-9).
func (a *App) ownOwnerMuted(ctx context.Context, tx pgx.Tx, customerID int64) error {
	rows, err := tx.Query(ctx, `SELECT id FROM chat_groups WHERE kind='own' AND status='active' AND owner_id=$1 ORDER BY id`, customerID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		g, err := loadOwnGroup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if !g.active() || g.OwnerID != customerID {
			continue
		}
		if g.meetupLive() {
			if err := a.ownHostGone(ctx, tx, g); err != nil {
				return err
			}
			continue
		}
		next, may, err := ownNextOwner(ctx, tx, id, customerID)
		if err != nil {
			return err
		}
		if !may {
			continue
		}
		if err := a.ownHandOverBy(ctx, tx, g, customerID, next, "owner_muted"); err != nil {
			return err
		}
		name := cutText(strings.TrimSpace(g.Name), 30)
		if err := tell(ctx, tx, next, Message{Kind: "community", Key: "own.owner_now", Link: fmt.Sprintf("/groups/%d", id),
			Title: "你成了群主", TitleEn: "You are now a group's owner",
			Body:   fmt.Sprintf("群“%s”原来的群主不能再管理这个群，群主自动交给了你。", name),
			BodyEn: fmt.Sprintf("The owner of “%s” can no longer look after it, so the group is now yours.", name),
			Args:   map[string]string{"name": name}}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{GroupID: id}); err != nil {
			return err
		}
	}
	return nil
}

// ownHostGone closes a meetup's group whose host can no longer look after it
// (muted for good, or taken out by the platform), and says so to those in it.
func (a *App) ownHostGone(ctx context.Context, tx pgx.Tx, g *chatGroup) error {
	if err := ownDissolveAs(ctx, tx, g, "auto", "活动发起人不能再管理这个群"); err != nil {
		return err
	}
	name := cutText(strings.TrimSpace(g.Name), 30)
	return a.ownClosedTell(ctx, tx, g.ID, Message{Kind: "community", Key: "own.host_gone", Link: "/messages",
		Title: "活动群已解散", TitleEn: "An event group was closed",
		Body:   fmt.Sprintf("活动群“%s”的发起人不能再管理这个群，群已解散。", name),
		BodyEn: fmt.Sprintf("The host of “%s” can no longer look after this event group, so it was closed.", name),
		Args:   map[string]string{"name": name}})
}

// OwnGroupLogOf is an own group's record of the last 30 days, for its owner
// and admins (§8): who came and went, who was muted or removed and by whom,
// what was deleted and changed.
func (a *App) OwnGroupLogOf(ctx context.Context, customerID, groupID int64) ([]GroupLogLine, error) {
	if _, err := loadOwnGroup(ctx, a.DB, groupID, false); err != nil {
		return nil, err
	}
	me, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	if !me.in() {
		return nil, errNotMember
	}
	if !me.admin() {
		return nil, errGroupAdminOnly
	}
	lines, err := a.ownGroupLog(ctx, groupID, OwnLogDays, 300)
	if err != nil {
		return nil, err
	}
	for i := range lines {
		lines[i].Detail = ownLogDetail(lines[i].Action, lines[i].Detail)
	}
	return lines, nil
}

// ownLogDetail is what a group's keepers read of a line's detail: which
// settings changed (not their words), for how long, what kind of message,
// why. Never an id of this system.
func ownLogDetail(action string, d map[string]any) map[string]any {
	out := map[string]any{}
	if action == "edit" {
		fields := make([]string, 0, len(d))
		for k := range d {
			fields = append(fields, k)
		}
		slices.Sort(fields)
		out["fields"] = fields
		return out
	}
	for _, k := range []string{"minutes", "kind", "how", "why", "note"} {
		if v, ok := d[k]; ok {
			out[k] = v
		}
	}
	return out
}
