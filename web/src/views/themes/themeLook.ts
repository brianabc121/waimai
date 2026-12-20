// The owner's look of a channel, worked on in the template editor
// (docs/STORE_THEME_DESIGN.md §7.3): what the page is painted with, what
// changed between two looks (the history), and undo / redo. No Vue here, so
// tests/themelook.test.mjs runs it as it is.
import type { Channel, StoreTheme, ThemeDef, ThemeLook, ThemeSection, ThemeSectionDef, ThemeSetting } from '../../types'

// the tokens the owner may change on top of a colour scheme (Q15)
export const OWNER_TOKENS = ['brand', 'accent', 'font', 'radius', 'density'] as const
// a setting holding the store's own things (its goods, a category, a
// picture): under a head office's locked look, the store's to pick still
// (store_themes_hq.go themePick)
export const isPick = (s: ThemeSetting) => s.type === 'items' || s.type === 'category' || s.type === 'media'
export type OwnerToken = typeof OWNER_TOKENS[number]
export const DENSITIES = ['compact', 'normal', 'airy'] as const
// the corners the owner may pick, as the colour schemes have them
export const MAX_RADIUS = 32

const presetOf = (def: ThemeDef, key: string) => def.presets.find(p => p.key === key) ?? def.presets[0]

// the setting's value for a channel when the owner has not picked one
export function settingDefault(def: ThemeDef, id: string, channel: Channel): unknown {
  const s = def.settings.find(x => x.id === id)
  return s ? defaultOf(s, channel) : ''
}
export const defaultOf = (s: ThemeSetting, channel: Channel): unknown => {
  const v = s.channel_default?.[channel] ?? s.default
  return Array.isArray(v) ? [...v] : v
}
// settingsWith are a page's or a block's settings: the owner's, the rest
// their defaults, none the template does not have
function settingsWith(defs: ThemeSetting[], given: Record<string, unknown> | undefined, channel: Channel): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const s of defs) out[s.id] = given && s.id in given ? given[s.id] : defaultOf(s, channel)
  return out
}

// ---- blocks (theme.json sections; the server's normalizeSections) ----

const kindsOf = (def: ThemeDef): ThemeSectionDef[] => def.sections ?? []
export const sectionDef = (def: ThemeDef, type: string) => kindsOf(def).find(k => k.type === type) ?? null
// how many of a kind the page may have (1 when the template says nothing)
export const maxOf = (k: ThemeSectionDef) => Math.max(1, k.max || 1)
// freeSectionId names another block of a kind: the kind, then kind-2, kind-3…
export function freeSectionId(have: ThemeSection[], type: string): string {
  for (let n = 1; ; n++) {
    const id = n > 1 ? `${type}-${n}` : type
    if (!have.some(s => s.id === id)) return id
  }
}
// newSection is one more block of a kind, on, with its defaults
export function newSection(def: ThemeDef, have: ThemeSection[], type: string, channel: Channel): ThemeSection {
  return { id: freeSectionId(have, type), type, off: false, settings: settingsWith(sectionDef(def, type)?.settings ?? [], undefined, channel) }
}
// fullSections are the page's blocks as the owner arranges them: none yet
// is the template's start (its page's blocks on, the other kinds off); kinds
// it does not have are dropped; kinds left out are put in at the end, off
// (on when the page needs them); each block with all its settings
export function fullSections(def: ThemeDef, look: ThemeLook, channel: Channel): ThemeSection[] {
  const kinds = kindsOf(def)
  if (!kinds.length) return []
  const out: ThemeSection[] = []
  const given = look.sections ?? []
  if (!given.length) {
    for (const type of def.home ?? []) if (sectionDef(def, type)) out.push(newSection(def, out, type, channel))
  }
  for (const s of given) {
    const k = sectionDef(def, s.type)
    if (!k || out.filter(o => o.type === s.type).length >= maxOf(k)) continue
    const id = s.id && !out.some(o => o.id === s.id) ? s.id : freeSectionId(out, s.type)
    out.push({ id, type: s.type, off: !!s.off && !k.required, settings: settingsWith(k.settings, s.settings, channel) })
  }
  for (const k of kinds) {
    if (!out.some(o => o.type === k.type)) out.push({ ...newSection(def, out, k.type, channel), off: !k.required })
  }
  return out
}

// tokensOf is what the page is painted with: the scheme's tokens with the
// owner's changes on top (as the server's guestTheme does)
export function tokensOf(def: ThemeDef, look: ThemeLook): Record<string, string | number> {
  return { ...(presetOf(def, look.preset)?.tokens ?? {}), ...(look.tokens ?? {}) }
}

// storeThemeOf is the look as a guest's page gets it, for the preview frame
export function storeThemeOf(def: ThemeDef, look: ThemeLook, channel: Channel): StoreTheme {
  return { key: def.key, version: look.version || def.version, preset: presetOf(def, look.preset)?.key ?? '', tokens: tokensOf(def, look),
    settings: settingsWith(def.settings, look.settings, channel), sections: fullSections(def, look, channel) }
}

// cleanLook is the look to save: the scheme's own values are not kept as
// changes, so picking another scheme is not held back by them; the blocks
// all there (fullSections), so a look and the server's copy of it compare
export function cleanLook(def: ThemeDef, look: ThemeLook, channel: Channel = 'delivery'): ThemeLook {
  const base = presetOf(def, look.preset)?.tokens ?? {}
  const tokens: Record<string, string | number> = {}
  for (const k of OWNER_TOKENS) {
    const v = look.tokens?.[k]
    if (v === undefined || v === '' || String(v).toLowerCase() === String(base[k] ?? '').toLowerCase()) continue
    tokens[k] = typeof v === 'string' ? v.toLowerCase() : v
  }
  const out: ThemeLook = { theme: look.theme, version: look.version ?? '', preset: look.preset, settings: { ...(look.settings ?? {}) }, sections: fullSections(def, look, channel) }
  if (Object.keys(tokens).length) out.tokens = tokens
  return out
}

// sameLook says whether two looks show the same page
const sorted = (o: Record<string, unknown> | undefined) => Object.fromEntries(Object.entries(o ?? {}).sort(([a], [b]) => a < b ? -1 : a > b ? 1 : 0))
export function sameLook(a: ThemeLook | null | undefined, b: ThemeLook | null | undefined): boolean {
  const norm = (l: ThemeLook | null | undefined) => l && JSON.stringify({
    theme: l.theme, version: l.version || '', preset: l.preset,
    settings: sorted(l.settings), sections: (l.sections ?? []).map(s => ({ id: s.id, type: s.type, off: !!s.off, settings: sorted(s.settings) })),
    tokens: sorted(l.tokens),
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
  // a block: put in, taken out, turned on or off, set up otherwise; or the blocks put in another order
  | { kind: 'section'; what: 'add' | 'remove' | 'on' | 'off' | 'set'; type: string; id: string }
  | { kind: 'order' }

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
  return [...out, ...sectionChanges(prev.sections ?? [], next.sections ?? [])]
}

// sectionChanges is what changed in the blocks (an empty list is the
// template's start, and changes nothing said here)
function sectionChanges(prev: ThemeSection[], next: ThemeSection[]): LookChange[] {
  if (!prev.length || !next.length) return []
  const out: LookChange[] = []
  const was = new Map(prev.map(s => [s.id, s]))
  for (const s of next) {
    const p = was.get(s.id)
    if (!p) { out.push({ kind: 'section', what: 'add', type: s.type, id: s.id }); continue }
    if (!!p.off !== !!s.off) out.push({ kind: 'section', what: s.off ? 'off' : 'on', type: s.type, id: s.id })
    else if (JSON.stringify(sorted(p.settings)) !== JSON.stringify(sorted(s.settings))) out.push({ kind: 'section', what: 'set', type: s.type, id: s.id })
  }
  for (const p of prev) if (!next.some(s => s.id === p.id)) out.push({ kind: 'section', what: 'remove', type: p.type, id: p.id })
  const kept = (l: ThemeSection[], other: ThemeSection[]) => l.filter(s => other.some(o => o.id === s.id)).map(s => s.id).join()
  if (kept(prev, next) !== kept(next, prev)) out.push({ kind: 'order' })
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
