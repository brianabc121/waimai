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

// tidy is a setting's value as the server keeps it (store_themes_sections.go
// ThemeSetting.check): words without the spaces around them and with plain
// line ends. Left as typed, a look with "Welcome " never compared equal to
// the published "Welcome", and the editor never said it was live (F16-4).
function tidy(s: ThemeSetting | undefined, v: unknown): unknown {
  return s && (s.type === 'text' || s.type === 'textarea') && typeof v === 'string' ? v.replace(/\r\n/g, '\n').trim() : v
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
    // a colour in small letters; a font group is kept as the template names
    // it, which the server compares letter for letter (review 21f1e0c F16-16)
    tokens[k] = typeof v === 'string' && (k === 'brand' || k === 'accent') ? v.toLowerCase() : v
  }
  // the page's settings the template still has: one it dropped is refused by
  // the server, and nothing in the editor could take it out (F16-19)
  const settings: Record<string, unknown> = {}
  for (const s of def.settings) if (look.settings && s.id in look.settings) settings[s.id] = tidy(s, look.settings[s.id])
  const sections = fullSections(def, look, channel).map(b => {
    const k = sectionDef(def, b.type)
    return k ? { ...b, settings: Object.fromEntries(Object.entries(b.settings ?? {}).map(([id, v]) => [id, tidy(k.settings.find(s => s.id === id), v)])) } : b
  })
  const out: ThemeLook = { theme: look.theme, version: look.version ?? '', preset: look.preset, settings, sections }
  if (Object.keys(tokens).length) out.tokens = tokens
  return out
}

// filledLook is a look with every page setting of the template: one put in
// the template after the look was kept is at its default, as the server
// fills it in when it keeps a draft (normalizeSettings). Two looks are
// compared, and what changed between them said, only so: a draft put back by
// hand to what guests see never compared equal to it, and the new setting
// was listed as a change the owner had not made (review d70f746 F15+F16-15).
// (the blocks have theirs from fullSections)
export function filledLook(def: ThemeDef, look: ThemeLook, channel: Channel = 'delivery'): ThemeLook {
  // in the template's own order, as cleanLook writes them: the steps of undo
  // and redo compare looks as they are written, and one filled at the end
  // was another look (review bea0966 F15+F16-4). One the template does not
  // have stays, after its own: the draft the server still has with it is not
  // the look without it, and has to be written anew before it can be
  // published (review 1184f67 F15-1)
  const settings = settingsWith(def.settings, look.settings, channel)
  for (const [k, v] of Object.entries(look.settings ?? {})) if (!(k in settings)) settings[k] = v
  return { ...look, settings }
}

// typedHex is a colour as the owner typed it, as the look keeps it
// (#rrggbb, small letters): "#abc" and either without the "#" are taken too;
// null for anything else
export function typedHex(typed: string): string | null {
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(typed.trim())
  if (!m) return null
  const h = m[1].toLowerCase()
  return '#' + (h.length === 3 ? [...h].map(c => c + c).join('') : h)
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
  // the same template in another version, with nothing else to say
  | { kind: 'version'; version: string }
  | { kind: 'preset'; preset: string }
  | { kind: 'token'; token: OwnerToken; value: string | number | null }
  | { kind: 'setting'; id: string; value: unknown }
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
    if (String(a ?? '') !== String(b ?? '') && b !== undefined) out.push({ kind: 'setting', id, value: b })
  }
  out.push(...sectionChanges(prev.sections ?? [], next.sections ?? []))
  // only the version went up: said, and not "no changes" (review 21f1e0c F16-15)
  if (!out.length && (prev.version || '') !== (next.version || '') && next.version) out.push({ kind: 'version', version: next.version })
  return out
}

// SettingSaid is a setting's value as the history says it: by the kind of
// thing it is (a choice by its name, on or off, how many goods, words cut
// short), not the value as stored ("true", "12,15,18", a whole paragraph)
export type SettingSaid =
  | { as: 'option'; value: string }
  | { as: 'on' } | { as: 'off' }
  | { as: 'goods'; n: number }
  | { as: 'number'; n: number }
  | { as: 'picked' } | { as: 'unpicked' }
  | { as: 'words'; text: string } | { as: 'own_words' }
const SAID_WORDS = 20
// type: the setting's (theme.json), when the template is known; else the value says
export function settingSaid(type: string | undefined, v: unknown): SettingSaid {
  if (type === 'toggle' || typeof v === 'boolean') return v ? { as: 'on' } : { as: 'off' }
  if (type === 'items' || Array.isArray(v)) return { as: 'goods', n: Array.isArray(v) ? v.length : 0 }
  if (type === 'category' || type === 'media') return Number(v) > 0 ? { as: 'picked' } : { as: 'unpicked' }
  if (type === 'number' || typeof v === 'number') return { as: 'number', n: Number(v) || 0 }
  const s = String(v ?? '')
  if (type === 'text' || type === 'textarea') {
    const one = s.replace(/\s+/g, ' ').trim()
    if (!one) return { as: 'own_words' }
    const letters = [...one]
    return { as: 'words', text: letters.length > SAID_WORDS ? letters.slice(0, SAID_WORDS).join('') + '…' : one }
  }
  return { as: 'option', value: s }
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
  // isAt: the look is the step the owner is at (nothing new to keep)
  isAt(look: ThemeLook) { return this.list[this.at] === JSON.stringify(look) }
  get canUndo() { return this.at > 0 }
  get canRedo() { return this.at < this.list.length - 1 }
  undo(): ThemeLook | null { return this.canUndo ? JSON.parse(this.list[--this.at]) : null }
  redo(): ThemeLook | null { return this.canRedo ? JSON.parse(this.list[++this.at]) : null }
}
