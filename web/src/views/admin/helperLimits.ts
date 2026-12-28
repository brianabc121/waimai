// The helper's two settings with numbers in them (docs/HELPER_DESIGN.md
// ZS24, ZS39, ZS44), as the platform's page reads and writes them, and the
// little things the page counts with. No imports: web/tests/helperadmin.test.mjs
// runs it as it is.

// a share in whole per cent, "—" of nothing
export const pct = (n: number, of: number) => (of > 0 ? `${Math.round((100 * n) / of)}%` : '—')

// ---- HELPER_LIMITS (ZS24) and HELPER_TIP_LIMITS (ZS39, ZS44) ----

export const ASK_KEYS = ['visitor', 'customer', 'staff', 'store'] as const
export type AskLimits = Record<typeof ASK_KEYS[number], number>
export const ASK_DEFAULT: AskLimits = { visitor: 5, customer: 20, staff: 50, store: 300 }

// askLimits reads "visitor:5 customer:20 staff:50 store:300"; what is not
// said is the default
export function askLimits(v: string): AskLimits {
  const out = { ...ASK_DEFAULT }
  for (const part of v.trim().split(/\s+/)) {
    const [k, n] = part.split(':')
    if ((ASK_KEYS as readonly string[]).includes(k) && /^\d+$/.test(n ?? '')) out[k as keyof AskLimits] = Number(n)
  }
  return out
}
// askLimitsText writes them back, "" when they are the defaults
export function askLimitsText(l: AskLimits): string {
  if (ASK_KEYS.every(k => l[k] === ASK_DEFAULT[k])) return ''
  return ASK_KEYS.map(k => `${k}:${l[k]}`).join(' ')
}

// the tips' numbers by side: customer, the back office (and head office),
// the workbench
export const TIP_KEYS = ['idle', 'gap', 'day'] as const
export type TipLimits = Record<typeof TIP_KEYS[number], [number, number, number]>
export const TIP_DEFAULT: TipLimits = { idle: [20, 30, 45], gap: [3, 5, 10], day: [3, 5, 2] }

export function tipLimits(v: string): TipLimits {
  const out: TipLimits = { idle: [...TIP_DEFAULT.idle], gap: [...TIP_DEFAULT.gap], day: [...TIP_DEFAULT.day] }
  for (const part of v.trim().split(/\s+/)) {
    const [k, ns] = part.split(':')
    if (!(TIP_KEYS as readonly string[]).includes(k)) continue
    const xs = (ns ?? '').split(',')
    // the minutes between two may have a part (1.5), as the server reads them
    if (xs.length === 3 && xs.every(x => (k === 'gap' ? /^(\d+\.?\d*|\.\d+)$/ : /^\d+$/).test(x))) out[k as keyof TipLimits] = xs.map(Number) as [number, number, number]
  }
  return out
}
export function tipLimitsText(l: TipLimits): string {
  if (TIP_KEYS.every(k => l[k].every((n, i) => n === TIP_DEFAULT[k][i]))) return ''
  return TIP_KEYS.map(k => `${k}:${l[k].join(',')}`).join(' ')
}

// words typed in a box, one a line or apart by commas
export const wordsOf = (s: string) => s.split(/[\n,，、;；]+/).map(w => w.trim()).filter(Boolean)

// asTestLines: the questions people asked that the platform mended, as lines
// to paste into internal/help/testdata/questions.json, written as the file
// writes its own (docs/HELPER_DESIGN.md 11.3 item 6, 第四批下之二)
const asJSON = (v: unknown): string => Array.isArray(v) ? '[' + v.map(asJSON).join(', ') + ']' : JSON.stringify(v)
export const asTestLines = (qs: { side: string; lang: string; q: string; want: string[] }[]) => qs.map(x =>
  '    {' + Object.entries({ side: x.side, lang: x.lang, q: x.q, want: x.want, from: 'asked' }).map(([k, v]) => JSON.stringify(k) + ': ' + asJSON(v)).join(', ') + '}').join(',\n')
