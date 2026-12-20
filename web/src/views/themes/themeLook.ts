// The owner's look of a channel, worked on in the template editor
// (docs/STORE_THEME_DESIGN.md §7.3): what the page is painted with, what
// changed between two looks (the history), and undo / redo. No Vue here, so
// tests/themelook.test.mjs runs it as it is.
import type { Channel, StoreTheme, ThemeDef, ThemeLook } from '../../types'

// the tokens the owner may change on top of a colour scheme (Q15)
export const OWNER_TOKENS = ['brand', 'accent', 'font', 'radius', 'density'] as const
export type OwnerToken = typeof OWNER_TOKENS[number]
export const DENSITIES = ['compact', 'normal', 'airy'] as const
// the corners the owner may pick, as the colour schemes have them
export const MAX_RADIUS = 32

const presetOf = (def: ThemeDef, key: string) => def.presets.find(p => p.key === key) ?? def.presets[0]

// the setting's value for a channel when the owner has not picked one
export function settingDefault(def: ThemeDef, id: string, channel: Channel): unknown {
  const s = def.settings.find(x => x.id === id)
  return s ? s.channel_default?.[channel] ?? s.default : ''
}

// tokensOf is what the page is painted with: the scheme's tokens with the
// owner's changes on top (as the server's guestTheme does)
export function tokensOf(def: ThemeDef, look: ThemeLook): Record<string, string | number> {
  return { ...(presetOf(def, look.preset)?.tokens ?? {}), ...(look.tokens ?? {}) }
}

// storeThemeOf is the look as a guest's page gets it, for the preview frame
export function storeThemeOf(def: ThemeDef, look: ThemeLook, channel: Channel): StoreTheme {
  const settings: Record<string, unknown> = {}
  for (const s of def.settings) settings[s.id] = look.settings?.[s.id] ?? settingDefault(def, s.id, channel)
  return { key: def.key, version: look.version || def.version, preset: presetOf(def, look.preset)?.key ?? '', tokens: tokensOf(def, look),
    settings, sections: look.sections ?? [] }
}

// cleanLook is the look to save: the scheme's own values are not kept as
// changes, so picking another scheme is not held back by them
export function cleanLook(def: ThemeDef, look: ThemeLook): ThemeLook {
  const base = presetOf(def, look.preset)?.tokens ?? {}
  const tokens: Record<string, string | number> = {}
  for (const k of OWNER_TOKENS) {
    const v = look.tokens?.[k]
    if (v === undefined || v === '' || String(v).toLowerCase() === String(base[k] ?? '').toLowerCase()) continue
    tokens[k] = typeof v === 'string' ? v.toLowerCase() : v
  }
  const out: ThemeLook = { theme: look.theme, version: look.version ?? '', preset: look.preset, settings: { ...(look.settings ?? {}) }, sections: look.sections ?? [] }
  if (Object.keys(tokens).length) out.tokens = tokens
  return out
}

// sameLook says whether two looks show the same page
export function sameLook(a: ThemeLook | null | undefined, b: ThemeLook | null | undefined): boolean {
  const norm = (l: ThemeLook | null | undefined) => l && JSON.stringify({
    theme: l.theme, version: l.version || '', preset: l.preset,
    settings: Object.fromEntries(Object.entries(l.settings ?? {}).sort()), sections: l.sections ?? [],
    tokens: Object.fromEntries(Object.entries(l.tokens ?? {}).sort()),
  })
  return norm(a) === norm(b)
}

// LookChange is one thing that changed between two published looks; the page
// says it in words (tm.chg.*)
export type LookChange =
  | { kind: 'first' }
  | { kind: 'theme'; theme: string; version: string }
  | { kind: 'preset'; preset: string }
  | { kind: 'token'; token: OwnerToken; value: string | number | null }
  | { kind: 'setting'; id: string; value: string }

// lookChanges is what changed from prev to next (prev null: the first one)
export function lookChanges(prev: ThemeLook | null, next: ThemeLook): LookChange[] {
  if (!prev) return [{ kind: 'first' }]
  if (prev.theme !== next.theme) return [{ kind: 'theme', theme: next.theme, version: next.version }]
  const out: LookChange[] = []
  if (prev.preset !== next.preset) out.push({ kind: 'preset', preset: next.preset })
  for (const k of OWNER_TOKENS) {
    const a = prev.tokens?.[k], b = next.tokens?.[k]
    if (String(a ?? '') !== String(b ?? '')) out.push({ kind: 'token', token: k, value: b ?? null })
  }
  const ids = [...new Set([...Object.keys(prev.settings ?? {}), ...Object.keys(next.settings ?? {})])].sort()
  for (const id of ids) {
    const a = prev.settings?.[id], b = next.settings?.[id]
    if (String(a ?? '') !== String(b ?? '') && b !== undefined) out.push({ kind: 'setting', id, value: String(b) })
  }
  return out
}

// Steps keeps the looks the owner went through, for undo and redo.
export class Steps {
  private list: string[] = []
  private at = -1
  private max: number
  constructor(max = 50) { this.max = max }
  // push a look the owner made (the same as now is not a step)
  push(look: ThemeLook) {
    const s = JSON.stringify(look)
    if (this.list[this.at] === s) return
    this.list = this.list.slice(0, this.at + 1)
    this.list.push(s)
    if (this.list.length > this.max) this.list.shift()
    this.at = this.list.length - 1
  }
  get canUndo() { return this.at > 0 }
  get canRedo() { return this.at < this.list.length - 1 }
  undo(): ThemeLook | null { return this.canUndo ? JSON.parse(this.list[--this.at]) : null }
  redo(): ThemeLook | null { return this.canRedo ? JSON.parse(this.list[++this.at]) : null }
}
