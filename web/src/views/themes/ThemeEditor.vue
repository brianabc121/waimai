<script setup lang="ts">
// Designing one channel's look (docs/STORE_THEME_DESIGN.md §7.3, mockup 05):
// on the left the colour scheme, the owner's colours on top of it, the font,
// corners and spacing, and the template's own settings; on the right the
// store's real page in a frame, changed as the owner changes things (it is
// sent each look by postMessage, StoreShell / TableShell take it). Changes
// are kept as a draft by themselves; guests see nothing until "Publish",
// which first runs the check (§7.4): colours too close stop it, what the
// store has less of than the template is made for is only said. Three tabs
// (mockup 05): 整体 the colours and the page's settings; 区块 the blocks
// (SectionsPanel), the one open shown in the preview and a click on one in
// the preview opening it; 文字 the owner's words (WordsPanel). A look the
// chain's head office locks (ChannelTheme.hq, §17.9) keeps all that; the
// store picks only the goods, category and pictures in it.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, get, lastWord, post, put } from '../../api'
import { locale, t, whenText } from '../../i18n'
import { serverNow } from '../../serverClock'
import { currentRole, session } from '../../session'
import type { Channel, ChannelTheme, Storefront, ThemeCheck, ThemeDef, ThemeFinding, ThemeLook, ThemePreview, ThemeSection } from '../../types'
import { blockName, learnPresets, optionName, ownerTokens, presetName, schemeName, settingName, themeErr, themeName, tokenValue } from './catalog'
import { offeredPresets } from './market'
import { devicesFor, firstDevice, type Device } from './frame'
import ThemeFrame from './ThemeFrame.vue'
import ThemeQr from './ThemeQr.vue'
import SectionsPanel from './SectionsPanel.vue'
import SettingField from './SettingField.vue'
import { stockOf, type Stock } from './stock'
import { cleanLook, DENSITIES, filledLook, fullSections, isPick, MAX_RADIUS, sameLook, settingDefault, Steps, storeThemeOf, tokensOf, typedHex, type OwnerToken } from './themeLook'
import WordsPanel from './WordsPanel.vue'

const props = defineProps<{ channel: Channel }>()
const route = useRoute()
const bid = session.branchId!
const brand = Number(route.query.brand) || 0
const brandQ = brand ? `?brand=${brand}` : ''
const base = `/merchant/branches/${bid}/themes/${props.channel}`

const ct = ref<ChannelTheme | null>(null)
const themes = ref<ThemeDef[]>([])
const look = ref<ThemeLook | null>(null)
// the draft as the server has it (null: none)
const draft = ref<ThemeLook | null>(null)
const def = computed(() => themes.value.find(d => d.key === look.value?.theme) ?? null)
const defOf = (key: string) => themes.value.find(d => d.key === key) ?? null
const error = ref('')
const notice = ref('')
const saving = ref(false)
const savedAt = ref('')
const check = ref<ThemeCheck | null>(null)
const clone = <T,>(v: T): T => JSON.parse(JSON.stringify(v))
// own is the look to keep: the scheme's own values and what the template's
// page does not take here (theme.json owner_tokens) left out
function own(d: ThemeDef, l: ThemeLook): ThemeLook {
  const c = filledLook(d, cleanLook(d, l, props.channel), props.channel)
  const keep = ownerTokens(l.theme, props.channel)
  for (const k of Object.keys(c.tokens ?? {})) if (!keep.includes(k as OwnerToken)) delete c.tokens![k]
  if (c.tokens && !Object.keys(c.tokens).length) delete c.tokens
  return c
}
const clean = () => own(def.value!, look.value!)
const published = computed(() => {
  const p = ct.value?.published, d = p && defOf(p.theme)
  return p && d ? own(d, p) : null
})
const live = computed(() => !!look.value && !!def.value && sameLook(clean(), published.value))

// ---- loading ----
let ready = false
async function load() {
  const r = await get<{ channels: ChannelTheme[]; themes: ThemeDef[] }>(`/merchant/branches/${bid}/themes${brandQ}`)
  themes.value = r.themes
  learnPresets(r.themes)
  ct.value = r.channels.find(c => c.channel === props.channel) ?? null
  const kept = ct.value?.draft, d = kept && defOf(kept.theme)
  draft.value = kept ? d ? filledLook(d, kept, props.channel) : kept : null
}
// take a look to work on: its blocks all there, in the owner's order
function take(l: ThemeLook) {
  const c = clone(l)
  const d = defOf(c.theme)
  if (d) c.sections = fullSections(d, c, props.channel)
  look.value = c
}
onMounted(async () => {
  window.addEventListener('pagehide', onHide)
  document.addEventListener('visibilitychange', onHidden)
  try {
    await load()
    // a way in the store (or the brand) has no page for: said (review 21f1e0c F16-11)
    if (!ct.value) { error.value = t('tm.ed.no_channel', { channel: title.value }); return }
    take(ct.value.draft ?? ct.value.published)
    if (!def.value) { error.value = t('tm.ed.gone'); return }
    steps.push(clean()); syncSteps()
    // only once the look just taken has been seen by its watcher: it is not a
    // change of the owner's, and the draft is not written again for it (F16-12)
    await nextTick()
    ready = true
    void runCheck()
  } catch (e) { error.value = themeErr(e); return }
  // each by itself: what the owner picks from does not wait for the preview,
  // nor is it lost with it (F16-21)
  void loadStock()
  if (await openPreview() && !stock.value) void loadStock()
})

// ---- the draft keeps itself ----
let timer = 0
let chain: Promise<void> = Promise.resolve()
// the last save did not reach the server (the banner says why)
let saveFailed = false
watch(look, () => {
  if (!ready) return
  syncSteps()
  window.clearTimeout(timer)
  timer = window.setTimeout(() => { void flush() }, 700)
}, { deep: true })
// flush saves what is on the screen now (one save after another); false when
// the server does not have it.
function flush(): Promise<boolean> {
  window.clearTimeout(timer); timer = 0
  const run = chain.then(save)
  chain = run.then(() => {}, () => {})
  return run
}
async function save(): Promise<boolean> {
  if (!look.value || !def.value) return true
  const l = clean()
  steps.push(l); syncSteps()
  if (draft.value ? sameLook(l, draft.value) : sameLook(l, published.value)) {
    // what did not save is no longer what is wanted: its banner goes (F16-22)
    if (saveFailed) { saveFailed = false; error.value = '' }
    return true
  }
  saving.value = true
  let ok = true
  try {
    const none = sameLook(l, published.value)
    if (none) await post(`${base}/discard${brandQ}`)
    else await put(base + brandQ, l)
    draft.value = none ? null : l
    savedAt.value = new Date().toISOString()
    error.value = ''
    saveFailed = false
  } catch (e) { error.value = themeErr(e); saveFailed = true; ok = false }
  saving.value = false
  void runCheck()
  return ok
}
async function runCheck() {
  if (!look.value || !def.value) return
  try { check.value = await post<ThemeCheck>(`${base}/check${brandQ}`, clean()) } catch { /* said when publishing */ }
}
// The tab closed, refreshed or put away with a change the server has not
// said it has: the change is sent as the page goes, at once. Not only one
// still waiting (F16-9): a save on its way is dropped by the browser with
// the page, what waits behind it is never sent, and one that failed was not
// tried again (review d70f746 F15+F16-8).
let last: ThemeLook | null = null
// dropping: the draft is being thrown away. What is on the screen is still
// that draft until the server has said so, and sent as the page goes it came
// back after it was thrown away (review bea0966 F15+F16-5); what goes then is
// the throwing away, whose own request goes with the page.
let dropping = false
function onHide() {
  if (!ready || !look.value || !def.value) return
  if (dropping) { void lastWord('POST', `${base}/discard${brandQ}`, {}).catch(() => { /* the page may still be there: its own request says */ }); return }
  const l = clean()
  if (!saving.value && sameLook(l, draft.value ?? published.value)) return
  // (a tab closed says so twice: put away, then gone)
  if (last && sameLook(l, last)) return
  window.clearTimeout(timer); timer = 0
  last = l
  void sendLast(l)
}
async function sendLast(l: ThemeLook) {
  const none = sameLook(l, published.value)
  try {
    await lastWord(none ? 'POST' : 'PUT', none ? `${base}/discard${brandQ}` : base + brandQ, none ? {} : l)
    draft.value = none ? null : l
    savedAt.value = new Date().toISOString()
  } catch { /* the page may still be there: tried again below, and said there */ }
  last = null
  // only put away: whatever the server has by now is made what is on the screen
  void flush()
}
function onHidden() { if (document.visibilityState === 'hidden') onHide() }
let gone = false
onBeforeUnmount(() => {
  gone = true
  window.removeEventListener('pagehide', onHide)
  document.removeEventListener('visibilitychange', onHidden)
  window.clearTimeout(renew)
  if (timer || saveFailed) void flush()
})

// ---- undo and redo ----
const steps = new Steps()
const may = reactive({ undo: false, redo: false })
// a change not yet kept as a step counts as one: it can be undone at once
function syncSteps() {
  const kept = !look.value || !def.value || steps.isAt(clean())
  may.undo = steps.canUndo || !kept
  may.redo = steps.canRedo && kept
}
function stepTo(l: ThemeLook | null) { if (l) { take(l); syncSteps() } }
// The look on the screen is kept as a step first: a change undone within the
// wait before it saves went back two steps, and could not be had again (F16-2).
function keepStep() { if (look.value && def.value) steps.push(clean()) }
function undo() { keepStep(); stepTo(steps.undo()) }
function redo() { keepStep(); stepTo(steps.redo()) }

// ---- the preview beside (sent each look as it changes) ----
const devices = computed(() => devicesFor(props.channel))
const device = ref<Device>(firstDevice(props.channel))
const preview = ref<ThemePreview | null>(null)
const frameTheme = computed(() => def.value && look.value ? storeThemeOf(def.value, look.value, props.channel) : null)
// The link the frame opens works for an hour. A new one is asked for a
// little before that and the frame opens it: an old one left the page in
// the frame deaf to every change once it read the store again (F16-20). By
// the server's clock: a computer an hour fast had a new link, and the frame
// loaded again, every minute (review d70f746 F15+F16-9). One
// that could not be had is said, with a button to try again (F16-21).
const previewFailed = ref(false)
let renew = 0
let renewTries = 0
async function openPreview(): Promise<boolean> {
  window.clearTimeout(renew)
  if (!look.value || !def.value) return false
  try {
    const p = await post<ThemePreview>(`${base}/preview${brandQ}`, clean())
    // the owner left meanwhile: no frame to open it, and none to ask again
    // for (a clock set here went on for as long as the tab was open; review
    // d70f746 F15+F16-14)
    if (gone) return false
    preview.value = p
    previewFailed.value = false
    renewTries = 0
    renew = window.setTimeout(() => { void openPreview() }, Math.max(60_000, Date.parse(p.expires_at) - serverNow() - 5 * 60_000))
    return true
  } catch (e) {
    if (gone) return false
    // a link still in the frame: asked for again by itself a few times
    if (preview.value && renewTries++ < 5) renew = window.setTimeout(() => { void openPreview() }, 60_000)
    else { previewFailed.value = true; error.value = themeErr(e) }
    return false
  }
}
async function retryPreview() {
  error.value = ''
  if (await openPreview() && !stock.value) void loadStock()
}

// ---- tabs: the whole page, the blocks, the words ----
const tab = ref<'whole' | 'blocks' | 'words'>('whole')
const hasBlocks = computed(() => !!def.value?.sections?.length)
const wordy = (type: string) => type === 'text' || type === 'textarea'
// the head office locks this look: only the store's picks are its own
const locked = computed(() => ct.value?.hq === 'lock')
const hasWords = computed(() => !locked.value && !!def.value && (def.value.settings.some(s => wordy(s.type)) || (def.value.sections ?? []).some(k => k.settings.some(s => wordy(s.type)))))
// the block open on the left, shown in the preview
const selected = ref('')
const focus = computed(() => {
  const s = tab.value !== 'whole' && look.value?.sections.find(x => x.id === selected.value)
  return s && !s.off ? { id: s.id, label: blockName(look.value!.theme, s.type, s.id) } : null
})
function setSections(l: ThemeSection[]) { look.value!.sections = l }
function setBlockSetting(i: number, id: string, v: unknown) {
  const l = look.value!.sections.map(s => ({ ...s }))
  l[i].settings = { ...(l[i].settings ?? {}), [id]: v }
  look.value!.sections = l
}
// a block clicked in the preview opens on the left
function picked(id: string) {
  if (!look.value?.sections.some(s => s.id === id)) return
  tab.value = 'blocks'
  selected.value = id
  void nextTick(() => document.querySelector(`[data-block="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
}
// what the owner may pick for a block: what the page has (stock.ts)
const stock = ref<Stock | null>(null)
async function loadStock() {
  if (!hasBlocks.value && !def.value?.settings.some(isPick)) return
  // the page's address: the preview link's, or the store's own (a brand's
  // page has its own, which only the link says)
  const slug = preview.value?.slug ?? (brand ? '' : currentRole()?.slug ?? '')
  if (!slug) return
  const dine = props.channel === 'delivery' ? '' : `&service=dine_in`
  try { stock.value = stockOf(await get<Storefront>(`/stores/${slug}?channel=${props.channel}${dine}&lang=${locale.value}`), props.channel) } catch { /* the pickers stay empty */ }
}
// the words' languages window: this page's (a brand's page its own, filled once it is published)
const wordsScope = computed(() => `theme/${props.channel}` + (brand ? `/${brand}` : ''))

// ---- the owner's changes ----
const tokens = computed(() => def.value && look.value ? tokensOf(def.value, look.value) : {})
const scheme = computed(() => def.value?.presets.find(p => p.key === look.value?.preset)?.tokens ?? {})
const changed = (k: OwnerToken) => {
  const v = look.value?.tokens?.[k]
  return v !== undefined && String(v).toLowerCase() !== String(scheme.value[k] ?? '').toLowerCase()
}
function setToken(k: OwnerToken, v: string | number) { look.value!.tokens = { ...(look.value!.tokens ?? {}), [k]: v } }
function resetToken(k: OwnerToken) {
  const rest = { ...(look.value!.tokens ?? {}) }
  delete rest[k]
  look.value!.tokens = rest
}
// another scheme starts from its own colours; the font, corners and spacing stay
function pickPreset(key: string) {
  const rest = { ...(look.value!.tokens ?? {}) }
  delete rest.brand; delete rest.accent
  look.value!.preset = key
  look.value!.tokens = rest
}
function typedColour(k: OwnerToken, e: Event) {
  const el = e.target as HTMLInputElement
  const v = typedHex(el.value)
  if (v) setToken(k, v)
  // what is not a colour does not stay in the box as if it were taken: the
  // box says the colour in use again (review 21f1e0c F16-8)
  el.value = v ?? String(tokens.value[k] ?? '')
}
const settingOf = (id: string) => look.value?.settings?.[id] ?? settingDefault(def.value!, id, props.channel)
function setSetting(id: string, v: unknown) { look.value!.settings = { ...(look.value!.settings ?? {}), [id]: v } }
// what of the owner's changes this template's page takes here
const offered = computed(() => look.value ? ownerTokens(look.value.theme, props.channel) : [])
const takes = (k: OwnerToken) => offered.value.includes(k)
const colours = computed(() => (['brand', 'accent'] as OwnerToken[]).filter(takes))
const colourFindings = (k: OwnerToken) => (check.value?.findings ?? []).filter(f => f.rule === 'MB11' && f.token === k)

// ---- finding in words ----
const tokName = (k?: string) => k && ['brand', 'accent', 'bg', 'surface', 'on_brand'].includes(k) ? t('tm.tok.' + k) : k ?? ''
function badText(f: ThemeFinding) {
  return f.against === 'on_brand' ? t('tm.chk.bad_text', { token: tokName(f.token) }) : t('tm.chk.bad', { token: tokName(f.token), against: tokName(f.against) })
}
const detailText = (f: ThemeFinding) => t('tm.chk.detail', { token: tokName(f.token), colour: String(tokens.value[f.token ?? ''] ?? ''),
  against: tokName(f.against), ratio: f.ratio ?? 0, need: f.need ?? 0 })
const needText = (f: ThemeFinding) => t('tm.chk.' + f.what, { want: f.want ?? 0, have: f.have ?? 0 })

// ---- publish, discard, look on a phone ----
const dlg = reactive({ open: false, busy: false, check: null as ThemeCheck | null })
const colourBad = computed(() => (dlg.check?.findings ?? []).filter(f => f.rule === 'MB11'))
const needs = computed(() => (dlg.check?.findings ?? []).filter(f => f.rule === 'needs'))
async function askPublish() {
  Object.assign(dlg, { open: true, busy: true, check: null })
  notice.value = ''; error.value = ''
  try {
    // What the server publishes is its draft: the look on the screen has to
    // be that draft first. A save that failed was passed over, and an older
    // draft went live under "published" (review 21f1e0c F16-1).
    if (!(await flush())) dlg.open = false
    // put back by hand to what guests see: the draft is gone with it, and
    // there is nothing to publish (F16-18)
    else if (!draft.value && live.value) { dlg.open = false; notice.value = t('tm.ed.nothing') }
    else dlg.check = await post<ThemeCheck>(`${base}/check${brandQ}`, clean())
  } catch (e) { error.value = themeErr(e); dlg.open = false }
  dlg.busy = false
}
async function useSuggest(f: ThemeFinding) {
  if (!f.token || !f.suggest) return
  setToken(f.token as OwnerToken, f.suggest)
  await askPublish()
}
async function publish() {
  dlg.busy = true
  error.value = ''
  try {
    if (!(await flush())) { dlg.open = false; dlg.busy = false; return }
    await post(`${base}/publish${brandQ}`)
    dlg.open = false
    await load()
    notice.value = t('tm.ed.published')
  } catch (e) {
    if (e instanceof ApiError && e.code === 'THEME_CONTRAST' && dlg.check) dlg.check = { ...dlg.check, ok: false, findings: e.details as ThemeFinding[] }
    else {
      // no draft there any more: the next press keeps what is on the screen first
      if (e instanceof ApiError && e.code === 'NO_DRAFT') draft.value = null
      error.value = themeErr(e); dlg.open = false
    }
  }
  dlg.busy = false
}
async function discard() {
  if (!confirm(t('tm.ed.discard_q'))) return
  window.clearTimeout(timer); timer = 0
  error.value = ''; notice.value = ''
  dropping = true
  try {
    await chain
    let why: unknown = null
    try { await post(`${base}/discard${brandQ}`) } catch (e) { why = e }
    // thrown away and its answer lost on the way, or by what was sent as the
    // page was put away (onHide): the draft is gone all the same, and the page
    // went on as if it were there (review 1184f67 F15-2)
    await load()
    if (why && ct.value?.draft) throw why
    take(ct.value!.published)
    savedAt.value = ''
    saveFailed = false
    // what the check said of the draft's colours is not said of these (F16-6)
    void runCheck()
  } catch (e) { error.value = themeErr(e) } finally { dropping = false }
}
const qr = ref<ThemePreview | null>(null)
async function openQr() {
  error.value = ''
  try {
    await flush()
    qr.value = await post<ThemePreview>(`${base}/preview${brandQ}`, clean())
  } catch (e) { error.value = themeErr(e) }
}

const title = computed(() => t('ch.' + props.channel))
const status = computed(() => saving.value ? t('tm.ed.saving') : draft.value ? (savedAt.value ? t('tm.ed.saved', { time: whenText(savedAt.value) }) : t('tm.card.draft')) : t('tm.ed.clean'))
</script>

<template>
  <div class="page ted">
    <div class="ted-top">
      <router-link class="btn" to="/merchant/templates" data-test="back">‹ {{ t('tm.ed.back') }}</router-link>
      <h1 class="grow">{{ title }}<template v-if="look"> · {{ themeName(look.theme) }}</template></h1>
      <span v-if="look && def" class="tag">{{ def.version }} · {{ schemeName(look.theme, look.preset, channel) }}</span>
      <span class="tag" :class="draft ? 'warn' : 'ok'" data-test="draft-status">{{ status }}</span>
      <div class="row wrap" style="gap:6px">
        <div class="seg" role="group">
          <button v-for="d in devices" :key="d" :class="{ on: device === d }" :data-device="d" @click="device = d">{{ t('tm.ed.' + d) }}</button>
        </div>
         <button class="btn step" :disabled="!may.undo" :title="t('tm.ed.undo')" :aria-label="t('tm.ed.undo')" data-test="undo" @click="undo">↶</button>
         <button class="btn step" :disabled="!may.redo" :title="t('tm.ed.redo')" :aria-label="t('tm.ed.redo')" data-test="redo" @click="redo">↷</button>
        <button class="btn" :disabled="!look" data-test="qr" @click="openQr">{{ t('tm.ed.qr') }}</button>
        <button v-if="draft" class="btn" data-test="discard" @click="discard">{{ t('tm.ed.discard') }}</button>
        <button class="btn primary" :disabled="!look || (!draft && live)" data-test="publish" @click="askPublish">{{ t('tm.ed.publish') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" style="margin:12px 0">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="margin:12px 0" data-test="tpl-notice">{{ notice }}</div>

    <div v-if="look && def" class="ted-body">
      <div class="card ted-side stack">
        <div class="ox-tabs" role="tablist">
          <button role="tab" :class="{ on: tab === 'whole' }" :aria-selected="tab === 'whole'" data-tab="whole" @click="tab = 'whole'">{{ t('tm.ed.whole') }}</button>
          <button v-if="hasBlocks" role="tab" :class="{ on: tab === 'blocks' }" :aria-selected="tab === 'blocks'" data-tab="blocks" @click="tab = 'blocks'">{{ t('tm.ed.blocks') }}</button>
          <button v-if="hasWords" role="tab" :class="{ on: tab === 'words' }" :aria-selected="tab === 'words'" data-tab="words" @click="tab = 'words'">{{ t('tm.ed.words') }}</button>
        </div>
        <p v-if="locked" class="small note hq" style="margin:0" data-test="hq-locked">{{ t('tm.hq.lock_editor') }}</p>
        <SectionsPanel v-if="tab === 'blocks' && hasBlocks" :def="def" :sections="look.sections" :channel="channel" :selected="selected" :stock="stock"
          :locked="locked" @change="setSections" @select="id => selected = id" />
        <WordsPanel v-else-if="tab === 'words' && hasWords" :def="def" :look="look" :channel="channel" :base="`/merchant/branches/${bid}`" :scope="wordsScope"
          :title="t('tm.wd.title', { channel: title })" @page="setSetting" @block="setBlockSetting" @show="id => selected = id" />
        <template v-else>
        <template v-if="!locked">
        <p v-if="!offered.length" class="small muted note" style="margin:0" data-test="no-tokens">{{ t('tm.ed.no_tokens') }}</p>
        <section v-if="colours.length">
          <h3>{{ t('tm.ed.scheme') }}</h3>
          <div class="row wrap" style="gap:8px">
            <button v-for="p in offeredPresets(def.presets, look.preset)" :key="p.key" class="swatch" :class="{ on: look.preset === p.key }" :data-preset="p.key" @click="pickPreset(p.key)">
              <i :style="{ background: String(p.tokens.brand ?? '') }"></i><i :style="{ background: String(p.tokens.accent ?? '') }"></i>{{ presetName(def.key, p.key) }}
            </button>
          </div>
        </section>
 <section v-if="colours.length">
          <h3>{{ t('tm.ed.colours') }}</h3>
          <div v-for="k in colours" :key="k" class="colour" :data-token="k">
            <div class="row" style="gap:8px">
              <span class="grow">{{ t('tm.tok.' + k) }}</span>
              <input type="color" :value="String(tokens[k] ?? '#000000')" :aria-label="t('tm.tok.' + k)" @input="setToken(k, ($event.target as HTMLInputElement).value)" />
              <input class="hex" :value="String(tokens[k] ?? '')" maxlength="7" spellcheck="false" @change="typedColour(k, $event)" />
              <button v-if="changed(k)" class="btn link small" data-test="reset" @click="resetToken(k)">{{ t('tm.ed.reset') }}</button>
            </div>
            <div v-for="f in colourFindings(k)" :key="f.against" class="find bad" data-test="colour-finding">
              {{ badText(f) }} ({{ f.ratio }}:1 / {{ f.need }}:1)
              <button v-if="f.suggest" class="btn small" data-test="use-suggest" @click="setToken(k, f.suggest)"><i class="dot" :style="{ background: f.suggest }"></i>{{ t('tm.chk.use') }}</button>
            </div>
          </div>
        </section>
        <section v-if="takes('font') && def.fonts.length > 1">
          <h3>{{ t('tm.tok.font') }}</h3>
          <div class="seg">
            <button v-for="f in def.fonts" :key="f" :class="{ on: tokens.font === f }" :data-font="f" @click="setToken('font', f)">{{ tokenValue('font', f) }}</button>
          </div>
        </section>
        <section v-if="takes('radius')">
          <h3>{{ t('tm.tok.radius') }} <span class="muted small">{{ tokens.radius }}px</span></h3>
          <input type="range" min="0" :max="MAX_RADIUS" step="1" :value="Number(tokens.radius ?? 0)" data-test="radius"
            @input="setToken('radius', Number(($event.target as HTMLInputElement).value))" />
        </section>
        <section v-if="takes('density')">
          <h3>{{ t('tm.tok.density') }}</h3>
          <div class="seg">
            <button v-for="d in DENSITIES" :key="d" :class="{ on: tokens.density === d }" :data-density="d" @click="setToken('density', d)">{{ tokenValue('density', d) }}</button>
          </div>
        </section>
        </template>
        <section v-if="def.settings.length">
          <h3>{{ t('tm.ed.page') }}</h3>
          <SettingField v-for="s in def.settings" :key="s.id" :setting="s" :value="settingOf(s.id)" :name="settingName(def.key, s.id)"
            :option="o => optionName(look!.theme, s.id, o)" :stock="stock" :disabled="locked && !isPick(s)" @set="v => setSetting(s.id, v)" />
        </section>
        <p class="small muted" style="margin:0">{{ t('tm.ed.pics') }}
          <router-link :to="{ path: '/merchant/settings', hash: '#set-pictures' }">{{ t('tm.ed.pics_go') }} ›</router-link></p>
        <p v-if="!locked" class="small muted note" style="margin:0">{{ t('tm.ed.rules') }}</p>
        </template>
      </div>

      <div class="ted-stage">
        <p class="small muted" style="margin:0 0 8px" data-test="guests-see">
          {{ live ? t('tm.ed.live') : t('tm.ed.guests_see', { name: themeName(ct!.published.theme), scheme: schemeName(ct!.published.theme, ct!.published.preset, channel) }) }}
          {{ t('tm.ed.frame') }}</p>
        <p v-if="previewFailed" class="small bad-text" style="margin:0 0 8px" data-test="preview-failed">{{ t('tm.ed.no_preview') }}
          <button type="button" class="btn link small" data-test="preview-retry" @click="retryPreview">{{ t('retry') }}</button></p>
        <ThemeFrame :preview="preview" :theme="frameTheme" :device="device" :focus="hasBlocks ? focus : undefined" @section="picked" />
      </div>
    </div>

    <div v-if="dlg.open" class="modal-bg" @click.self="dlg.open = false">
      <div class="modal card stack" role="dialog" data-test="check">
        <h2 style="margin:0">{{ t('tm.chk.title', { channel: title }) }}</h2>
        <p v-if="!dlg.check" class="muted">{{ t('tm.chk.checking') }}</p>
        <template v-else>
          <div v-for="f in colourBad" :key="f.token + '-' + f.against" class="line" data-test="chk-bad">
            <span class="ic bad">✕</span>
            <div class="what">
              <b>{{ badText(f) }}</b>
              <span class="small">{{ detailText(f) }}</span>
              <span v-if="f.suggest" class="row wrap small" style="gap:8px">{{ t('tm.chk.nearest') }}
                <span class="chip"><i class="dot" :style="{ background: f.suggest }"></i>{{ f.suggest }}</span>
                <button class="btn small primary" :disabled="dlg.busy" data-test="chk-use" @click="useSuggest(f)">{{ t('tm.chk.use') }}</button></span>
            </div>
          </div>
          <div v-if="!colourBad.length" class="line"><span class="ic ok">✓</span>{{ t('tm.chk.colours_ok') }}</div>
          <div v-for="f in needs" :key="f.what" class="line" data-test="chk-need"><span class="ic warn">!</span>{{ needText(f) }}</div>
          <div v-if="!needs.length" class="line"><span class="ic ok">✓</span>{{ t('tm.chk.needs_ok') }}</div>
          <div class="line"><span class="ic ok">✓</span>{{ t('tm.chk.platform') }}</div>
        </template>
        <div class="row" style="gap:8px">
          <span v-if="dlg.check && !dlg.check.ok" class="grow small bad-text">{{ t('tm.chk.block') }}</span><span v-else class="grow"></span>
          <button class="btn" @click="dlg.open = false">{{ t('tm.chk.back') }}</button>
          <button class="btn primary" :disabled="dlg.busy || !dlg.check?.ok" data-test="chk-publish" @click="publish">{{ t('tm.ed.publish') }}</button>
        </div>
      </div>
    </div>

    <ThemeQr v-if="qr" :preview="qr" @close="qr = null" />
  </div>
</template>

<style scoped>
.ted-top { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding-bottom: 12px; border-bottom: 1px solid var(--line); }
.ted-top h1 { margin: 0; font-size: 18px; min-width: 160px; }
.ted-body { display: grid; grid-template-columns: minmax(280px, 360px) minmax(0, 1fr); gap: 18px; align-items: start; margin-top: 14px; }
@media (max-width: 900px) { .ted-body { grid-template-columns: minmax(0, 1fr); } }
.ted-side { gap: 16px; position: sticky; top: 12px; max-height: calc(100vh - 24px); overflow: auto; }
.ted-side h3 { font-size: 14px; margin: 0 0 8px; }
.ted-stage { min-width: 0; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; }
.seg.wrap { flex-wrap: wrap; }
.seg button { border: 0; background: #fff; color: var(--ink); padding: 6px 12px; font: inherit; cursor: pointer; border-inline-start: 1px solid var(--line); border-radius: 0; min-height: 0; }
.seg button:first-child { border-inline-start: 0; }
.seg button.on { background: #2b1d14; color: #fff; }
.swatch { display: inline-flex; align-items: center; gap: 4px; border: 1px solid var(--line); border-radius: 999px; padding: 6px 12px 6px 8px; background: #fff; font: inherit; cursor: pointer; }
.swatch.on { border-color: var(--ink); box-shadow: 0 0 0 1px var(--ink); }
.swatch i { width: 16px; height: 16px; border-radius: 50%; display: inline-block; }
.swatch i + i { margin-inline-start: -8px; margin-inline-end: 4px; border: 2px solid #fff; }
.colour { margin-bottom: 10px; }
.colour input[type=color] { width: 36px; height: 30px; padding: 0; border: 1px solid var(--line); border-radius: 6px; background: none; }
.hex { width: 96px; font-family: ui-monospace, monospace; }
.find { font-size: 12px; margin-top: 6px; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.find.bad, .bad-text { color: var(--bad, #b42318); }
.dot { display: inline-block; width: 12px; height: 12px; border-radius: 50%; margin-inline-end: 4px; vertical-align: -1px; }
.chip { display: inline-flex; align-items: center; border: 1px solid var(--line); border-radius: 6px; padding: 2px 8px; font-family: ui-monospace, monospace; }
input[type=range] { width: 100%; }
.note { background: #fdf6e3; border-radius: 8px; padding: 8px 10px; }
.note.hq { background: #fbeaea; color: #7a1d1d; }
.modal-bg { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); display: flex; align-items: center; justify-content: center; z-index: 300; padding: 16px; }
.modal { width: 100%; max-width: 560px; max-height: calc(100vh - 32px); overflow: auto; gap: 12px; }
.what { display: flex; flex-direction: column; gap: 6px; }
.step { font-size: 18px; line-height: 1; padding-inline: 10px; }
.line { display: flex; gap: 10px; align-items: flex-start; padding: 8px 0; border-top: 1px dashed var(--line); }
.ic { width: 20px; height: 20px; border-radius: 50%; color: #fff; display: inline-flex; align-items: center; justify-content: center; font-size: 12px; flex: none; }
.ic.ok { background: #1f7a4d; }
.ic.bad { background: #b42318; }
.ic.warn { background: #b7791f; }
</style>
