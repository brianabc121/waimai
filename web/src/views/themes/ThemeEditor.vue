<script setup lang="ts">
// Designing one channel's look (docs/STORE_THEME_DESIGN.md §7.3, mockup 05):
// on the left the colour scheme, the owner's colours on top of it, the font,
// corners and spacing, and the template's own settings; on the right the
// store's real page in a frame, changed as the owner changes things (it is
// sent each look by postMessage, StoreShell / TableShell take it). Changes
// are kept as a draft by themselves; guests see nothing until "Publish",
// which first runs the check (§7.4): colours too close stop it, what the
// store has less of than the template is made for is only said.
import QRCode from 'qrcode'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, get, post, put } from '../../api'
import { t, whenText } from '../../i18n'
import { session } from '../../session'
import type { Channel, ChannelTheme, ThemeCheck, ThemeDef, ThemeFinding, ThemeLook, ThemePreview } from '../../types'
import { optionName, ownerTokens, presetName, schemeName, settingName, themeName, tokenValue } from './catalog'
import { cleanLook, DENSITIES, MAX_RADIUS, sameLook, settingDefault, Steps, storeThemeOf, tokensOf, type OwnerToken } from './themeLook'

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
  const c = cleanLook(d, l)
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
  ct.value = r.channels.find(c => c.channel === props.channel) ?? null
  draft.value = ct.value?.draft ?? null
}
onMounted(async () => {
  try {
    await load()
    if (!ct.value) return
    look.value = clone(ct.value.draft ?? ct.value.published)
    if (!def.value) { error.value = t('tm.ed.gone'); return }
    steps.push(clean()); syncSteps()
    ready = true
    void runCheck()
    preview.value = await post<ThemePreview>(`${base}/preview${brandQ}`, clean())
  } catch (e) { error.value = (e as Error).message }
})

// ---- the draft keeps itself ----
let timer = 0
let chain: Promise<void> = Promise.resolve()
watch(look, () => {
  if (!ready) return
  sendLook()
  window.clearTimeout(timer)
  timer = window.setTimeout(() => { void flush() }, 700)
}, { deep: true })
// flush saves what is on the screen now (one save after another)
function flush(): Promise<void> {
  window.clearTimeout(timer)
  chain = chain.then(save, save)
  return chain
}
async function save() {
  if (!look.value || !def.value) return
  const l = clean()
  steps.push(l); syncSteps()
  if (draft.value ? sameLook(l, draft.value) : sameLook(l, published.value)) return
  saving.value = true
  try {
    if (sameLook(l, published.value)) await post(`${base}/discard${brandQ}`)
    else await put(base + brandQ, l)
    draft.value = sameLook(l, published.value) ? null : l
    savedAt.value = new Date().toISOString()
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
  saving.value = false
  void runCheck()
}
async function runCheck() {
  if (!look.value || !def.value) return
  try { check.value = await post<ThemeCheck>(`${base}/check${brandQ}`, clean()) } catch { /* said when publishing */ }
}
onBeforeUnmount(() => { if (timer) void flush() })

// ---- undo and redo ----
const steps = new Steps()
const may = reactive({ undo: false, redo: false })
function syncSteps() { may.undo = steps.canUndo; may.redo = steps.canRedo }
function stepTo(l: ThemeLook | null) { if (l) { look.value = l; syncSteps() } }

// ---- the preview beside ----
type Device = 'phone' | 'tablet' | 'desktop'
const SIZES: Record<Device, [number, number]> = { phone: [390, 780], tablet: [1024, 720], desktop: [1280, 800] }
const devices = computed<Device[]>(() => props.channel === 'ipad' ? ['tablet', 'desktop'] : props.channel === 'qr' ? ['phone', 'tablet'] : ['phone', 'tablet', 'desktop'])
const device = ref<Device>(props.channel === 'ipad' ? 'tablet' : 'phone')
const preview = ref<ThemePreview | null>(null)
const frame = ref<HTMLIFrameElement | null>(null)
const stage = ref<HTMLElement | null>(null)
const stageW = ref(800)
const pathOf = (p: ThemePreview) => {
  const q = `preview=${encodeURIComponent(p.token)}`
  return p.channel === 'delivery' ? `/mall/s/${p.slug}?${q}` : `/t/preview/${p.slug}?${q}&channel=${p.channel}`
}
const frameSrc = computed(() => preview.value ? pathOf(preview.value) : '')
const scale = computed(() => Math.min(1, (stageW.value - 24) / SIZES[device.value][0]))
function sendLook() {
  const w = frame.value?.contentWindow
  if (!w || !look.value || !def.value) return
  w.postMessage({ type: 'hm:look', theme: clone(storeThemeOf(def.value, look.value, props.channel)) }, location.origin)
}
function onMessage(e: MessageEvent) {
  if (e.origin === location.origin && e.source === frame.value?.contentWindow && (e.data as { type?: string } | null)?.type === 'hm:ready') sendLook()
}
let ro: ResizeObserver | null = null
onMounted(() => {
  window.addEventListener('message', onMessage)
  ro = new ResizeObserver(() => { stageW.value = stage.value?.clientWidth ?? 800 })
  if (stage.value) ro.observe(stage.value)
})
watch(stage, el => { if (el && ro) ro.observe(el) })
onBeforeUnmount(() => { window.removeEventListener('message', onMessage); ro?.disconnect() })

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
const HEX = /^#[0-9a-f]{6}$/i
function typedColour(k: OwnerToken, e: Event) {
  const v = (e.target as HTMLInputElement).value.trim()
  if (HEX.test(v)) setToken(k, v.toLowerCase())
}
const settingOf = (id: string) => String(look.value?.settings?.[id] ?? settingDefault(def.value!, id, props.channel))
function setSetting(id: string, v: string) { look.value!.settings = { ...(look.value!.settings ?? {}), [id]: v } }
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
  notice.value = ''
  try { await flush(); dlg.check = await post<ThemeCheck>(`${base}/check${brandQ}`, clean()) } catch (e) { error.value = (e as Error).message; dlg.open = false }
  dlg.busy = false
}
async function useSuggest(f: ThemeFinding) {
  if (!f.token || !f.suggest) return
  setToken(f.token as OwnerToken, f.suggest)
  await askPublish()
}
async function publish() {
  dlg.busy = true
  try {
    await flush()
    await post(`${base}/publish${brandQ}`)
    dlg.open = false
    await load()
    notice.value = t('tm.ed.published')
  } catch (e) {
    if (e instanceof ApiError && e.code === 'THEME_CONTRAST' && dlg.check) dlg.check = { ...dlg.check, ok: false, findings: e.details as ThemeFinding[] }
    else { error.value = (e as Error).message; dlg.open = false }
  }
  dlg.busy = false
}
async function discard() {
  if (!confirm(t('tm.ed.discard_q'))) return
  window.clearTimeout(timer)
  await chain
  try {
    await post(`${base}/discard${brandQ}`)
    await load()
    look.value = clone(ct.value!.published)
    savedAt.value = ''
  } catch (e) { error.value = (e as Error).message }
}
const qr = ref<{ url: string; img: string; until: string } | null>(null)
async function openQr() {
  try {
    await flush()
    const p = await post<ThemePreview>(`${base}/preview${brandQ}`, clean())
    const url = location.origin + pathOf(p)
    qr.value = { url, img: await QRCode.toDataURL(url, { width: 360, margin: 1 }), until: p.expires_at }
  } catch (e) { error.value = (e as Error).message }
}
const copied = ref(false)
async function copyQr() {
  if (!qr.value) return
  try { await navigator.clipboard.writeText(qr.value.url); copied.value = true; setTimeout(() => { copied.value = false }, 1500) } catch { /* the link is shown */ }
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
         <button class="btn step" :disabled="!may.undo" :title="t('tm.ed.undo')" :aria-label="t('tm.ed.undo')" data-test="undo" @click="stepTo(steps.undo())">↶</button>
         <button class="btn step" :disabled="!may.redo" :title="t('tm.ed.redo')" :aria-label="t('tm.ed.redo')" data-test="redo" @click="stepTo(steps.redo())">↷</button>
        <button class="btn" :disabled="!look" data-test="qr" @click="openQr">{{ t('tm.ed.qr') }}</button>
        <button v-if="draft" class="btn" data-test="discard" @click="discard">{{ t('tm.ed.discard') }}</button>
        <button class="btn primary" :disabled="!look || (!draft && live)" data-test="publish" @click="askPublish">{{ t('tm.ed.publish') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" style="margin:12px 0">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="margin:12px 0" data-test="tpl-notice">{{ notice }}</div>

    <div v-if="look && def" class="ted-body">
      <div class="card ted-side stack">
        <div class="ox-tabs"><button class="on">{{ t('tm.ed.whole') }}</button></div>
        <p v-if="!offered.length" class="small muted note" style="margin:0" data-test="no-tokens">{{ t('tm.ed.no_tokens') }}</p>
        <section v-if="colours.length">
          <h3>{{ t('tm.ed.scheme') }}</h3>
          <div class="row wrap" style="gap:8px">
            <button v-for="p in def.presets" :key="p.key" class="swatch" :class="{ on: look.preset === p.key }" :data-preset="p.key" @click="pickPreset(p.key)">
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
        <section v-if="def.settings.length">
          <h3>{{ t('tm.ed.page') }}</h3>
          <div v-for="s in def.settings" :key="s.id" class="setting" :data-setting="s.id">
            <div class="small muted" style="margin-bottom:6px">{{ settingName(def.key, s.id) }}</div>
            <div class="seg wrap">
              <button v-for="o in s.options" :key="o" :class="{ on: settingOf(s.id) === o }" :data-option="o" @click="setSetting(s.id, o)">{{ optionName(def.key, s.id, o) }}</button>
            </div>
          </div>
        </section>
        <p class="small muted" style="margin:0">{{ t('tm.ed.pics') }}
          <router-link :to="{ path: '/merchant/settings', hash: '#set-pictures' }">{{ t('tm.ed.pics_go') }} ›</router-link></p>
        <p class="small muted note" style="margin:0">{{ t('tm.ed.rules') }}</p>
      </div>

      <div class="ted-stage" ref="stage">
        <p class="small muted" style="margin:0 0 8px" data-test="guests-see">
          {{ live ? t('tm.ed.live') : t('tm.ed.guests_see', { name: themeName(ct!.published.theme), scheme: schemeName(ct!.published.theme, ct!.published.preset, channel) }) }}
          {{ t('tm.ed.frame') }}</p>
        <div class="frame-box" :style="{ width: SIZES[device][0] * scale + 'px', height: SIZES[device][1] * scale + 'px' }" :class="device">
          <iframe v-if="frameSrc" ref="frame" :src="frameSrc" :title="t('preview')" data-test="frame"
            :style="{ width: SIZES[device][0] + 'px', height: SIZES[device][1] + 'px', transform: `scale(${scale})` }"></iframe>
        </div>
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

    <div v-if="qr" class="modal-bg" @click.self="qr = null">
      <div class="modal card stack" role="dialog" style="max-width:380px;text-align:center" data-test="qr-box">
        <h2 style="margin:0">{{ t('tm.qr.title') }}</h2>
        <img :src="qr.img" alt="" style="width:240px;height:240px;margin:0 auto" />
        <p class="small muted" style="margin:0">{{ t('tm.qr.note', { time: whenText(qr.until) }) }}</p>
        <input class="small" :value="qr.url" readonly data-test="qr-url" @focus="($event.target as HTMLInputElement).select()" />
        <div class="row" style="gap:8px;justify-content:center">
          <button class="btn" @click="copyQr">{{ copied ? t('tm.qr.copied') : t('tm.qr.copy') }}</button>
          <button class="btn primary" @click="qr = null">{{ t('close') }}</button>
        </div>
      </div>
    </div>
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
.frame-box { position: relative; overflow: hidden; margin: 0 auto; border-radius: 18px; border: 6px solid #1f2328; background: #fff; box-sizing: content-box; }
.frame-box.desktop { border-radius: 8px; }
.frame-box iframe { border: 0; transform-origin: 0 0; position: absolute; inset: 0 auto auto 0; background: #fff; }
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
.setting { margin-bottom: 10px; }
input[type=range] { width: 100%; }
.note { background: #fdf6e3; border-radius: 8px; padding: 8px 10px; }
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
