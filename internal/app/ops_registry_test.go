package app_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The two guards of docs/OPS_API_DESIGN.md §16, read from the code itself:
// every answer with a person's face says whether it is an account of the
// platform, and every number of comments or follows leaves the accounts out.
// A new one fails until it does so, or is written down here with why not.

// opsFaces are the answers with a customer's page number (handle) that
// carry no "ops" of their own, and why.
var opsFaces = map[string]string{
	"AdminOwnAction": "the back office's own groups; the accounts never join groups (YY15)",
	"AdminOwnPerson": "the back office's own groups; the accounts never join groups",
	"AdminYpWho":     "the back office's yellow pages; its phone says ops:N",
	"BlockedPerson":  "a customer's own blocked list: a name and a face, the page it opens says it is an account",
	"CommunityMe":    "the customer signed in: an account never signs in (TestOpsAccountSignsInNowhere)",
	"GOrderPerson":   "group orders: the accounts never order",
	"GroupBan":       "fan groups: the accounts never join groups",
	"GroupMember":    "fan groups: the accounts never join groups",
	"GroupWho":       "fan groups: the accounts never join groups",
	"LevelUser":      "the back office's levels: the accounts have none (YY13)",
	"LevelUserRow":   "the back office's levels: the accounts have none",
	"OpsAccount":     "is the account",
	"OpsChatIn":      "what a key sends: the person it writes to is never an account",
	"OpsFollowed":    "whom an account follows, for its key",
	"OpsTakedownIn":  "what someone sends",
	"OwnBan":         "own groups: the accounts never join groups",
	"OwnMember":      "own groups: the accounts never join groups",
	"OwnPollVoter":   "own groups: the accounts never join groups",
	"PayAskSendIn":   "what someone sends: whom to ask to pay, never an account (payAskFriendSQL)",
	"ReportIn":       "what someone sends",
}

// opsFaceMade are the places a customer's face is put together other than
// customerFaces (which gives every account its tag), and why.
var opsFaceMade = map[string]string{
	"seo_community.go person": "only for the picture's address; the page says it is an account itself (sys.seo.ops_note)",
}

// opsCounts are the functions counting comments or follows without
// leaving the accounts out (opsOut, ops_at, by_ops), and why.
var opsCounts = map[string]string{
	"community.go communityProfile":        "the customer's own follows of stores",
	"community.go mayWrite":                "the writer's own writes, for its limits",
	"customer_card.go CustomerCardOf":      "a customer's own comments under the store's posts, on the store's card",
	"follow_lists.go followList":           "whom one follows, and the new fans' dot: an account shows in the list, with its tag; the number of fans leaves it out",
	"follow_notify.go pushStarred":         "a starred one's new post pushed to its follower: an account never signs in, so it has no device and is never pushed to",
	"follows.go starRoom":                  "the follower's own follows of the day, for its limit",
	"me.go CustomerProfile":                "the customer's own follows of stores",
	"moderation.go recountComments":        "what shows under a post: the accounts' comments show, so they count there; the heat leaves them out (post_heat.go)",
	"moderation.go CommunityPersonOf":      "one person's own writes, for the back office",
	"moderation.go CommunityPeople":        "people's own writes, for the back office",
	"news_comments.go NewsComments":        "what shows under a story: the accounts' comments show, with their tag; the data page leaves them out (news_ops.go)",
	"news_comments.go recountNewsComments": "what shows under a story: the accounts' comments show, so they count there",
	"news_comments.go NewsDeskComments":    "the desk's list of a story's comments, the accounts' among them",
	"news_comments.go PickNewsComment":     "the desk's pick, of the comments that show",
	"news_read.go MyNewsComments":          "news: the customer's own comments",
	"news_write.go NewsDeskList":           "the desk's list: the comments waiting for an editor, the accounts' among them",
	"plaza.go seenBefore":                  "the same words written before, by anyone: a copy is a copy",
	"plaza_people.go CloseAccount":         "the account closing: what it wrote",
	"posts.go postTalkOf":                  "the comments a store folded, as they show",
	"posts.go postUnder":                   "the comments a store folded, as they show",
	"posts.go StorePostBadge":              "the store's dot of comments to read: it reads the accounts' too, with their tag",
	"posts.go StoreComment":                "the store's own comments, for its limit",
}

type opsCode struct {
	file string
	ast  *ast.File
}

func opsReadCode(t *testing.T) []opsCode {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fs := gotoken.NewFileSet()
	var out []opsCode
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, opsCode{f, af})
	}
	return out
}

func jsonName(f *ast.Field) string {
	if f.Tag == nil {
		return ""
	}
	v, _ := strconv.Unquote(f.Tag.Value)
	return strings.Split(reflect.StructTag(v).Get("json"), ",")[0]
}

func TestOpsFacesRegistered(t *testing.T) {
	seen := map[string]bool{}
	var missing []string
	for _, c := range opsReadCode(t) {
		ast.Inspect(c.ast, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.TypeSpec:
				st, ok := x.Type.(*ast.StructType)
				if !ok {
					return true
				}
				handle, ops := false, false
				for _, f := range st.Fields.List {
					switch jsonName(f) {
					case "handle":
						handle = true
					case "ops":
						ops = true
					}
				}
				if !handle {
					return true
				}
				name := x.Name.Name
				seen[name] = true
				_, listed := opsFaces[name]
				switch {
				case ops && listed:
					t.Errorf("%s (%s) says whether it is an account now: take it off opsFaces", name, c.file)
				case !ops && !listed:
					missing = append(missing, fmt.Sprintf("%s (%s)", name, c.file))
				}
			case *ast.FuncDecl:
				if x.Name.Name == "customerFaces" {
					return false
				}
				ast.Inspect(x, func(n ast.Node) bool {
					cl, ok := n.(*ast.CompositeLit)
					if !ok {
						return true
					}
					if id, ok := cl.Type.(*ast.Ident); !ok || id.Name != "PostFace" {
						return true
					}
					for _, e := range cl.Elts {
						kv, ok := e.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Kind" {
							if v, ok := kv.Value.(*ast.BasicLit); ok && v.Value == `"customer"` {
								where := c.file + " " + x.Name.Name
								seen[where] = true
								if _, ok := opsFaceMade[where]; !ok {
									missing = append(missing, where+": make the face with customerFaces")
								}
							}
						}
					}
					return true
				})
				return false
			}
			return true
		})
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("a customer's face that does not say whether it is an account of the platform: %s. Add ops (docs/OPS_API_DESIGN.md YY12) or write it down in opsFaces with why", m)
	}
	for _, l := range []map[string]string{opsFaces, opsFaceMade} {
		for k := range l {
			if !seen[k] {
				t.Errorf("%s is written down and is no more: take it off the list", k)
			}
		}
	}
}

var opsCountRe = regexp.MustCompile(`(?is)\b(count|sum)\s*\([^;]{0,200}?\bFROM\s+(post_comments|news_comments|customer_follows|customer_favorites)\b`)

func TestOpsCountsRegistered(t *testing.T) {
	seen := map[string]bool{}
	var missing []string
	for _, c := range opsReadCode(t) {
		for _, d := range c.ast.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			var sql strings.Builder
			out := false
			ast.Inspect(fd, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.BasicLit:
					if x.Kind == gotoken.STRING {
						s, _ := strconv.Unquote(x.Value)
						sql.WriteString(s + "\n")
					}
				case *ast.CallExpr:
					if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "opsOut" {
						out = true
					}
				case *ast.Ident:
					// the SQL kept in a constant that leaves the accounts out (followersSQL)
					if strings.HasSuffix(x.Name, "FollowersSQL") || x.Name == "followersSQL" {
						out = true
					}
				}
				return true
			})
			s := sql.String()
			if !opsCountRe.MatchString(s) {
				continue
			}
			where := c.file + " " + fd.Name.Name
			if out || strings.Contains(s, "ops_at") || strings.Contains(s, "by_ops") {
				if _, listed := opsCounts[where]; listed {
					t.Errorf("%s leaves the accounts out now: take it off opsCounts", where)
				}
				continue
			}
			seen[where] = true
			if _, listed := opsCounts[where]; !listed {
				missing = append(missing, where)
			}
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("%s counts comments or follows with the platform's accounts in: leave them out with opsOut (docs/OPS_API_DESIGN.md YY16), or write it down in opsCounts with why", m)
	}
	for k := range opsCounts {
		if !seen[k] {
			t.Errorf("%s is written down in opsCounts and counts nothing of the kind now: take it off", k)
		}
	}
}
