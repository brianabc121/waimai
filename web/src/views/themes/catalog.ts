// What the owner's pages know of each template from its own files
// (docs/STORE_THEME_API.md §6): its name and one-line summary, its colour
// schemes' names, the names of its settings and their choices (strings.json,
// <key>.set.<id>[.<option>]) and its screenshot. The platform's list of what
// may be picked (GET …/themes) says which of them are offered.
import { reactive } from 'vue'
import { ApiError, get } from '../../api'
import { locale, t } from '../../i18n'
import type { Channel } from '../../types'
import { OWNER_TOKENS, settingSaid, type LookChange, type OwnerToken } from './themeLook'
import './themeStrings'

type Words = Partial<Record<string, string>>
interface Manifest { key: string; name: Words; summary: Words; author: string; fit: string[]; channels: string[]
  owner_tokens?: Partial<Record<Channel, OwnerToken[]>> }
interface PresetFile { key: string; name: Words; tokens: Record<string, string | number> }

const manifests = import.meta.glob<Manifest>('../../themes/*/theme.json', { eager: true, import: 'default' })
const presets = import.meta.glob<PresetFile>('../../themes/*/presets/*.json', { eager: true, import: 'default' })
const strings = import.meta.glob<Record<string, Words>>('../../themes/*/strings.json', { eager: true, import: 'default' })
const shots = import.meta.glob<string>('../../themes/*/screenshot.webp', { eager: true, import: 'default', query: '?url' })

const folder = (path: string) => path.split('/')[3] // ../../themes/<key>/…
const byKey = <T>(files: Record<string, T>) => Object.fromEntries(Object.entries(files).map(([p, v]) => [folder(p), v]))
const manifestOf = byKey(manifests)
const stringsOf = byKey(strings)
const shotOf = byKey(shots)

// words picks the owner's language from a template's {zh, en, …}: English
// when the template has none in it, Chinese for traditional Chinese without one
export function words(w: Words | undefined, fallback = ''): string {
  if (!w) return fallback
  const l = locale.value
  return w[l] ?? (l === 'zh-Hant' ? w.zh : undefined) ?? w.en ?? w.zh ?? fallback
}

export const themeName = (key: string) => words(manifestOf[key]?.name, key)
export const themeSummary = (key: string) => words(manifestOf[key]?.summary)
export const themeShot = (key: string): string => shotOf[key] ?? ''
export const themeAuthor = (key: string) => manifestOf[key]?.author ?? ''
// official: made by the platform (the market's 官方 tag)
export const themeOfficial = (key: string) => themeAuthor(key) === '河马官方'
// what a search in the market looks through
export const themeText = (key: string) => [key, themeName(key), themeSummary(key)].join(' ')
// ownerTokens are the owner's changes a template's page takes on a channel
// (theme.json owner_tokens; left out: all five): only these are offered
export const ownerTokens = (key: string, channel: Channel): OwnerToken[] => manifestOf[key]?.owner_tokens?.[channel] ?? [...OWNER_TOKENS]
// takesColours: the colour scheme shows on the channel's page
export const takesColours = (key: string, channel: Channel) => ownerTokens(key, channel).some(k => k === 'brand' || k === 'accent')
// schemeName is the colour scheme as the owner sees it on a channel
export const schemeName = (key: string, preset: string, channel: Channel) => takesColours(key, channel) ? presetName(key, preset) : t('tm.card.own_colours')
export function presetName(theme: string, preset: string): string {
  const f = Object.entries(presets).find(([p]) => folder(p) === theme && p.endsWith(`/${preset}.json`))?.[1]
  return f ? words(f.name, preset) : words(platformName(theme, preset), preset)
}
// the names of the schemes the platform added (§17.15) are not in the
// template's files: read once, when one is first asked for
const platformNames = reactive<Record<string, Words>>({})
let platformAsked = false
function platformName(theme: string, preset: string): Words | undefined {
  const w = platformNames[`${theme}/${preset}`]
  if (!w && !platformAsked && typeof window !== 'undefined') {
    platformAsked = true
    get<{ presets: { theme: string; key: string; name: Words }[] }>('/theme-presets')
      .then(r => { for (const p of r.presets) platformNames[`${p.theme}/${p.key}`] = p.name })
      .catch(() => { /* the key, then */ })
  }
  return w
}
// learnPresets keeps the names of the platform's schemes a list brought,
// and what kind each of the templates' page settings is (for changeText)
const settingTypes: Record<string, string> = {}
export function learnPresets(list: { key: string; presets: { key: string; name?: Words }[]; settings?: { id: string; type: string }[] }[]) {
  for (const d of list) {
    for (const p of d.presets) if (p.name) platformNames[`${d.key}/${p.key}`] = p.name
    for (const s of d.settings ?? []) settingTypes[`${d.key}/${s.id}`] = s.type
  }
}

// a setting's name and a choice's, from the template's strings.json
export const settingName = (theme: string, id: string) => words(stringsOf[theme]?.[`${theme}.set.${id}`], id)
export const optionName = (theme: string, id: string, opt: string) => words(stringsOf[theme]?.[`${theme}.set.${id}.${opt}`], opt)
// a kind of block's name, its settings' and their choices' (<key>.sec.<type>[.<id>[.<option>]])
export const sectionName = (theme: string, type: string) => words(stringsOf[theme]?.[`${theme}.sec.${type}`], type)
export const sectionSettingName = (theme: string, type: string, id: string) => words(stringsOf[theme]?.[`${theme}.sec.${type}.${id}`], id)
export const sectionOptionName = (theme: string, type: string, id: string, opt: string) =>
  words(stringsOf[theme]?.[`${theme}.sec.${type}.${id}.${opt}`], opt)
// blockName is one block as the owner sees it: the second of a kind is "… 2"
export function blockName(theme: string, type: string, id: string): string {
  const n = /-(\d+)$/.exec(id)?.[1]
  return n ? `${sectionName(theme, type)} ${n}` : sectionName(theme, type)
}

// tokenValue says an owner's token in words: a font or spacing by its name,
// corners in pixels, a colour as it is
export function tokenValue(k: OwnerToken, v: string | number): string {
  if (k === 'font') return t('tm.font.' + v)
  if (k === 'density') return t('tm.density.' + v)
  if (k === 'radius') return `${v}px`
  return String(v)
}

// a page setting's value in words, by the kind of setting it is (review
// 21f1e0c F16-15: a switch read "true", goods "12,15,18", words in full)
function settingValue(theme: string, id: string, v: unknown): string {
  const said = settingSaid(settingTypes[`${theme}/${id}`], v)
  switch (said.as) {
    case 'option': return optionName(theme, id, said.value)
    case 'on': case 'off': case 'picked': case 'unpicked': case 'own_words': return t('tm.chg.v_' + said.as)
    case 'goods': return t('tm.chg.v_goods', { n: said.n })
    case 'number': return String(said.n)
    case 'words': return said.text
  }
}

// changeText says one change of a look (themeLook.lookChanges) in words
export function changeText(c: LookChange, theme: string): string {
  switch (c.kind) {
    case 'first': return t('tm.chg.first')
    case 'theme': return t('tm.chg.theme', { name: themeName(c.theme), version: c.version })
    case 'preset': return t('tm.chg.preset', { name: presetName(theme, c.preset) })
    case 'token': return c.value === null ? t('tm.chg.token_back', { name: t('tm.tok.' + c.token) })
      : t('tm.chg.token', { name: t('tm.tok.' + c.token), value: tokenValue(c.token, c.value) })
    case 'version': return t('tm.chg.version', { version: c.version })
    case 'setting': return t('tm.chg.setting', { name: settingName(theme, c.id), value: settingValue(theme, c.id, c.value) })
    case 'section': return t('tm.chg.sec_' + c.what, { name: blockName(theme, c.type, c.id) })
    case 'order': return t('tm.chg.order')
  }
}
export const changesText = (cs: LookChange[], theme: string) =>
  cs.length ? cs.map(c => changeText(c, theme)).join(t('tm.chg.sep')) : t('tm.chg.none')

// an error of the owner's pages in words: a look the head office locks says
// so, one the platform has no more too (review bea0966 B38…B36-12)
const SAID = ['HQ_SETTING', 'THEME_PRESET_GONE', 'THEME_GONE', 'THEME_CLOSED', 'THEME_KIND', 'NO_DRAFT']
export const themeErr = (e: unknown): string => e instanceof ApiError && SAID.includes(e.code) ? t('tm.e.' + e.code) : (e as Error).message
