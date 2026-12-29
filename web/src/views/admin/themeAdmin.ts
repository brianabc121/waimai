// What the platform's 店铺模板 pages read (GET /admin/themes,
// GET /admin/themes/{key}; docs/STORE_THEME_DESIGN.md §17.11) and the
// report's part they show (web/scripts/theme-render.mjs writes it). No Vue
// here, so tests/themeadmin.test.mjs runs it as it is.

import type { ThemePreset } from '../../types'
export type ThemeState = 'new' | 'trial' | 'listed' | 'blocked' | 'dev'
export interface AdminThemeRow {
  key: string; version: string; state: ThemeState; listed_version: string; listed_at: string | null
  blocked_reason?: string; blocked_auto?: boolean; review: 'waiting' | 'passed' | 'returned'; report: boolean | null
  stores: number; trials: number; dev?: boolean; week: ThemeNumbers
}
// a template's numbers over some hours (docs/STORE_THEME_DESIGN.md §9, §17.13)
export interface ThemeNumbers { opens: number; errors: number; fallbacks: number; adds: number; checkouts: number; p75_ms: number }
export interface ThemeDay extends ThemeNumbers { day: string }
export interface ThemeAlert { id: number; theme: string; version: string; kind: 'blocked' | 'conversion' | 'few_sources'; hour: string; facts: Record<string, number>; at: string; read_at: string | null }
export interface Finding { rule: string; text: string; fixture?: string; device?: string; preset?: string }
export interface Run { fixture: string; device: string; preset: string; blocks?: boolean; shot: string; ms?: number
  found: Finding[]; diff?: number; diffShot?: string }
export interface Quality { perf: number; a11y: number; bp: number; lcp: number; cls: number; failed?: string[] }
export interface ThemeReport {
  key: string; version: string; quick: boolean; pass: boolean; at: string
  static?: { found: Finding[]; size?: { code: number; style: number } | null }
  runs: Run[]; notes: Finding[]; found: Finding[]
  quality: { mobile?: Quality; desktop?: Quality } | null
  classic?: { mobile?: Quality; desktop?: Quality } | null
}
export interface AdminThemeVersion {
  id: number; version: string; seen_at: string; review: 'waiting' | 'passed' | 'returned'
  report: ThemeReport | null; report_at: string | null; checks: Record<string, string>; note: string
  reviewed_at: string | null; reviewed_by: string; shots: string[]; live: boolean
}
export interface AdminThemeTrial { branch_id: number; name: string; business_type: string; started_at: string; ends_at: string; uses: boolean }
export interface AdminThemeDetail extends Omit<AdminThemeRow, 'trials'> {
  def: { key: string; version: string; fit: string[]; kinds: string[]; channels: string[]; fonts: string[]; presets: ThemePreset[] }
  versions: AdminThemeVersion[]; trials: AdminThemeTrial[]; days: ThemeDay[]; alerts: ThemeAlert[]; classic_week: ThemeNumbers
  presets: AdminThemePreset[]
}
// a colour scheme the platform added (§17.15) and MB11 on one, pair by pair
export interface AdminThemePreset { key: string; name: { zh: string; en: string }; tokens: Record<string, string | number>; hidden: boolean; stores: number; by: string; at: string }
export interface ThemeContrast { fg: string; bg: string; min: number; ratio: number; ok: boolean }
// PRESET_COLOURS are a scheme's colours, in the order the platform sets them
export const PRESET_COLOURS = ['bg', 'surface', 'ink', 'muted', 'line', 'brand', 'on_brand', 'accent'] as const
export const readable = (pairs: ThemeContrast[]) => pairs.length > 0 && pairs.every(p => p.ok)
// hexColour reads a colour written by hand: "#a02c20", "#c00", either without
// the "#", any case; as "#rrggbb" in lower case, '' when it is not a colour
export function hexColour(text: string): string {
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(text.trim())
  if (!m) return ''
  const h = m[1].toLowerCase()
  return '#' + (h.length === 3 ? [...h].map(c => c + c).join('') : h)
}
export interface TrialCandidate { branch_id: number; name: string; merchant_name: string; business_type: string; fits: boolean; trial: boolean; volunteer: boolean }

export const stateTag = (s: ThemeState) => ({ new: 'warn', trial: 'info', listed: 'ok', blocked: 'bad', dev: '' })[s] ?? ''

// failures: every rule that must pass and did not, where it was seen
export function failures(r: ThemeReport): (Finding & { where: string })[] {
  const at = (f: Finding) => [f.fixture, f.device, f.preset].filter(Boolean).join(' · ')
  return [
    ...(r.static?.found ?? []).map(f => ({ ...f, where: 'file' })),
    ...r.found.map(f => ({ ...f, where: at(f) })),
    ...r.runs.flatMap(run => run.found.map(f => ({ ...f, where: at({ ...f, ...run }) }))),
  ]
}

// notesBy folds the suggestions alike (one rule, one text but its number)
// into one line with how many pages said it
export function notesBy(r: ThemeReport): { rule: string; text: string; n: number }[] {
  const out = new Map<string, { rule: string; text: string; n: number }>()
  for (const f of r.notes) {
    const k = f.rule + ' ' + f.text.replace(/\d+/g, '#')
    const o = out.get(k)
    if (o) o.n++
    else out.set(k, { rule: f.rule, text: f.text, n: 1 })
  }
  return [...out.values()]
}

export interface WallFilter { device: string; fixture: string; preset: string; bad: boolean }
// wall is the screenshots the filter keeps, in the report's order
export const wall = (r: ThemeReport, f: WallFilter) => r.runs.filter(run =>
  (!f.device || run.device === f.device) && (!f.fixture || run.fixture === f.fixture) && (!f.preset || run.preset === f.preset) &&
  (!f.bad || run.found.length > 0))

// problems counts the six things a person looked at that are not fine
export const problems = (checks: Record<string, string>) => Object.values(checks).filter(v => v && v !== 'ok').length

// mix is how many stores and trades a trial would have
export function mix(trades: string[]): { n: number; t: number } {
  return { n: trades.length, t: new Set(trades.filter(Boolean)).size }
}

// pct is part of whole as a percentage, one decimal ('' with no whole)
export const pct = (part: number, whole: number) => (whole > 0 ? `${(Math.round(part * 1000 / whole) / 10).toFixed(1)}%` : '')
// pctDown is pct for a share that passed a "below N%" line: rounded down, so
// it reads below the line it passed. To the nearest, 10 of 2150 (0.465%) was
// written "0.5%" beside a ✓ and "要低于 0.5%" (review 21f1e0c F06+F07a+F07b-14).
export const pctDown = (part: number, whole: number) => (whole > 0 ? `${(Math.floor(part * 1000 / whole) / 10).toFixed(1)}%` : '')
// bad is the opens that broke or gave way to classic: a template that throws
// gives way, so on any but classic the errors are fallbacks too
export const bad = (n: ThemeNumbers) => Math.max(n.errors, n.fallbacks)
// badLine: past the watch's line (more than 1% of 200 or more opens)
export const badLine = (n: ThemeNumbers) => n.opens >= 200 && bad(n) * 100 > n.opens
export const seconds = (ms: number) => (ms > 0 ? `${(ms / 1000).toFixed(1)} s` : '')
// waiting is the number on 店铺模板 › 模板审核: the versions in the build
// waiting for review and the watch's alerts not yet read
export const waiting = (themes: { review: string; dev?: boolean; state: string }[], alerts: { read_at: string | null }[] = []) =>
  themes.filter(x => !x.dev && x.review === 'waiting' && x.state !== 'blocked').length + alerts.filter(a => !a.read_at).length
// alertText says an alert in words; tr is the page's t (ad.th.al.*)
export function alertText(a: ThemeAlert, name: string, tr: (k: string, v: Record<string, string | number>) => string): string {
  const f = a.facts
  if (a.kind === 'blocked') return tr('ad.th.al.blocked', { n: name, v: a.version, o: f.opens ?? 0, b: f.bad ?? 0, p: pct(f.bad ?? 0, f.opens ?? 0), s: f.stores ?? 0 })
  // on trial at a few stores, whose devices share one address each: it may
  // well be broken. Told by enough addresses it is the next one, on trial too
  // (review bea0966 B38…B36-7)
  if (a.kind === 'few_sources' && f.trial_stores !== undefined && (f.sources ?? 0) < (f.need ?? 0)) return tr('ad.th.al.few_trial', { n: name, v: a.version, o: f.opens ?? 0, b: f.bad ?? 0, p: pct(f.bad ?? 0, f.opens ?? 0), s: f.sources ?? 0, t: f.trial_stores })
  // enough addresses, but most of it told by few of them
  if (a.kind === 'few_sources' && (f.sources ?? 0) >= (f.need ?? 0)) return tr('ad.th.al.few_same', { n: name, v: a.version, o: f.opens ?? 0, b: f.bad ?? 0, p: pct(f.bad ?? 0, f.opens ?? 0), e: f.each ?? 0, c: f.counted ?? 0 })
  if (a.kind === 'few_sources') return tr('ad.th.al.few', { n: name, v: a.version, o: f.opens ?? 0, b: f.bad ?? 0, p: pct(f.bad ?? 0, f.opens ?? 0), s: f.sources ?? 0, m: f.need ?? 0 })
  return tr('ad.th.al.conversion', { n: name, p: pct(f.checkouts ?? 0, f.adds ?? 0), w: pct(f.week_checkouts ?? 0, f.week_adds ?? 0), d: f.drop ?? 0 })
}

// trialChecks holds a trial's last 7 days to §8.6: under 0.5% broken, going
// from the cart to checkout at least 85% as often as with classic over the
// same days, the first screen's p75 3 seconds or less (null: no numbers yet)
export function trialChecks(w: ThemeNumbers, classic: ThemeNumbers): { bad: boolean | null; conv: boolean | null; p75: boolean | null } {
  return {
    bad: w.opens ? bad(w) * 1000 < w.opens * 5 : null,
    conv: w.adds && classic.adds ? w.checkouts * classic.adds * 100 >= classic.checkouts * w.adds * 85 : null,
    p75: w.p75_ms ? w.p75_ms <= 3000 : null,
  }
}
