// What the platform's 店铺模板 pages read (GET /admin/themes,
// GET /admin/themes/{key}; docs/STORE_THEME_DESIGN.md §17.11) and the
// report's part they show (web/scripts/theme-render.mjs writes it). No Vue
// here, so tests/themeadmin.test.mjs runs it as it is.

export type ThemeState = 'new' | 'trial' | 'listed' | 'blocked' | 'dev'
export interface AdminThemeRow {
  key: string; version: string; state: ThemeState; listed_version: string; listed_at: string | null
  blocked_reason?: string; review: 'waiting' | 'passed' | 'returned'; report: boolean | null
  stores: number; trials: number; dev?: boolean
}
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
  def: { key: string; version: string; fit: string[]; kinds: string[]; channels: string[] }
  versions: AdminThemeVersion[]; trials: AdminThemeTrial[]
}
export interface TrialCandidate { branch_id: number; name: string; merchant_name: string; business_type: string; fits: boolean; trial: boolean }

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
