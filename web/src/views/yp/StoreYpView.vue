<script setup lang="ts">
// 市场营销 → 黄页 (docs/YELLOW_PAGES_DESIGN.md §11, HY41, HY44–HY49, 效果图
// 07): a brand's own entry, its name, address, hours and number kept from
// the shop and what the store adds to it; the others of the same shop and
// the one someone else listed of it, claimed into one; on the side how it
// looks on a list, what it brought, the link and QR code that ask regulars
// to recommend it, and its comments, answered, folded or reported in the
// store's name (never deleted). What people said is wrong on top (HY49):
// 还在营业 takes the yellow bar down; the rest set aside, the address and
// hours changed in the shop's settings.
import QRCode from 'qrcode'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../i18n'
import { REPORT_REASONS, communityError, foldComment, reportComment, storeComments, storeReply, when, type PostComment, type PostMedia } from '../../posts'
import { session } from '../../session'
import {
  claimStoreYp, confirmStoreYp, createStoreYp, deleteStoreYp, pauseStoreYp, recLink, setStoreYp, settleStoreYpFlag, storeYpClaimables, storeYpToFeed, storeYps, ypFlagged,
  type StoreYp, type StoreYpClaimable, type StoreYpIn, type StoreYpPage, type YpStats,
} from '../../storeYp'
import { copyText } from '../../voids'
import { HIRE_LANGS } from '../../jobs'
import {
  YP_INTRO_MAX, YP_LANGS_MAX, YP_NAME_MAX, YP_PHOTOS_MAX, YP_PRICE_MAX, YP_TAGLINE_MAX, catName, hoursText as fixHours, langNameYp, ypBarDays, ypCategories, ypDate, ypError, ypFormError,
  type YpCard, type YpCatRef, type YpCategory,
} from '../../yp'
import { ApiError, newKey } from '../../api'
import { uploadPostImage } from '../feed/postUpload'
import { brandsHere } from '../../brands'
import type { BrandRef } from '../../types'
import BrandSeg from '../brands/BrandSeg.vue'
import YpItem from './YpItem.vue'
import '../../officeStrings'

const bid = session.branchId!
const page = ref<StoreYpPage | null>(null), error = ref(''), note = ref(''), noteBad = ref(false), busy = ref(false)
const cats = ref<YpCategory[]>([])
const brand = ref(0)
const own = computed(() => page.value?.entries.find(e => e.auto && e.brand_id === brand.value) ?? null)
const extras = computed(() => page.value?.entries.filter(e => !e.auto && e.brand_id === brand.value) ?? [])
const brands = computed<BrandRef[]>(() => (page.value?.brands ?? []).map(b => brandsHere().find(x => x.id === b.id) ?? { id: b.id, name: b.name, code: '', color: '', is_main: false, dine_in: false, delivery: true, active: true }))
const canList = computed(() => page.value?.mode === 'open' && page.value.open)

// the categories a business may be listed in, by slug
const subs = computed(() => cats.value.flatMap(top => (top.subs ?? []).filter(c => c.kinds.includes('business') && (c.mode === 'open' || c.mode === 'held'))
  .map(c => ({ slug: c.slug, top: top.slug, ref: { slug: c.slug, names: c.names, icon: top.icon, top: top.slug } as YpCatRef }))))
const catRef = (slug: string) => subs.value.find(c => c.slug === slug)?.ref ?? (slug ? { slug, names: {} } : null)
const topOf = (slug: string) => { const c = subs.value.find(x => x.slug === slug); return c ? catName({ slug: c.top }) + ' › ' : '' }

async function load() {
  error.value = ''
  try {
    const [p, c] = await Promise.all([storeYps(bid), cats.value.length ? Promise.resolve(cats.value) : ypCategories()])
    page.value = p; cats.value = c
    ypFlagged.value = p.entries.filter(e => e.flags).length
    if (!p.brands.some(b => b.id === brand.value)) brand.value = p.brands[0]?.id ?? 0
  } catch (e) { error.value = ypError(e) }
}
onMounted(load)
function say(s: string, bad = false) { note.value = s; noteBad.value = bad; window.setTimeout(() => { if (note.value === s) note.value = '' }, 4000) }
const oops = async (e: unknown) => say(await ypFormError(e), true)

// ---- the form: the brand's own, or one of the others (editing) ----
const editing = ref('') // the code of the entry in the form; '' the brand's own, 'new' a new one
const f = reactive({ name: '', category: '', tagline: '', langs: [] as string[], price_note: '', intro: '', website: '', photos: [] as PostMedia[], messengers: {} as Record<string, string> })
const uploading = ref(0), held = ref(false)
// 同时发到动态 (HY26): a new one, as it is listed; it is the store's plaza post of the day
const feedNew = ref(false)
const inForm = computed<StoreYp | null>(() => editing.value === 'new' ? null : editing.value ? extras.value.find(e => e.code === editing.value) ?? null : own.value)
function fill(e: StoreYp | null) {
  Object.assign(f, {
    name: e?.name ?? '', category: e?.category ?? '', tagline: e?.tagline ?? '', langs: [...(e?.langs ?? (e ? [] : ['zh']))], price_note: e?.price_note ?? '',
    intro: e?.intro ?? '', website: e?.website ?? '', photos: (e?.photos ?? []).filter(p => p.t === 'image'), messengers: { ...(e?.messengers ?? {}) },
  })
  held.value = false
  filled = draft()
}
// what the form held as it was last filled in; which entry it is of
let filled = '', formOf = ''
const draft = () => JSON.stringify(f)
const formNow = () => [brand.value, editing.value, inForm.value?.code ?? ''].join('|')
watch([own, editing], () => {
  // the same one read again (a flag set aside, another paused, sent to the
  // feed) keeps what is being written; another one is filled in
  const now = formNow()
  if (now !== formOf || draft() === filled) fill(inForm.value)
  formOf = now
}, { immediate: true })
// its comments follow its post (below)
watch(brand, () => { editing.value = ''; claiming.value = false })
function toggleLang(l: string) {
  f.langs = f.langs.includes(l) ? f.langs.filter(x => x !== l) : f.langs.length < YP_LANGS_MAX ? [...f.langs, l] : f.langs
}
const picInput = ref<HTMLInputElement | null>(null)
async function addPics(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = [...(input.files ?? [])].slice(0, Math.max(0, YP_PHOTOS_MAX - f.photos.length - uploading.value))
  input.value = ''
  // the form may be another entry's by the time a photo is up: it is not its
  const of = formNow()
  for (const file of files) {
    if (formNow() !== of) return
    uploading.value++
    try { const m = await uploadPostImage(bid, file); if (formNow() === of && f.photos.length < YP_PHOTOS_MAX) f.photos.push(m) } catch (e) { say((e as Error).message, true) } finally { uploading.value-- }
  }
}
const body = (): StoreYpIn => ({
  brand_id: brand.value, name: f.name.trim(), category: f.category, tagline: f.tagline.trim(), intro: f.intro.trim(), price_note: f.price_note.trim(),
  langs: f.langs, photos: f.photos, messengers: f.messengers, website: f.website.trim(), to_feed: editing.value === 'new' && feedNew.value,
})
let newKeyOf = newKey()
async function save() {
  if (busy.value || uploading.value) return
  busy.value = true
  try {
    if (editing.value === 'new') {
      const r = await createStoreYp(bid, body(), newKeyOf)
      newKeyOf = newKey()
      say([r.status === 'review' ? t('yp.sm.held') : t('yp.sm.saved'), r.feed ? t('yp.sm.feed.' + r.feed) : ''].filter(Boolean).join(' · '), r.feed === 'full' || r.feed === 'out')
      editing.value = ''; feedNew.value = false
    } else {
      const e = inForm.value
      if (!e) return
      await setStoreYp(bid, e.code, body())
      say(t('yp.sm.saved'))
      filled = draft() // saved as it is: filled in again as the server has it
      if (e.code !== own.value?.code) editing.value = ''
    }
    await load()
    held.value = inForm.value?.state === 'review'
  } catch (e) {
    // the same key with other words: the try before was listed, its answer lost
    if (editing.value === 'new' && e instanceof ApiError && e.code === 'IDEMPOTENCY_CONFLICT') { newKeyOf = newKey(); await load(); say(t('yp.sm.saved_before'), true) } else oops(e)
  } finally { busy.value = false }
}
// the box follows what is shown, not the tap: said no to, or refused, it goes back
async function showOwn(ev: Event) {
  const box = ev.target as HTMLInputElement, e = own.value
  if (e) await pause(e, !box.checked)
  box.checked = own.value?.state !== 'paused'
}
async function pause(e: StoreYp, off: boolean) {
  if (off && !window.confirm(t('yp.sm.off_confirm'))) return
  try { await pauseStoreYp(bid, e.code, off); await load() } catch (err) { oops(err) }
}
async function remove(e: StoreYp) {
  if (!window.confirm(t('yp.sm.del_confirm', { name: e.name }))) return
  try { await deleteStoreYp(bid, e.code); if (editing.value === e.code) editing.value = ''; await load() } catch (err) { oops(err) }
}
// 发到动态 after it was listed, once, as the store's plaza post of the day (HY26)
const feedable = (e: StoreYp) => e.feed === '' && e.state === 'live' && !e.store_paused
async function toFeed(e: StoreYp) {
  if (!window.confirm(t('yp.sm.feed_confirm', { name: e.name }))) return
  try { const r = await storeYpToFeed(bid, e.code); say(t('yp.sm.feed.' + r.feed)); await load() } catch (err) { oops(err) }
}
// ---- what people said is wrong (HY49) ----
const flagged = computed(() => page.value?.entries.filter(e => e.flags) ?? [])
async function still(e: StoreYp) {
  try { await confirmStoreYp(bid, e.code); say(t('yp.sm.still_done')); await load() } catch (err) { oops(err) }
}
async function settle(e: StoreYp, id: number) {
  try { await settleStoreYpFlag(bid, e.code, id); await load() } catch (err) { oops(err) }
}
const preview = (e: StoreYp) => window.open(`/directory/${e.code}`, '_blank', 'noopener')

// ---- claiming one someone else listed (HY41) ----
const claiming = ref(false), claimables = ref<StoreYpClaimable[] | null>(null)
async function openClaim() {
  claiming.value = !claiming.value
  if (!claiming.value) return
  claimables.value = null
  try { claimables.value = await storeYpClaimables(bid, brand.value) } catch (e) { oops(e); claiming.value = false }
}
async function claim(x: StoreYpClaimable) {
  if (busy.value || !window.confirm(t('yp.sm.claim_confirm', { name: x.name }))) return
  busy.value = true
  try {
    await claimStoreYp(bid, brand.value, x.code)
    say(t('yp.sm.claim_done', { name: x.name }))
    claiming.value = false
    await load(); await loadTalk()
  } catch (e) { oops(e) } finally { busy.value = false }
}

// ---- the side ----
const span = ref<'week' | 'month'>('month')
const STATS: (keyof YpStats | 'recs')[] = ['views', 'reveals', 'navs', 'asks', 'enters', 'orders', 'recs']
const statOf = (k: keyof YpStats | 'recs') => !own.value ? 0 : k === 'recs' ? own.value.recs : own.value[span.value][k]
const look = computed<YpCard | null>(() => {
  const e = own.value
  if (!e) return null
  return {
    code: e.code, kind: 'business', name: e.name, tagline: f.tagline.trim(), category: catRef(e.category), place_mode: 'shop',
    open: { state: e.store_paused ? 'paused' : 'open' }, langs: f.langs, recs: e.recs, comments: e.comments, marks: e.marks as YpCard['marks'],
    photo: f.photos[0]?.url || e.cover || e.logo, post_id: e.post_id, phones: e.phones.length > 0, store: 'look',
  }
})
const qr = ref(''), copied = ref(false)
watch(() => own.value?.code, async code => { qr.value = code ? await QRCode.toDataURL(recLink(code), { margin: 1, width: 360 }).catch(() => '') : '' }, { immediate: true })
async function copyLink() { if (!own.value) return; await copyText(recLink(own.value.code)); copied.value = true; setTimeout(() => { copied.value = false }, 1500) }
function downloadQR() {
  if (!qr.value || !own.value) return
  const a = document.createElement('a')
  a.href = qr.value; a.download = `directory-${own.value.code}.png`; a.click()
}

const talk = ref<PostComment[]>([]), reply = reactive({ id: 0, body: '' }), reporting = reactive({ id: 0, reason: '' })
async function loadTalk() {
  const id = own.value?.post_id
  talk.value = []
  if (!id) return
  let l: PostComment[] = []
  try { l = (await storeComments(bid, id)).comments.slice(0, 20) } catch { /* none shown */ }
  // another brand's entry is on the page by now
  if (own.value?.post_id === id) talk.value = l
}
watch(() => own.value?.post_id, () => { reply.id = 0; reporting.id = 0; void loadTalk() })
async function sendReply(c: PostComment) {
  const b = reply.body.trim()
  if (!b || !own.value) return
  try { await storeReply(bid, own.value.post_id, b, c.id); reply.id = 0; reply.body = ''; await loadTalk() } catch (e) { say(communityError(e), true) }
}
async function fold(c: PostComment) {
  try { await foldComment(bid, c.id, !c.folded); await loadTalk() } catch (e) { say(communityError(e), true) }
}
async function sendReport(c: PostComment) {
  if (!reporting.reason) return
  try { await reportComment(bid, c.id, reporting.reason, ''); reporting.id = 0; reporting.reason = ''; say(t('yp.sm.reported')) } catch (e) { say(communityError(e), true) }
}
const hoursText = (e: StoreYp) => {
  if (e.hours.mode === '24h') return t('yp.hours.24h')
  const d = e.hours.days?.[0]?.[0]
  return d ? t('yp.sm.hours_day', { o: d[0], c: d[1] }) : t('yp.hours.none')
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="store-yp-page">
    <div class="ox-head">
      <div><h1>{{ t('yp.sm.nav') }}</h1><p class="ox-sub">{{ t('yp.sm.intro') }}</p></div>
      <BrandSeg v-if="brands.length > 1" v-model="brand" :brands="brands" />
    </div>
    <div v-if="note" class="banner" :class="noteBad ? 'bad' : 'ok'" data-testid="store-yp-note" :data-bad="noteBad || undefined">{{ note }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="!page && !error" class="muted">{{ t('loading') }}</div>
    <template v-else-if="page">
      <div v-if="page.mode !== 'open'" class="banner" data-testid="store-yp-mode">{{ t(page.mode === 'off' ? 'yp.sm.mode_off' : 'yp.sm.mode_view') }}</div>
      <section v-if="flagged.length" class="ox-panel sy-flags" data-testid="store-yp-flags">
        <div class="ox-panel-h"><h2>⚠ {{ t('yp.sm.flags_h') }}</h2><small class="muted">{{ t('yp.sm.flags_sub') }}</small></div>
        <div v-for="e in flagged" :key="e.code" class="sy-fl" data-testid="store-yp-flagged" :data-code="e.code">
          <b>{{ e.name }}</b>
          <template v-if="e.flags?.bar">
            <p class="sy-bar">{{ e.state === 'folded' ? t('yp.sm.bar_folded', { what: t('yp.fr.' + e.flags.bar) })
              : t('yp.sm.bar', { what: t('yp.fr.' + e.flags.bar), days: ypBarDays(e.flags.bar_days), d: e.flags.bar_until ? ypDate(e.flags.bar_until) : '' }) }}</p>
            <button type="button" class="btn primary small" data-testid="store-yp-still" @click="still(e)">{{ t('yp.sm.still') }}</button>
          </template>
          <div v-for="x in e.flags?.open ?? []" :key="x.id" class="sy-line" data-testid="store-yp-flag" :data-reason="x.reason">
            <div><b>{{ t('yp.flagged_x', { what: t('yp.fr.' + x.reason) }) }}</b>
              <small class="muted">{{ [ypDate(x.at), x.note, x.fix?.address ? t('yp.fix_addr', { v: x.fix.address }) : '', x.fix?.hours ? t('yp.fix_hours', { v: fixHours(x.fix.hours) }) : ''].filter(Boolean).join(' · ') }}</small></div>
            <span class="ox-ops"><button type="button" class="op" data-testid="store-yp-flag-ok" @click="settle(e, x.id)">{{ t('yp.sm.ignore') }}</button></span>
          </div>
          <p v-if="e.flags?.open.some(x => x.reason === 'wrong_address' || x.reason === 'wrong_hours')" class="muted small">ⓘ {{ t('yp.sm.flag_sync') }}</p>
        </div>
      </section>
      <div v-if="!own" class="ox-panel ox-empty" data-testid="store-yp-not-open">{{ t('yp.sm.not_open') }}</div>
      <div v-else class="sy-grid">
        <div class="ox-stack">
          <!-- ① the brand's own, or the one being edited -->
          <section class="ox-panel" data-testid="store-yp-form" :data-code="inForm?.code ?? 'new'">
            <div class="ox-panel-h">
              <h2><i v-if="!editing" class="n1">1</i>{{ editing === 'new' ? t('yp.sm.extra_new') : editing ? inForm?.name : t('yp.sm.own_h') }}</h2>
              <small v-if="!editing" class="muted">{{ t('yp.sm.own_sub', { brand: own.name }) }}</small>
              <span class="grow" />
              <label v-if="!editing" class="sy-show"><input type="checkbox" :checked="own.state !== 'paused'" :disabled="own.state !== 'live' && own.state !== 'paused'" data-testid="store-yp-show"
                @change="showOwn" /> {{ t('yp.sm.show') }}</label>
              <button v-else type="button" class="btn small" data-testid="store-yp-back" @click="editing = ''">{{ t('yp.sm.cancel') }}</button>
            </div>
            <div v-if="inForm && inForm.state !== 'live'" class="banner" data-testid="store-yp-state">{{ t('yp.sm.st.' + inForm.state) }}<template v-if="inForm.state === 'folded'"> · {{ t('yp.sm.folded_store') }}</template></div>
            <dl v-if="!editing" class="sy-sync">
              <div><dt>{{ t('yp.sm.f.name') }}</dt><dd data-testid="store-yp-name">{{ own.name }}</dd><small>{{ t('yp.sm.synced') }}</small></div>
              <div><dt>{{ t('yp.sm.f.address') }}</dt><dd>{{ own.address }}</dd><small>{{ t('yp.sm.synced') }}</small></div>
              <div><dt>{{ t('yp.sm.f.hours') }}</dt><dd>{{ hoursText(own) }}<template v-if="own.store_paused"> · {{ t('yp.open.paused') }}</template></dd><small>{{ t('yp.sm.synced') }}</small></div>
              <div><dt>{{ t('yp.sm.f.phone') }}</dt><dd>{{ own.phones.join('、') || t('yp.sm.no_phone') }}</dd><small>{{ t('yp.sm.synced') }}</small></div>
              <div><dt>{{ t('yp.sm.f.marks') }}</dt><dd><span v-for="m in own.marks" :key="m" class="sy-mark">{{ t('yp.mark.' + m) }}</span> <small class="muted">{{ t('yp.sm.marks_note') }}</small></dd></div>
            </dl>
            <p v-if="!editing" class="sy-tip">ⓘ {{ t('yp.sm.sync_tip') }}</p>
            <div v-if="!editing && (feedable(own) || own.feed === 'in' || own.feed === 'held')" class="sy-feed" data-testid="store-yp-feed-row" :data-feed="own.feed">
              <template v-if="feedable(own)"><span>{{ t('yp.sm.feed_tip') }}</span>
                <button type="button" class="btn small" data-testid="store-yp-feed" @click="toFeed(own)">{{ t('yp.to_feed') }}</button></template>
              <span v-else class="fed">✓ {{ t('yp.fed.' + own.feed) }}</span>
            </div>
            <form class="sy-form" @submit.prevent="save">
              <label v-if="editing"><span>{{ t('yp.sm.extra_name') }}</span>
                <input v-model="f.name" :maxlength="YP_NAME_MAX" :placeholder="t('yp.sm.extra_name_ph')" data-testid="store-yp-f-name" /></label>
              <label><span>{{ t('yp.sm.f.category') }}</span>
                <select v-model="f.category" data-testid="store-yp-f-category">
                  <option value="" disabled>{{ t('yp.sm.pick_cat') }}</option>
                  <optgroup v-for="top in cats" :key="top.slug" :label="catName(top)">
                    <option v-for="c in subs.filter(x => x.top === top.slug)" :key="c.slug" :value="c.slug">{{ catName(c.ref) }}</option>
                  </optgroup>
                </select>
                <small v-if="f.category" class="muted">{{ topOf(f.category) }}{{ catName(catRef(f.category)) }}</small></label>
              <label><span>{{ t('yp.sm.f.tagline') }}</span>
                <span class="sy-in"><input v-model="f.tagline" :maxlength="YP_TAGLINE_MAX" data-testid="store-yp-f-tagline" /><small class="muted">{{ [...f.tagline].length }}/{{ YP_TAGLINE_MAX }}</small></span></label>
              <div class="sy-row"><span>{{ t('yp.sm.f.langs') }}</span>
                <div class="ox-chips"><button v-for="l in HIRE_LANGS" :key="l" type="button" :class="{ on: f.langs.includes(l) }" :data-lang="l" @click="toggleLang(l)">{{ langNameYp(l) }}</button></div></div>
              <label><span>{{ t('yp.sm.f.price') }}</span><input v-model="f.price_note" :maxlength="YP_PRICE_MAX" :placeholder="t('yp.sm.f.price_ph')" data-testid="store-yp-f-price" /></label>
              <div class="sy-row"><span>{{ t('yp.sm.f.photos') }}</span>
                <div class="sy-pics">
                  <div v-for="(p, i) in f.photos" :key="p.url" class="ph"><img v-small="64" :src="p.url" alt="" /><button type="button" class="x" :aria-label="t('yp.sm.delete')" @click="f.photos.splice(i, 1)">×</button></div>
                  <button v-if="f.photos.length + uploading < YP_PHOTOS_MAX" type="button" class="add" data-testid="store-yp-f-pic" @click="picInput?.click()">＋</button>
                  <small class="muted">{{ uploading ? t('yp.sm.uploading') : t('yp.sm.photos_max', { n: YP_PHOTOS_MAX }) }}</small>
                  <input ref="picInput" type="file" accept="image/*" multiple hidden @change="addPics" />
                </div></div>
              <label><span>{{ t('yp.sm.f.intro') }}</span><textarea v-model="f.intro" rows="3" :maxlength="YP_INTRO_MAX" data-testid="store-yp-f-intro"></textarea></label>
              <label><span>{{ t('yp.sm.f.website') }}</span><input v-model="f.website" type="url" maxlength="200" placeholder="https://" /></label>
              <p v-if="editing" class="muted small">{{ t('yp.sm.extra_note') }}</p>
              <label v-if="editing === 'new'" class="sy-feed-ck" data-testid="store-yp-f-feed"><input v-model="feedNew" type="checkbox" data-testid="store-yp-f-feed-on" />
                <span><b>{{ t('yp.f.feed') }}</b><small class="muted">{{ t('yp.sm.feed_sub') }}</small></span></label>
              <p v-if="held" class="sy-held" data-testid="store-yp-held">{{ t('yp.sm.held') }}</p>
              <div class="sy-acts">
                <button v-if="inForm" type="button" class="btn" data-testid="store-yp-preview" @click="preview(inForm)">{{ t('yp.sm.preview') }}</button>
                <button class="btn primary" :disabled="busy || uploading > 0 || !f.category || (!!editing && [...f.name.trim()].length < 2)" data-testid="store-yp-save">
                  {{ editing === 'new' ? t('yp.sm.create') : t('yp.sm.save') }}</button>
              </div>
            </form>
          </section>

          <!-- ② the others, and claiming -->
          <section class="ox-panel" data-testid="store-yp-extras">
            <div class="ox-panel-h">
              <h2><i class="n1">2</i>{{ t('yp.sm.extras_h') }}</h2><small class="muted">{{ t('yp.sm.extras_sub', { n: page.extras_max }) }}</small>
              <span class="grow" />
              <button type="button" class="btn small" :disabled="!canList || extras.length >= page.extras_max" data-testid="store-yp-new" @click="editing = 'new'">＋ {{ t('yp.sm.extra_new') }}</button>
              <button type="button" class="btn small" :disabled="!canList" data-testid="store-yp-claim" @click="openClaim">{{ t('yp.sm.claim') }}</button>
            </div>
            <div v-if="claiming" class="sy-claim" data-testid="store-yp-claimables">
              <p class="muted small">{{ t('yp.sm.claim_sub') }}</p>
              <div v-if="!claimables" class="muted">{{ t('loading') }}</div>
              <p v-else-if="!claimables.length" class="muted small" data-testid="store-yp-claim-none">{{ t('yp.sm.claim_none') }}</p>
              <div v-for="x in claimables ?? []" :key="x.code" class="sy-line" data-testid="store-yp-claimable" :data-code="x.code">
                <div><b>{{ x.name }}</b><small class="muted">{{ [x.address, t('yp.sm.recs_n', { n: x.recs }), t('yp.sm.claim_why.' + x.why)].filter(Boolean).join(' · ') }}</small></div>
                <span class="ox-ops"><a :href="`/directory/${x.code}`" target="_blank" rel="noopener" class="op">{{ t('yp.sm.preview') }}</a>
                  <button type="button" class="op red" :disabled="busy" data-testid="store-yp-claim-go" @click="claim(x)">{{ t('yp.sm.claim_go') }}</button></span>
              </div>
            </div>
            <p v-if="!extras.length" class="muted small" data-testid="store-yp-extras-none">{{ t('yp.sm.extras_none') }}</p>
            <div v-for="e in extras" :key="e.code" class="sy-line" data-testid="store-yp-extra" :data-code="e.code" :data-state="e.state">
              <div><b>{{ e.name }}</b><small class="muted">{{ topOf(e.category) }}{{ catName(catRef(e.category)) }}<template v-if="e.tagline"> · {{ e.tagline }}</template></small></div>
              <span class="ox-pill plain" :class="{ ok: e.state === 'live', warn: e.state === 'review' }">{{ t('yp.sm.st.' + e.state) }}</span>
              <small class="muted nw">{{ t('yp.sm.recs_comments', { r: e.recs, c: e.comments }) }}</small>
              <span class="ox-ops">
                <button type="button" class="op red" data-testid="store-yp-extra-edit" @click="editing = e.code">{{ t('yp.sm.edit') }}</button>
                <button v-if="feedable(e)" type="button" class="op" data-testid="store-yp-extra-feed" @click="toFeed(e)">{{ t('yp.to_feed') }}</button>
                <span v-else-if="e.feed === 'in' || e.feed === 'held'" class="op fed" data-testid="store-yp-extra-fed">{{ t('yp.fed.' + e.feed) }}</span>
                <button v-if="e.state === 'live'" type="button" class="op" data-testid="store-yp-extra-off" @click="pause(e, true)">{{ t('yp.sm.off') }}</button>
                <button v-else-if="e.state === 'paused'" type="button" class="op" data-testid="store-yp-extra-on" @click="pause(e, false)">{{ t('yp.sm.on') }}</button>
                <button type="button" class="op bad" data-testid="store-yp-extra-delete" @click="remove(e)">{{ t('yp.sm.delete') }}</button>
              </span>
            </div>
          </section>
        </div>

        <div class="ox-stack">
          <section class="ox-panel">
            <div class="ox-panel-h"><h2>{{ t('yp.sm.look_h') }}</h2><small class="muted">{{ t('yp.sm.look_sub') }}</small></div>
            <div class="sy-look" data-testid="store-yp-look"><YpItem v-if="look" :e="look" still /></div>
          </section>

          <section class="ox-panel" data-testid="store-yp-stats">
            <div class="ox-panel-h"><h2><i class="n1">3</i>{{ t('yp.sm.stats_h') }}</h2><span class="grow" />
              <div class="ox-views"><button type="button" :class="{ on: span === 'week' }" @click="span = 'week'">{{ t('yp.sm.week') }}</button>
                <button type="button" :class="{ on: span === 'month' }" @click="span = 'month'">{{ t('yp.sm.month') }}</button></div></div>
            <div class="sy-stats">
              <div v-for="k in STATS" :key="k" class="ox-stat" :data-stat="k"><span class="v">{{ statOf(k).toLocaleString() }}</span><span class="l">{{ t('yp.sm.s.' + k) }}</span></div>
            </div>
            <p class="muted small">{{ t('yp.sm.stats_note') }}</p>
          </section>

          <section class="ox-panel" data-testid="store-yp-rec">
            <div class="ox-panel-h"><h2><i class="n1">4</i>{{ t('yp.sm.rec_h') }}</h2></div>
            <div class="sy-rec">
              <img v-if="qr" :src="qr" alt="" class="sy-qr" data-testid="store-yp-qr" />
              <div><p>{{ t('yp.sm.rec_note') }}</p>
                <p><b class="bad">{{ t('yp.sm.rec_warn') }}</b>{{ t('yp.sm.rec_warn_d') }}</p></div>
            </div>
            <div class="sy-acts start">
              <button type="button" class="btn small" data-testid="store-yp-copy" @click="copyLink">{{ copied ? t('yp.sm.copied') : t('yp.sm.copy') }}</button>
              <button type="button" class="btn small" :disabled="!qr" @click="downloadQR">{{ t('yp.sm.qr') }}</button>
            </div>
          </section>

          <section class="ox-panel" data-testid="store-yp-talk">
            <div class="ox-panel-h"><h2><i class="n1">5</i>{{ t('yp.sm.talk_h') }}</h2><small class="muted">{{ own.comments }}</small></div>
            <p v-if="!talk.length" class="muted small">{{ t('yp.sm.talk_none') }}</p>
            <div v-for="c in talk" :key="c.id" class="sy-cm" :class="{ folded: c.folded }" data-testid="store-yp-comment" :data-id="c.id">
              <div class="hd"><b>{{ c.author.kind === 'brand' ? t('yp.sm.store_reply') : c.author.name }}</b><small class="muted"> · {{ when(c.at) }}</small></div>
              <p>{{ c.body }}</p>
              <span v-if="c.author.kind !== 'brand'" class="ox-ops">
                <button type="button" class="op red" data-testid="store-yp-reply" @click="reply.id = c.id; reply.body = ''">{{ t('yp.sm.reply') }}</button>
                <button type="button" class="op" data-testid="store-yp-fold" @click="fold(c)">{{ c.folded ? t('yp.sm.unfold') : t('yp.sm.fold') }}</button>
                <button type="button" class="op bad" @click="reporting.id = c.id; reporting.reason = ''">{{ t('yp.sm.report') }}</button>
              </span>
              <form v-if="reply.id === c.id" class="sy-say" @submit.prevent="sendReply(c)">
                <input v-model="reply.body" maxlength="300" :placeholder="t('yp.sm.reply_ph')" data-testid="store-yp-reply-text" />
                <button class="btn small primary" :disabled="!reply.body.trim()" data-testid="store-yp-reply-send">{{ t('yp.sm.send') }}</button>
              </form>
              <div v-if="reporting.id === c.id" class="sy-say">
                <select v-model="reporting.reason"><option value="" disabled>{{ t('fd.report') }}</option>
                  <option v-for="r in REPORT_REASONS" :key="r" :value="r">{{ t('fd.r.' + r) }}</option></select>
                <button type="button" class="btn small primary" :disabled="!reporting.reason" @click="sendReport(c)">{{ t('yp.sm.report') }}</button>
                <button type="button" class="btn small link" @click="reporting.id = 0">{{ t('yp.sm.cancel') }}</button>
              </div>
            </div>
            <p class="muted small">{{ t('yp.sm.talk_note') }}</p>
          </section>
        </div>
      </div>
    </template>
  </div>
  </div>
</template>

<style scoped>
.sy-grid { display: grid; grid-template-columns: minmax(0, 1.55fr) minmax(300px, 1fr); gap: 14px; align-items: start; }
.n1 { font-style: normal; display: inline-grid; place-items: center; width: 24px; height: 24px; border-radius: 50%; background: #2f6fde; color: #fff; font-size: 13px; font-weight: 700; }
.sy-show { display: inline-flex; align-items: center; gap: 6px; font-size: 14px; cursor: pointer; }
.sy-sync { margin: 0 0 10px; display: grid; gap: 6px; }
.sy-sync > div { display: grid; grid-template-columns: 96px minmax(0, 1fr) auto; gap: 10px; align-items: baseline; font-size: 14px; }
.sy-sync dt { color: var(--muted); }
.sy-sync dd { margin: 0; overflow-wrap: anywhere; }
.sy-sync > div > small { color: var(--muted); font-size: 12px; white-space: nowrap; }
.sy-mark { display: inline-block; background: #fbe7b3; color: #7a1d14; border-radius: 4px; padding: 0 6px; font-size: 12.5px; margin-inline-end: 4px; }
.sy-tip { margin: 0 0 12px; background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 12px; color: #7a4c00; font-size: 13.5px; }
.sy-form { display: grid; gap: 12px; }
.sy-form > label, .sy-row { display: grid; grid-template-columns: 96px minmax(0, 1fr); gap: 10px; align-items: start; font-size: 14px; }
.sy-form > label > span:first-child, .sy-row > span:first-child { color: #5b4636; padding-top: 8px; }
.sy-form > label > small { grid-column: 2; margin-top: -6px; }
.sy-form input, .sy-form select, .sy-form textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; background: #fff; width: 100%; box-sizing: border-box; }
.sy-in { display: flex; gap: 8px; align-items: center; }
.sy-in input { flex: 1; }
.sy-pics { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.sy-pics .ph { position: relative; width: 64px; height: 64px; border-radius: 8px; overflow: hidden; }
.sy-pics .ph img { width: 100%; height: 100%; object-fit: cover; display: block; }
.sy-pics .x { position: absolute; top: 2px; inset-inline-end: 2px; border: 0; width: 20px; height: 20px; border-radius: 50%; background: rgba(0, 0, 0, .55); color: #fff; cursor: pointer; line-height: 1; padding: 0; min-height: 0; }
.sy-pics .add { width: 64px; height: 64px; border: 1px dashed #c9b49b; border-radius: 8px; background: #fff; font-size: 22px; cursor: pointer; color: #6f5a4b; }
.sy-held { margin: 0; color: #a15c07; font-size: 13.5px; }
.sy-feed { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; margin: 0 0 12px; padding: 8px 12px; border: 1px solid #e3d5c0; border-radius: 10px; font-size: 13.5px; color: #5b4636; }
.sy-feed span:first-child { flex: 1 1 240px; }
.fed { color: #3554a5; }
.sy-feed-ck { display: flex; align-items: flex-start; gap: 8px; padding: 10px 12px; border: 1px solid #ead9c4; border-radius: 10px; background: #fffaf2; font-size: 14px; }
.sy-feed-ck input { width: 18px; height: 18px; accent-color: var(--red); flex: none; margin-top: 2px; }
.sy-feed-ck span { display: grid; gap: 2px; }
.sy-feed-ck small { font-size: 12.5px; line-height: 1.5; }
.sy-acts { display: flex; gap: 10px; justify-content: flex-end; flex-wrap: wrap; }
.sy-acts.start { justify-content: flex-start; margin-top: 10px; }
.sy-claim { background: #faf6ef; border-radius: 10px; padding: 10px 12px; margin-bottom: 10px; }
.sy-claim > p { margin: 0 0 6px; }
.sy-line { display: flex; flex-wrap: wrap; gap: 6px 12px; align-items: center; padding: 10px 0; border-bottom: 1px solid var(--line); }
.sy-line:last-child { border-bottom: 0; }
.sy-line > div { flex: 1 1 240px; min-width: 0; display: grid; gap: 2px; }
.sy-line > div b { overflow-wrap: anywhere; }
.nw { white-space: nowrap; }
.sy-look { --paper: #fff; --muted: #8a7765; --red: #a02c20; background: #f7efe4; border-radius: 12px; padding: 10px; }
.sy-stats { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin-bottom: 8px; }
.sy-stats .ox-stat { padding: 10px 12px; }
.sy-stats .ox-stat .v { font-size: 20px; }
.sy-stats .ox-stat .l { font-size: 12.5px; }
.sy-rec { display: flex; gap: 12px; align-items: flex-start; font-size: 13.5px; }
.sy-rec p { margin: 0 0 6px; line-height: 1.6; }
.sy-qr { width: 108px; height: 108px; flex: none; border: 1px solid var(--line); border-radius: 8px; }
.bad { color: var(--bad, #b3261e); }
.sy-cm { padding: 8px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
.sy-cm.folded { opacity: .55; }
.sy-cm p { margin: 2px 0 4px; white-space: pre-wrap; overflow-wrap: anywhere; }
.sy-cm .ox-ops { justify-content: flex-start; }
.sy-say { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 6px; }
.sy-say input, .sy-say select { flex: 1; min-width: 140px; font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; }
@media (max-width: 1100px) { .sy-grid { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 640px) {
  .sy-form > label, .sy-row, .sy-sync > div { grid-template-columns: minmax(0, 1fr); gap: 4px; }
  .sy-form > label > span:first-child, .sy-row > span:first-child { padding-top: 0; }
  .sy-form > label > small { grid-column: 1; margin-top: 0; }
  .sy-sync > div > small { display: none; }
  .sy-stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
.sy-flags { margin-bottom: 14px; border: 1px solid #f0d49a; background: #fffaf0; }
.sy-fl { display: grid; gap: 6px; justify-items: start; padding: 8px 0; border-top: 1px solid #f3e6c8; }
.sy-fl > .sy-line { justify-self: stretch; }
.sy-bar { margin: 0; color: #7a4c00; font-size: 13.5px; line-height: 1.6; }
</style>
