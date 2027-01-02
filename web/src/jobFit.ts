// The sums of the jobs' pages, kept apart from the pages so the tests can run
// them (docs/JOBS_RESEARCH_DESIGN.md §3): what a one-off job comes to, its
// days, the calendar of such jobs, and a job set against one's job card.

// what of a job matches the reader's card, as the server says it
// (internal/app/hire_fit.go): yes, no, or '' where one of the two does not say
export interface JobFit {
  cat: string; kind: string; lang: string; time: string
  why?: string // why the time does not: days, part
  part?: string // the part of the day it matches by
  miss: number
}
// how far a job is, from the place on the card or from where the reader is
export interface JobReach { m: number; card?: boolean; near: boolean }

export interface GigDay { date: string; start: string; end: string }
interface Gig { kind: string; pay_unit: string; pay_min: number; pay_max: number; gig_dates?: GigDay[] }
type Dated = { gig_dates?: GigDay[] }

// gigTotal: what a one-off job of several days comes to. Only when it is paid
// by the day: by the job the pay is the total, and by the hour no one knows
// the hours for sure.
export function gigTotal(j: Gig): { days: number; min: number; max: number } | null {
  const days = j.gig_dates?.length ?? 0
  if (j.kind !== 'gig' || j.pay_unit !== 'day' || days < 2) return null
  return { days, min: days * j.pay_min, max: days * Math.max(j.pay_min, j.pay_max) }
}

const dayAfter = (date: string, n: number) => new Date(Date.parse(date + 'T00:00:00Z') + n * 86400000).toISOString().slice(0, 10)
const datesOf = (j: Dated) => (j.gig_dates ?? []).map(d => d.date).sort()

// dateRuns: days in a row together, the first and the last of each
export function dateRuns(dates: string[]): [string, string][] {
  const out: [string, string][] = []
  for (const d of dates) {
    const last = out[out.length - 1]
    if (last && dayAfter(last[1], 1) === d) last[1] = d
    else out.push([d, d])
  }
  return out
}

// nextDate: the first of a job's days from today on, '' when all are past
export const nextDate = (j: Dated, today: string) => datesOf(j).find(d => d >= today) ?? ''

// byDay: the calendar, each job under the first day it has left; also: those
// under an earlier day that work this one too
export function byDay<T extends Dated>(jobs: T[], today: string): { date: string; jobs: T[]; also: T[] }[] {
  const days = [...new Set(jobs.map(j => nextDate(j, today)).filter(Boolean))].sort()
  return days.map(date => ({
    date, jobs: jobs.filter(j => nextDate(j, today) === date),
    also: jobs.filter(j => { const n = nextDate(j, today); return n && n < date && datesOf(j).includes(date) }),
  }))
}
// onDay: every job that works a day, those that begin there first
export function onDay<T extends Dated>(jobs: T[], date: string, today: string): T[] {
  const on = jobs.filter(j => datesOf(j).includes(date))
  return [...on.filter(j => nextDate(j, today) === date), ...on.filter(j => nextDate(j, today) !== date)]
}

// dayRow: the days to pick from, from the first with work to the last, a week
// at least and a month at most, each with how many jobs work it
export function dayRow(jobs: Dated[], today: string): { date: string; n: number }[] {
  const all = jobs.flatMap(datesOf).filter(d => d >= today).sort()
  if (!all.length) return []
  const out: { date: string; n: number }[] = []
  for (let d = all[0]; out.length < 7 || d <= all[all.length - 1] && out.length < 30; d = dayAfter(d, 1))
    out.push({ date: d, n: all.filter(x => x === d).length })
  return out
}

// groupFits: 适合我的, those that match all of the card, then those that miss one thing
export function groupFits<T extends { fit?: { miss: number } }>(jobs: T[]): { miss: number; jobs: T[] }[] {
  const out: { miss: number; jobs: T[] }[] = []
  for (const j of jobs) {
    const miss = j.fit?.miss ? 1 : 0, last = out[out.length - 1]
    if (last?.miss === miss) last.jobs.push(j)
    else out.push({ miss, jobs: [j] })
  }
  return out
}

export type MatchKey = 'cat' | 'time' | 'kind' | 'lang' | 'far' | 'permit'
export type MatchSays = 'yes' | 'no' | 'ask'
// matchRows: 和你的求职名片对一对, line by line. What one of the two does not
// say is for the reader to ask; the right to work is never on the card (by
// design), so it is always theirs to check.
export function matchRows(fit: JobFit, reach?: JobReach): { rows: { k: MatchKey; ok: MatchSays }[]; yes: number } {
  const says = (s: string): MatchSays => s === 'yes' || s === 'no' ? s : 'ask'
  const rows: { k: MatchKey; ok: MatchSays }[] = [
    { k: 'cat', ok: says(fit.cat) }, { k: 'time', ok: says(fit.time) }, { k: 'kind', ok: says(fit.kind) }, { k: 'lang', ok: says(fit.lang) },
  ]
  if (reach) rows.push({ k: 'far', ok: reach.near ? 'yes' : 'no' })
  rows.push({ k: 'permit', ok: 'ask' })
  return { rows, yes: rows.filter(r => r.ok === 'yes').length }
}

// gigHours: how long a day of a one-off job is, past midnight too
export function gigHours(d: GigDay): number {
  const at = (s: string) => Number(s.slice(0, 2)) + Number(s.slice(3, 5)) / 60
  const h = at(d.end) - at(d.start)
  return Math.round((h <= 0 ? h + 24 : h) * 10) / 10
}

export type ChipTone = 'yes' | 'off' | 'hot' | ''
export interface Chip { k: 'cat' | 'kind' | 'part' | 'dates' | 'langs' | 'time' | 'perk' | 'live_in' | 'exp'; v?: string; tone: ChipTone }
interface Marked extends Dated { category: string; kind: string; perks: string[]; langs: unknown[]; experience: string; live_in?: boolean; fit?: JobFit }
// chipsOf: the marks of a job on its card: what matches one's own job card
// (yes), what does not (off), living in, meals and housing (hot), then the
// rest, and what one of the two does not say. Without a card of one's own:
// the kind of work, meals and housing, the languages, the experience.
export function chipsOf(j: Marked): Chip[] {
  const gig = j.kind === 'gig' && !!j.gig_dates?.length, fit = j.fit
  const hot: Chip[] = [...(j.live_in ? [{ k: 'live_in', tone: 'hot' } as Chip] : []),
    ...j.perks.filter(p => p === 'meals' || p === 'housing').map((v): Chip => ({ k: 'perk', v, tone: 'hot' }))]
  const exp: Chip[] = j.experience !== 'any' ? [{ k: 'exp', v: j.experience, tone: '' }] : []
  const langs: Chip[] = j.langs.length ? [{ k: 'langs', tone: '' }] : []
  const dates: Chip[] = gig ? [{ k: 'dates', tone: '' }] : []
  if (!fit) return [{ k: 'kind', v: j.kind, tone: '' }, ...dates, ...hot, ...langs, ...exp]
  const yes: Chip[] = [], off: Chip[] = [], rest: Chip[] = []
  const put = (says: string, chips: Chip[]) => {
    const to = says === 'yes' ? yes : says === 'no' ? off : rest
    for (const c of chips) to.push({ ...c, tone: says === 'yes' ? 'yes' : says === 'no' ? 'off' : '' })
  }
  put(fit.cat, [{ k: 'cat', v: j.category, tone: '' }])
  put(fit.kind, [{ k: 'kind', v: j.kind, tone: '' }])
  if (fit.time === 'no') { off.push({ k: 'time', tone: 'off' }); rest.push(...dates) }
  else if (gig) put(fit.time, dates)
  else if (fit.time === 'yes' && fit.part) yes.push({ k: 'part', v: fit.part, tone: 'yes' })
  put(fit.lang, langs)
  return [...yes, ...off, ...hot, ...rest, ...exp]
}
