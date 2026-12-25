<script setup lang="ts">
// A template's page in the market (docs/STORE_THEME_DESIGN.md §7.2, mockup
// 04): on the left the store's real page drawn with it (its own goods,
// offers and pictures) at a phone's, a tablet's or a computer's size, for one
// way in; on the right what it is, its colour schemes (seen at once), "does
// it suit you" from what the store has now (only said, never in the way), a
// link to look at it on a phone, and "Use this template": it is kept as the
// way in's draft and opens in the editor; guests see nothing new until the
// owner publishes there.
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import type { Brand, Channel, ChannelTheme, ThemeDef, ThemeFit, ThemeLook, ThemePreview } from '../../types'
import '../signup/signupStrings'
import { learnPresets, ownerTokens, presetName, takesColours, themeAuthor, themeErr, themeName, themeOfficial, themeSummary } from './catalog'
import { devicesFor, firstDevice, type Device } from './frame'
import { covers, offeredPresets } from './market'
import { cleanLook, filledLook, sameLook, storeThemeOf, type OwnerToken } from './themeLook'
import ThemeFrame from './ThemeFrame.vue'
import ThemeQr from './ThemeQr.vue'

const props = defineProps<{ theme: string }>()
const route = useRoute()
const router = useRouter()
const bid = session.branchId!
const brandId = Number(route.query.brand) || 0
const brandQ = brandId ? `?brand=${brandId}` : ''

const themes = ref<ThemeDef[]>([])
const channels = ref<ChannelTheme[]>([])
const fit = ref<ThemeFit | null>(null)
const brand = ref<Brand | null>(null)
const error = ref('')
const loaded = ref(false)
const def = computed(() => themes.value.find(d => d.key === props.theme) ?? null)
// the ways in it may be picked for here: a brand has its delivery page only (Q6)
const ways = computed<Channel[]>(() => (def.value?.channels ?? []).filter(c => !brandId || c === 'delivery'))
const channel = ref<Channel>('delivery')
const ct = computed(() => channels.value.find(c => c.channel === channel.value) ?? null)
const look = ref<ThemeLook | null>(null)
const clone = <T,>(v: T): T => JSON.parse(JSON.stringify(v))
const base = () => `/merchant/branches/${bid}/themes/${channel.value}`

onMounted(async () => {
  try {
    const [r, f] = await Promise.all([
      get<{ channels: ChannelTheme[]; themes: ThemeDef[] }>(`/merchant/branches/${bid}/themes${brandQ}`),
      get<ThemeFit>(`/merchant/branches/${bid}/theme-fit${brandQ}`),
    ])
    themes.value = r.themes
    learnPresets(r.themes)
    channels.value = r.channels
    fit.value = f
    if (brandId) {
      try { brand.value = (await get<{ brands: Brand[] }>(`/merchant/branches/${bid}/brands`)).brands.find(b => b.id === brandId) ?? null } catch { /* the name is only said */ }
    }
    const want = route.query.channel as Channel
    channel.value = ways.value.includes(want) ? want : ways.value[0] ?? 'delivery'
    start()
  } catch (e) { error.value = themeErr(e) }
  // after the watcher of the first way in has run: marked loaded at once, it
  // took that first pick for a change and started the preview a second time
  // (review 21f1e0c F16-5)
  await nextTick()
  loaded.value = true
})

// start: the look to show on the way in picked: the draft or what guests
// see when they are this template, else the template as it comes
function start() {
  const d = def.value, c = ct.value
  if (!d || !c || !ways.value.length) { look.value = null; return }
  const mine = [c.draft, c.published].find(l => l?.theme === d.key)
  look.value = mine ? clone(mine) : { theme: d.key, version: '', preset: d.presets[0]?.key ?? '', settings: {}, sections: [] }
  device.value = firstDevice(channel.value)
  void openPreview()
}
watch(channel, (now, was) => { if (was && now !== was && loaded.value) { void router.replace({ query: { ...route.query, channel: now } }); start() } })

// ---- the page beside ----
const devices = computed(() => devicesFor(channel.value))
const device = ref<Device>('phone')
const preview = ref<ThemePreview | null>(null)
const frameTheme = computed(() => def.value && look.value ? storeThemeOf(def.value, look.value, channel.value) : null)
// own is the look to keep: what the template's page does not take here left out
function own(l: ThemeLook): ThemeLook {
  const c = filledLook(def.value!, cleanLook(def.value!, l, channel.value), channel.value)
  const keep = ownerTokens(l.theme, channel.value)
  for (const k of Object.keys(c.tokens ?? {})) if (!keep.includes(k as OwnerToken)) delete c.tokens![k]
  if (c.tokens && !Object.keys(c.tokens).length) delete c.tokens
  return c
}
// asked counts the previews asked for: an answer that comes after another
// way in was picked is that way's page, not the one picked now (F16-3)
let asked = 0
async function openPreview() {
  const mine = ++asked
  preview.value = null
  error.value = ''
  if (!look.value || !kindOK.value) return
  try {
    const p = await post<ThemePreview>(`${base()}/preview${brandQ}`, own(look.value))
    if (mine === asked) preview.value = p
  } catch (e) { if (mine === asked) error.value = themeErr(e) }
}
// another scheme starts from its own colours (as in the editor)
function pickPreset(key: string) {
  if (!look.value) return
  const rest = { ...(look.value.tokens ?? {}) }
  delete rest.brand; delete rest.accent
  look.value = { ...look.value, preset: key, tokens: rest }
}
const colours = computed(() => takesColours(props.theme, channel.value))

// ---- does it suit you ----
const kindOK = computed(() => !fit.value || !def.value || covers(def.value, fit.value.kinds))
const missing = computed(() => (fit.value?.kinds ?? []).filter(k => !def.value?.kinds.includes(k)))
type Line = { key: string; state: 'ok' | 'warn' | 'info'; text: string; go?: { to: string; label: string } }
const lines = computed<Line[]>(() => {
  const f = fit.value, n = def.value?.needs
  if (!f || !n) return []
  const out: Line[] = []
  out.push(n.items && f.items < n.items
    ? { key: 'items', state: 'warn', text: t('tm.dt.items_few', { want: n.items, have: f.items }) }
    : { key: 'items', state: 'ok', text: t('tm.dt.items', { items: f.items, cats: f.categories }) })
  out.push(n.item_photos && f.item_photos < n.item_photos
    ? { key: 'photos', state: 'warn', text: t('tm.dt.photos_few', { want: n.item_photos, have: f.item_photos }), go: { to: '/merchant/menu', label: t('tm.dt.photos_go') } }
    : { key: 'photos', state: n.item_photos ? 'ok' : 'info', text: t('tm.dt.photos', { have: f.item_photos }) })
  if (n.media) out.push(f.media < n.media
    ? { key: 'media', state: 'warn', text: t('tm.dt.media_few', { want: n.media, have: f.media }), go: { to: '/merchant/media', label: t('tm.dt.media_go') } }
    : { key: 'media', state: 'ok', text: t('tm.dt.media', { have: f.media }) })
  if (n.intro) out.push(f.intro ? { key: 'intro', state: 'ok', text: t('tm.dt.intro') }
    : { key: 'intro', state: 'warn', text: t('tm.dt.intro_none'), go: { to: '/merchant/settings#set-store', label: t('tm.dt.intro_go') } })
  out.push({ key: 'names', state: 'info', text: t('tm.dt.names', { n: f.longest_name }) })
  out.push(f.logo && f.cover ? { key: 'pics', state: 'ok', text: t('tm.dt.pics') }
    : { key: 'pics', state: 'warn', text: t('tm.dt.pics_none'), go: { to: '/merchant/settings#set-pictures', label: t('tm.ed.pics_go') } })
  return out
})
const fitNames = computed(() => (def.value?.fit ?? []).map(b => t('su.t.' + b)))

// ---- look on a phone, use it ----
const qr = ref<ThemePreview | null>(null)
async function openQr() {
  if (!look.value) return
  error.value = ''
  try { qr.value = await post<ThemePreview>(`${base()}/preview${brandQ}`, own(look.value)) } catch (e) { error.value = themeErr(e) }
}
// what guests see on this way in, by name
const guestsSee = computed(() => ct.value ? themeName(ct.value.published.theme) : '')
const current = computed(() => {
  const c = ct.value
  if (!c) return null
  const d = themes.value.find(x => x.key === (c.draft ?? c.published).theme)
  return d ? filledLook(d, cleanLook(d, c.draft ?? c.published, channel.value), channel.value) : null
})
// nothing to keep: the look is the draft (or, with none, what guests see)
const same = computed(() => !!look.value && !!def.value && sameLook(own(look.value), current.value))
const busy = ref(false)
// the head office locks this way in's look: nothing else can be used (only
// the look as it is, to pick its goods and pictures in the editor)
const lockedOut = computed(() => ct.value?.hq === 'lock' && !same.value)
async function use() {
  const c = ct.value
  if (!look.value || !c) return
  const editor = { path: `/merchant/templates/edit/${channel.value}`, query: brandId ? { brand: String(brandId) } : {} }
  if (same.value) { void router.push(editor); return }
  if (c.draft && !confirm(t('tm.dt.replace_q'))) return
  busy.value = true; error.value = ''
  try {
    const l = own(look.value)
    const pd = themes.value.find(x => x.key === c.published.theme)
    if (pd && sameLook(l, filledLook(pd, cleanLook(pd, c.published, channel.value), channel.value))) await post(`${base()}/discard${brandQ}`)
    else await put(base() + brandQ, l)
    void router.push(editor)
  } catch (e) { error.value = themeErr(e) }
  busy.value = false
}
const back = computed(() => ({ path: '/merchant/templates', query: { tab: 'market', channel: channel.value, ...(brandId ? { brand: String(brandId) } : {}) } }))
</script>

<template>
  <div class="page tdt">
    <div class="tdt-top">
      <router-link :to="back" class="muted" data-test="back">‹ {{ t('tm.dt.back') }}</router-link>
      <h1>{{ def ? themeName(def.key) : theme }}</h1>
      <span v-if="def && themeOfficial(def.key)" class="tag">{{ t('tm.mk.official') }}</span>
      <span v-if="def?.dev" class="tag warn">{{ t('tm.mk.dev') }}</span>
      <span v-if="def?.trial" class="tag info" data-test="trial">{{ t('tm.mk.trial') }}</span>
      <span v-if="def?.new" class="tag new" data-test="new">{{ t('tm.mk.new') }}</span>
      <span v-if="def" class="tag">{{ def.key }} {{ def.version }}</span>
    </div>
    <div v-if="error" class="banner bad" style="margin:12px 0">{{ error }}</div>
    <p v-if="loaded && !def" class="banner" data-test="gone">{{ t('tm.dt.gone') }}</p>
    <p v-else-if="loaded && !ways.length" class="banner" data-test="no-way">{{ t('tm.dt.no_way') }}</p>
    <p v-else-if="loaded && !ct && !error" class="banner" data-test="no-channel">{{ t('tm.ed.no_channel', { channel: t('ch.' + channel) }) }}</p>

    <div v-if="def && look" class="tdt-body">
      <div class="tdt-stage">
        <div class="row wrap" style="gap:8px;justify-content:center;margin-bottom:12px">
          <div class="seg">
            <button v-for="d in devices" :key="d" :class="{ on: device === d }" :data-device="d" @click="device = d">{{ t('tm.ed.' + d) }}</button>
          </div>
          <div v-if="ways.length > 1" class="seg">
            <button v-for="c in ways" :key="c" :class="{ on: channel === c }" :data-way="c" @click="channel = c">{{ t('ch.' + c) }}</button>
          </div>
          <span class="small muted">{{ t('tm.dt.mine') }}</span>
        </div>
        <p v-if="!kindOK" class="banner bad" data-test="kind-no">{{ t('tm.dt.kind_no', { what: missing.map(k => t('tm.dt.kind.' + k)).join(t('tm.chg.sep')) }) }}</p>
        <ThemeFrame v-else :preview="preview" :theme="frameTheme" :device="device" />
      </div>

      <div class="tdt-side stack">
        <div class="card stack" style="gap:8px">
          <p style="margin:0">{{ themeSummary(def.key) }}</p>
          <div class="row wrap" style="gap:6px;align-items:center">
            <span v-for="c in def.channels" :key="c" class="tag">{{ t('ch.' + c) }}</span>
            <span v-for="n in fitNames" :key="n" class="tag">{{ n }}</span>
            <span v-if="!fitNames.length" class="tag">{{ t('tm.mk.fits_all') }}</span>
            <span class="grow"></span>
            <span class="small muted" data-test="stores">{{ t('tm.mk.stores', { n: def.stores ?? 0 }) }}</span>
          </div>
          <div class="small muted">{{ t('tm.dt.by', { name: themeAuthor(def.key) }) }}</div>
          <div v-if="def.tested" class="small tdt-tested" data-test="tested">✓ {{ t('tm.tested', { p: def.tested.perf, a: def.tested.a11y, s: (def.tested.lcp / 1000).toFixed(1) + ' s' }) }}</div>
        </div>

        <div class="card stack" style="gap:10px">
          <h3>{{ t('tm.ed.scheme') }}</h3>
          <div v-if="colours" class="schemes">
            <button v-for="p in offeredPresets(def.presets, look.preset)" :key="p.key" class="scheme" :class="{ on: look.preset === p.key }" :data-preset="p.key" @click="pickPreset(p.key)">
              <span class="row" style="gap:4px">
                <i :style="{ background: String(p.tokens.bg ?? '') }"></i><i :style="{ background: String(p.tokens.brand ?? '') }"></i><i :style="{ background: String(p.tokens.accent ?? '') }"></i>
              </span>
              <span class="small">{{ presetName(def.key, p.key) }}<template v-if="look.preset === p.key"> ✓</template></span>
            </button>
          </div>
          <p v-else class="small muted" style="margin:0" data-test="own-colours">{{ t('tm.dt.own_colours') }}</p>
        </div>

        <div class="card stack" style="gap:0" data-test="fit">
          <div class="row between" style="margin-bottom:6px"><h3>{{ t('tm.dt.fit') }}</h3><span class="small muted">{{ t('tm.dt.fit_note') }}</span></div>
          <div v-for="l in lines" :key="l.key" class="fline" :data-fit="l.key" :data-state="l.state">
            <span class="ic" :class="l.state">{{ l.state === 'ok' ? '✓' : l.state === 'warn' ? '!' : 'i' }}</span>
            <div class="stack" style="gap:6px">
              <span>{{ l.text }}</span>
              <router-link v-if="l.go" :to="l.go.to" class="btn small" style="align-self:flex-start">{{ l.go.label }}</router-link>
            </div>
          </div>
        </div>

        <div class="card qrcard">
          <div class="qrtext">
            <b>{{ t('tm.qr.title') }}</b>
            <span class="small muted">{{ t('tm.dt.qr_note') }}</span>
          </div>
          <button class="btn" :disabled="!kindOK" data-test="qr" @click="openQr">{{ t('tm.dt.qr_make') }}</button>
        </div>

        <div class="row" style="gap:8px">
          <button class="btn primary grow big" :disabled="busy || !kindOK || lockedOut" data-test="use" @click="use">{{ lockedOut ? t('tm.hq.lock_use')
            : same && ct?.published.theme === def.key && !ct?.draft ? t('tm.dt.design') : t('tm.dt.use') }}</button>
          <router-link :to="back" class="btn big">{{ t('tm.dt.other') }}</router-link>
        </div>
        <p class="small muted" style="margin:0;text-align:center">{{ t('tm.dt.use_note', { name: guestsSee }) }}<template v-if="brand"> · {{ t('tm.card.brand', { name: brand.name, channel: t('ch.' + channel) }) }}</template></p>
      </div>
    </div>

    <ThemeQr v-if="qr" :preview="qr" @close="qr = null" />
  </div>
</template>

<style scoped>
.tag.new { background: #c92a2a; color: #fff; }
.tdt-tested { color: #1f7a4d; }
.tdt-top { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding-bottom: 12px; border-bottom: 1px solid var(--line); }
.tdt-top h1 { margin: 0; font-size: 20px; }
.tdt-body { display: grid; grid-template-columns: minmax(0, 1fr) minmax(300px, 400px); gap: 18px; align-items: start; margin-top: 14px; }
@media (max-width: 960px) { .tdt-body { grid-template-columns: minmax(0, 1fr); } }
.tdt-stage { background: #f3ede4; border-radius: 14px; padding: 16px 12px; min-width: 0; }
.tdt-side { gap: 12px; }
.tdt-side h3 { font-size: 15px; margin: 0; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; }
.seg button { border: 0; background: #fff; color: var(--ink); padding: 6px 12px; font: inherit; cursor: pointer; border-inline-start: 1px solid var(--line); border-radius: 0; min-height: 0; }
.seg button:first-child { border-inline-start: 0; }
.seg button.on { background: #2b1d14; color: #fff; }
.schemes { display: grid; grid-template-columns: repeat(auto-fill, minmax(100px, 1fr)); gap: 8px; }
.scheme { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; border: 1px solid var(--line); border-radius: 10px; padding: 10px; background: #fff; color: var(--ink); font: inherit; cursor: pointer; min-height: 0; }
.scheme.on { border: 2px solid #2b1d14; padding: 9px; }
.scheme i { width: 22px; height: 22px; border-radius: 6px; display: inline-block; border: 1px solid rgba(0, 0, 0, .08); }
.fline { display: flex; gap: 10px; align-items: flex-start; padding: 9px 0; border-top: 1px dashed var(--line); }
.fline:first-of-type { border-top: 0; }
.ic { width: 20px; height: 20px; border-radius: 50%; color: #fff; display: inline-flex; align-items: center; justify-content: center; font-size: 12px; flex: none; }
.ic.ok { background: #1f7a4d; }
.ic.warn { background: #b7791f; }
.ic.info { background: #9aa0a6; }
.qrcard { display: flex; gap: 14px; align-items: center; }
.qrtext { display: flex; flex-direction: column; gap: 4px; flex: 1; min-width: 0; }
.big { min-height: 44px; display: inline-flex; align-items: center; justify-content: center; }
</style>
