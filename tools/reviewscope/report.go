package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// WriteStatus prints what is left to review and how big each way of reviewing is.
func WriteStatus(w io.Writer, repo *Repo, cfg *Config, led *Ledger, scan *ScanResult, top int) error {
	head := repo.Commit(repo.Rev)
	fmt.Fprintf(w, "审查台账：看的是 %s（%s，%s）\n", repo.Rev[:7], head.Label(), head.Time.Format("2006-01-02"))
	fmt.Fprintf(w, "台账里有覆盖清单的审查：%d 次", len(led.Reviews))
	if full := led.LastFull(); full != nil {
		fmt.Fprintf(w, "；上次全局重审 %s（基线 %s，%s", full.ID, short(full.Base), full.Date)
		if t, err := time.Parse("2006-01-02", full.Date); err == nil {
			fmt.Fprintf(w, "，%d 天前", int(time.Since(t).Hours()/24))
		}
		if b, err := repo.Resolve(full.Base); err == nil {
			if c := repo.Commit(b); c != nil {
				fmt.Fprintf(w, "，之后合并了 %d 个 PR", c.Index)
			}
		}
		fmt.Fprint(w, "）")
	}
	fmt.Fprintln(w)
	for _, r := range led.Reviews {
		if r.Status != "done" {
			fmt.Fprintf(w, "进行中：%s（%s，已登记 %d 块）\n", r.ID, r.Mode, len(r.Chunks))
		}
	}

	// only new
	var lines, files int
	prs := map[string]bool{}
	for _, f := range scan.Files {
		if !f.Open() {
			continue
		}
		files++
		lines += f.Unreviewed
		for _, c := range f.Commits {
			prs[c] = true
		}
	}
	newPlan := planNew(repo, cfg, scan)
	_, nw, nl := newPlan.Totals()
	fmt.Fprintf(w, "\n只审新增：没审过的 %s 行，%s 个文件，来自 %d 个 PR；排成 %d 块（%s），粗估 %.1f 个 5 小时额度\n",
		comma(lines), comma(files), len(prs), len(newPlan.Chunks), levelText(nl), nw)
	fullPlan := planWhole(cfg, scan.Files, nil)
	fl, fw, fls := fullPlan.Totals()
	twice := 0
	for _, pc := range fullPlan.Chunks {
		if pc.Passes > 1 {
			twice++
		}
	}
	fmt.Fprintf(w, "全局重审：%s 个文件、%s 行，%d 块（%s，其中 %d 块动钱、审两遍），粗估 %.1f 个 5 小时额度\n",
		comma(len(scan.Files)), comma(fl), len(fullPlan.Chunks), levelText(fls), twice, fw)

	// by chunk
	fmt.Fprintln(w, "\n按块（没审过的）：")
	fmt.Fprintln(w, "块\t档位\t没审行数\t整份文件\t只看改动的文件\t名字")
	for _, ch := range cfg.Chunks {
		var l, whole, diff int
		for _, f := range scan.Files {
			if f.Chunk != ch || !f.Open() {
				continue
			}
			l += f.Unreviewed
			if !f.Seen() || f.Lines > 0 && float64(f.Unreviewed) >= cfg.WholeRatio*float64(f.Lines) {
				whole++
			} else {
				diff++
			}
		}
		if whole+diff == 0 {
			continue
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%s\n", ch.Code, ch.Level, comma(l), whole, diff, ch.Title)
	}

	// by pull request
	type row struct {
		c     *Commit
		lines int
		files int
	}
	byC := map[string]*row{}
	for _, f := range scan.Files {
		for _, c := range f.Commits {
			r := byC[c]
			if r == nil {
				r = &row{c: repo.CommitInfo(c)}
				byC[c] = r
			}
			r.files++
			r.lines += f.ByCommit[c]
		}
	}
	var rows []*row
	for _, r := range byC {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].lines != rows[j].lines {
			return rows[i].lines > rows[j].lines
		}
		return rows[i].c.SHA < rows[j].c.SHA
	})
	fmt.Fprintf(w, "\n按 PR（没审行数最多的 %d 个，共 %d 个）：\n", min(top, len(rows)), len(rows))
	for i, r := range rows {
		if i >= top {
			break
		}
		fmt.Fprintf(w, "%s\t%s 行\t%d 个文件\t%s\n", r.c.Label(), comma(r.lines), r.files, clip(r.c.Subject, 40))
	}

	// new files the rules did not name
	var loose []string
	for _, f := range scan.Files {
		if f.Chunk == nil {
			loose = append(loose, f.Path+"（没有块）")
		} else if f.Chunk.Fallback && !f.Seen() {
			loose = append(loose, f.Path+"（落在兜底块 "+f.Chunk.Code+"）")
		}
	}
	if len(loose) > 0 {
		fmt.Fprintf(w, "\n分块规则没认出的新文件 %d 个（看要不要在 %s 里归到具体的块）：\n", len(loose), configPath)
		for i, s := range loose {
			if i >= 40 {
				fmt.Fprintf(w, "……还有 %d 个\n", len(loose)-40)
				break
			}
			fmt.Fprintln(w, s)
		}
	}
	return nil
}

// WritePlanSummary prints the chunks of a plan.
func WritePlanSummary(w io.Writer, cfg *Config, p *Plan) error {
	lines, windows, levels := p.Totals()
	fmt.Fprintf(w, "%s（%s，基线 %s）：%d 块（%s），约 %s 行，粗估 %.1f 个 5 小时额度\n",
		p.ID, p.Mode, short(p.Base), len(p.Chunks), levelText(levels), comma(lines), windows)
	fmt.Fprintln(w, "块\t档位\t遍数\t行数\t整份\t改动（PR）\t名字")
	for _, pc := range p.Chunks {
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%d\t%d\t%s\n", pc.Code, pc.Level, pc.Passes, comma(pc.Lines), len(pc.Whole), len(pc.Diffs), pc.Title)
	}
	return nil
}

// WritePRs lists the pull requests after a review's base and how much of each nobody saw.
func WritePRs(w io.Writer, repo *Repo, led *Ledger, scan *ScanResult, since string) error {
	var r *Review
	if since != "" {
		if r = led.Find(since); r == nil {
			return fmt.Errorf("no review %s in the ledger", since)
		}
	} else if r = led.LastFull(); r == nil {
		return fmt.Errorf("no full review in the ledger; give -since")
	}
	base, err := repo.Resolve(r.Base)
	if err != nil {
		return err
	}
	bc := repo.Commit(base)
	if bc == nil {
		return fmt.Errorf("%s's base %s is not on this branch", r.ID, short(base))
	}
	lines := map[string]int{}
	files := map[string]int{}
	for _, f := range scan.Files {
		for _, c := range f.Commits {
			files[c]++
			lines[c] += f.ByCommit[c]
		}
	}
	fmt.Fprintf(w, "%s（基线 %s）之后合并的 %d 个提交：\n", r.ID, short(base), bc.Index)
	fmt.Fprintln(w, "PR\t状态\t没审行数\t文件\t标题")
	for i := bc.Index - 1; i >= 0; i-- {
		c := repo.Commits[i]
		state := "已审或没改产品代码"
		switch {
		case lines[c.SHA] > 0:
			state = "没审"
		case files[c.SHA] > 0:
			state = "没审（只删了行）"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\n", c.Label(), state, comma(lines[c.SHA]), files[c.SHA], clip(c.Subject, 40))
	}
	return nil
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func comma(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return "-" + comma(-n)
	}
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

func levelText(m map[string]int) string {
	var parts []string
	for _, l := range []string{"max", "xhigh", "high", "medium", "low"} {
		if m[l] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", l, m[l]))
		}
	}
	return strings.Join(parts, "、")
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}
