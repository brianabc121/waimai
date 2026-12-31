<script setup lang="ts">
// Listing something, or changing a listing (docs/SECONDHAND_JOBS_DESIGN.md
// §6.3, screen 04). The first time, what is missing comes first (the age,
// the rules, a name, an order); then the pictures (drawn again in the
// browser, so the place they were taken is gone), the title, kind, how worn,
// a price or given away, the description, how to deal, the rough place and
// "回国清仓". The server checks it all again; a banned thing or a contact
// comes back with what to change.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { currencySymbol, intlTag, t } from '../../i18n'
import { ymd } from '../../seekerCard'
import { LISTING_PHOTOS_MAX, catName, condName, createListing, editListing, fillListing, marketError, marketForm, myListing, type ListingIn, type ListingPhoto, type MarketForm } from '../../market'
import { mall, regionName, shortPlace } from '../../mall'
import { newKey } from '../../api'
import { joinCommunity, myCommunity } from '../../posts'
import { postPhoto } from '../../plaza'
import PlacePicker from '../PlacePicker.vue'
import type { Picked } from '../../picked'
import PlazaPage from '../plaza/PlazaPage.vue'

const props = defineProps<{ id?: string }>()
const router = useRouter()
const editing = computed(() => !!props.id)
const form = ref<MarketForm | null>(null)
const error = ref(''), busy = ref(false), filling = ref(false), filled = ref(''), uploading = ref(0), showBanned = ref(false), picking = ref(false)
const gate = reactive({ age: false, rules: false, nickname: '', error: '' })
const f = reactive({
  category: '', title: '', body: '', condition: '', price: '', free: false, haggle: false, deliver: false, deliver_note: '',
  leaving: false, leaving_on: '', photos: [] as ListingPhoto[], lat: 0, lng: 0, area: '',
  // TG84: where to meet, what it cost new, the month bought; none a must
  meet_note: '', orig_price: '', bought_on: '',
})
let key = newKey()

const gateNeed = computed(() => (form.value?.need ?? []).filter(n => n === 'age' || n === 'rules' || n === 'name'))
const blocker = computed(() => (form.value?.need ?? []).find(n => n === 'order' || n === 'phone' || n === 'stopped') ?? '')
const cur = computed(() => currencySymbol(form.value?.currency ?? ''))
// "回国清仓" needs its day, or it would go without a word (F11b-22)
const ready = computed(() => f.photos.length > 0 && f.title.trim() && f.category && f.condition && (f.free || Number(f.price) > 0) && f.lat && f.lng && !uploading.value &&
  (!f.leaving || !!f.leaving_on))
// today on this device, not in UTC (F11b-21)
const today = ymd(new Date())

function here() {
  const l = mall.loc
  if (l?.lat != null && l?.lng != null) {
    f.lat = l.lat; f.lng = l.lng
    if (!f.area) f.area = shortPlace(l.name || regionName(l.region)).slice(0, 60)
  }
}
async function load() {
  error.value = ''
  try {
    const l = mall.loc
    form.value = await marketForm(l?.lat ?? undefined, l?.lng ?? undefined)
    if (gateNeed.value.length) {
      const me = await myCommunity().catch(() => null)
      Object.assign(gate, { age: !form.value.need.includes('age'), rules: !form.value.need.includes('rules'), nickname: me?.nickname ?? '' })
    }
  } catch (e) { error.value = marketError(e) }
}
onMounted(async () => {
  await load()
  if (props.id) {
    try {
      const x = await myListing(Number(props.id))
      Object.assign(f, {
        category: x.category, title: x.title, body: x.body, condition: x.condition, price: x.free ? '' : String(x.price / 100), free: x.free, haggle: x.haggle,
        deliver: x.deliver, deliver_note: x.deliver_note, leaving: !!x.leaving_on, leaving_on: x.leaving_on, photos: x.photos, lat: x.lat, lng: x.lng, area: x.area,
        meet_note: x.meet_note ?? '', orig_price: x.orig_price ? String(x.orig_price / 100) : '', bought_on: x.bought_on ?? '',
      })
    } catch (e) { error.value = marketError(e) }
  } else here()
})

async function join() {
  if (!gate.age || !gate.rules || !form.value) return
  gate.error = ''
  try { await joinCommunity(gate.nickname.trim(), form.value.age_min); await load() } catch (e) { gate.error = marketError(e) }
}

async function addPhotos(e: Event) {
  const input = e.target as HTMLInputElement
  // the pictures still going up count too: two quick picks stay within the most (F11b-23)
  const files = [...(input.files ?? [])].slice(0, Math.max(0, LISTING_PHOTOS_MAX - f.photos.length - uploading.value))
  input.value = ''
  uploading.value += files.length
  for (const file of files) {
    try {
      const p = await postPhoto(file)
      if (f.photos.length < LISTING_PHOTOS_MAX) f.photos.push(p)
    } catch { error.value = t('xz.e.photo') }
    uploading.value--
  }
}
// "帮我填" (§7.1): the first picture read for a draft; the seller checks it,
// and the price is theirs to set
async function fill() {
  const p = f.photos[0]
  if (!p || filling.value) return
  filling.value = true; filled.value = ''; error.value = ''
  try {
    const d = await fillListing(p.url)
    if (d.category && form.value?.categories.includes(d.category)) f.category = d.category
    if (d.condition && form.value?.conditions.includes(d.condition)) f.condition = d.condition
    if (d.title) f.title = d.title
    if (d.body && (!f.body.trim() || confirm(t('xz.fill_replace')))) f.body = d.body
    filled.value = t('xz.filled')
  } catch (e) { error.value = marketError(e) }
  filling.value = false
}
function dropPhoto(i: number) { f.photos.splice(i, 1) }
function first(i: number) { if (i > 0) f.photos.unshift(...f.photos.splice(i, 1)) }
function picked(p: Picked) {
  f.lat = p.lat; f.lng = p.lng
  if (p.name) f.area = shortPlace(p.name).slice(0, 60)
  picking.value = false
}

function body(): ListingIn {
  return {
    category: f.category, title: f.title.trim(), body: f.body.trim(), condition: f.condition, price: f.free ? 0 : Math.round(Number(f.price) * 100),
    free: f.free, haggle: f.haggle && !f.free, deliver: f.deliver, deliver_note: f.deliver ? f.deliver_note.trim() : '',
    leaving_on: f.leaving ? f.leaving_on : '', photos: f.photos, lat: f.lat, lng: f.lng, area: f.area.trim(),
    meet_note: f.meet_note.trim(), orig_price: Number(f.orig_price) > 0 ? Math.round(Number(f.orig_price) * 100) : 0, bought_on: f.bought_on,
  }
}
// Firefox's and Safari's month boxes on a computer are plain ones, where
// anything can be typed: "2024年3月" was sent and turned down with the
// server's own English (review bea0966 F11b…-8)
const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/
async function publish() {
  if (!ready.value || busy.value) return
  f.bought_on = f.bought_on.trim()
  if (f.bought_on && (!MONTH.test(f.bought_on) || f.bought_on > today.slice(0, 7))) { error.value = t('xz.e.bought', { m: today.slice(0, 7) }); return }
  busy.value = true; error.value = ''; showBanned.value = false
  try {
    const out = props.id ? await editListing(Number(props.id), body()) : await createListing(body(), key)
    key = newKey()
    void router.replace({ path: `/market/${out.id}`, query: out.status === 'pending' ? { held: '1' } : {} })
  } catch (e) {
    error.value = marketError(e)
    showBanned.value = (e as { code?: string })?.code === 'LISTING_BANNED'
  }
  busy.value = false
}
</script>

<template>
  <PlazaPage channel="market" :title="editing ? t('xz.edit_title') : t('xz.new')" back="/market" :open="false" narrow tab="me">
    <template #right><button v-if="form && !gateNeed.length && !blocker" type="button" class="pub" :disabled="!ready || busy" data-testid="listing-publish-top" @click="publish">{{ editing ? t('xz.save') : t('xz.publish') }}</button></template>
    <div v-if="!form && !error" class="muted">{{ t('loading') }}</div>
    <div v-if="error && !form" class="banner bad">{{ error }}</div>
    <template v-if="form">
      <div v-if="form.market !== 'open'" class="card empty" data-testid="listing-form-closed">{{ form.market === 'off' ? t('xz.off') : t('xz.view_only') }}</div>

      <!-- the first time (§6.3) -->
      <form v-else-if="gateNeed.length" class="card gate" data-testid="listing-gate" @submit.prevent="join">
        <h3>{{ t('xz.gate') }}</h3>
        <p class="small muted">{{ t('xz.gate_sub') }}</p>
        <div class="gi done"><span>✓</span><b>{{ t('xz.g.login') }}</b></div>
        <label class="gi"><span>{{ gate.nickname.trim() || !gateNeed.includes('name') ? '✓' : '○' }}</span><b>{{ t('xz.g.name') }}</b>
          <input v-model="gate.nickname" maxlength="20" class="nick" data-testid="gate-nickname" /></label>
        <label class="gi"><span>{{ gate.age ? '✓' : '○' }}</span><b>{{ t('xz.g.age', { n: form.age_min }) }}<small>{{ t('xz.g.age_sub') }}</small></b>
          <input v-model="gate.age" type="checkbox" data-testid="gate-age" /></label>
        <label class="gi"><span>{{ gate.rules ? '✓' : '○' }}</span><b>{{ t('xz.g.rules') }}<small><a href="/me/rules" target="_blank" rel="noopener">{{ t('xz.f_banned') }}</a></small></b>
          <input v-model="gate.rules" type="checkbox" data-testid="gate-rules" /></label>
        <div class="gi" :class="{ done: !form.need.includes('order') }"><span>{{ form.need.includes('order') ? '○' : '✓' }}</span><b>{{ t('xz.g.order') }}</b></div>
        <div v-if="gate.error" class="banner bad small">{{ gate.error }}</div>
        <button class="btn primary block" :disabled="!gate.age || !gate.rules" data-testid="gate-go">{{ t('xz.g.go') }}</button>
        <router-link v-if="form.need.includes('order')" to="/" class="small linkish">{{ t('xz.g.no_order') }} ›</router-link>
      </form>

      <div v-else-if="blocker" class="card empty" data-testid="listing-blocked" :data-need="blocker">
        <template v-if="blocker === 'order'">{{ t('xz.e.need_order') }}<br /><router-link to="/" class="linkish">{{ t('xz.g.no_order') }} ›</router-link></template>
        <template v-else-if="blocker === 'phone'">{{ t('xz.g.phone', { prefix: form.phone_prefix ?? '' }) }}</template>
        <template v-else>{{ form.stopped_until ? t('xz.e.stopped', { day: new Date(form.stopped_until).toLocaleDateString(intlTag()) }) : t('xz.e.stopped_forever') }}</template>
      </div>

      <form v-else class="lform" data-testid="listing-form" @submit.prevent="publish">
        <div class="photos">
          <div v-for="(p, i) in f.photos" :key="p.url" class="ph" :class="{ cover: i === 0 }" data-testid="listing-photo">
            <img v-small="200" :src="p.url" alt="" @click="first(i)" />
            <button type="button" class="x" :aria-label="t('xz.delete')" @click="dropPhoto(i)">×</button>
          </div>
          <label v-if="f.photos.length + uploading < LISTING_PHOTOS_MAX" class="ph add" data-testid="listing-photo-add">
            <input type="file" accept="image/*" multiple hidden data-testid="listing-photo-input" @change="addPhotos" />
            <span>📷</span><small>{{ uploading ? t('loading') : t('xz.photos_n', { n: f.photos.length, max: LISTING_PHOTOS_MAX }) }}</small>
          </label>
        </div>
        <p class="small muted">🔒 {{ t('xz.photos_hint') }}</p>
        <div v-if="form.fill && f.photos.length && !editing" class="fillrow" data-testid="listing-fill-row">
          <button type="button" class="btn small" :disabled="filling || !!uploading" data-testid="listing-fill" @click="fill">✨ {{ filling ? t('xz.filling') : t('xz.fill') }}</button>
          <small class="muted">{{ filled || t('xz.fill_hint') }}</small>
        </div>

        <label class="fld"><span>{{ t('xz.f_title') }}</span>
          <input v-model="f.title" maxlength="30" :placeholder="t('xz.f_title_ph')" data-testid="listing-title" /></label>
        <div class="fld col"><span>{{ t('xz.f_cat') }}</span>
          <div class="chips"><button v-for="c in form.categories" :key="c" type="button" :class="{ on: f.category === c }" :data-cat="c" @click="f.category = c">{{ catName(c) }}</button></div></div>
        <div class="fld col"><span>{{ t('xz.f_cond') }}</span>
          <div class="chips"><button v-for="c in form.conditions" :key="c" type="button" :class="{ on: f.condition === c }" :data-cond="c" @click="f.condition = c">{{ condName(c) }}</button></div></div>
        <div class="fld"><span>{{ t('xz.f_price') }}</span>
          <div class="price"><b>{{ cur }}</b><input v-model="f.price" type="number" min="0" step="0.01" inputmode="decimal" :disabled="f.free" data-testid="listing-price-input" />
            <label><input v-model="f.haggle" type="checkbox" :disabled="f.free" />{{ t('xz.f_haggle') }}</label>
            <label><input v-model="f.free" type="checkbox" data-testid="listing-free" />{{ t('xz.f_free') }}</label></div></div>
        <label class="fld col"><span>{{ t('xz.f_body') }}</span>
          <textarea v-model="f.body" rows="5" maxlength="1000" :placeholder="t('xz.f_body_ph')" data-testid="listing-body-input"></textarea></label>
        <div class="fld col"><span>{{ t('xz.f_how') }}</span>
          <p class="fixed">✓ {{ t('xz.face') }}</p>
          <label class="ck"><input v-model="f.deliver" type="checkbox" data-testid="listing-deliver" />{{ t('xz.f_deliver') }}</label>
          <input v-if="f.deliver" v-model="f.deliver_note" maxlength="60" :placeholder="t('xz.f_deliver_ph')" />
          <label class="row"><span class="small muted">{{ t('xz.f_meet') }}</span><input v-model="f.meet_note" maxlength="60" :placeholder="t('xz.f_meet_ph')" data-testid="listing-meet" /></label></div>
        <div class="fld col"><div class="two">
          <label class="col"><span class="small muted">{{ t('xz.f_orig') }}</span>
            <span class="price"><b>{{ cur }}</b><input v-model="f.orig_price" type="number" min="0" step="0.01" inputmode="decimal" data-testid="listing-orig" /></span></label>
          <label class="col"><span class="small muted">{{ t('xz.f_bought') }}</span><input v-model="f.bought_on" type="month" :max="today.slice(0, 7)" placeholder="YYYY-MM" data-testid="listing-bought" /></label></div>
          <small class="muted">{{ t('xz.f_more_hint') }}</small></div>
        <div class="fld col"><span>{{ t('xz.f_where') }}</span>
          <input v-model="f.area" maxlength="60" :placeholder="t('xz.f_area')" data-testid="listing-area" />
          <small class="muted">{{ t('xz.f_where_hint') }}</small>
          <div class="row"><button type="button" class="btn small" data-testid="listing-here" @click="f.area = ''; here()">{{ t('xz.f_here') }}</button>
            <button type="button" class="btn small" @click="picking = true">{{ t('xz.f_pick') }}</button></div></div>
        <div class="fld col"><label class="ck sw"><span>{{ t('xz.f_leaving') }}</span><input v-model="f.leaving" type="checkbox" data-testid="listing-leaving" /></label>
          <label v-if="f.leaving" class="row"><span class="small muted">{{ t('xz.f_leaving_on') }}</span><input v-model="f.leaving_on" type="date" :min="today" data-testid="listing-leaving-on" /></label>
          <small v-if="f.leaving && !f.leaving_on" class="bad small" data-testid="listing-leaving-need">{{ t('xz.f_leaving_need') }}</small></div>

        <p class="small muted">{{ t('xz.f_level', { n: Math.max(0, form.today_max - form.today) }) }}<template v-if="form.held && !editing"> · {{ t('xz.held') }}</template>
          · <button type="button" class="linkish" @click="showBanned = !showBanned">{{ t('xz.f_banned') }}</button></p>
        <div v-if="showBanned" class="card banned small" data-testid="listing-banned-list">{{ t('xz.banned_list') }}</div>
        <div v-if="error" class="banner bad" data-testid="listing-form-error">⚠ {{ error }}</div>
        <button class="btn primary block" :disabled="!ready || busy" data-testid="listing-publish">{{ editing ? t('xz.save') : t('xz.publish') }}</button>
      </form>
    </template>
    <div v-if="picking" class="sheet-mask pickm" @click.self="picking = false">
      <div class="sheet tall"><PlacePicker :start="f.lat ? { lat: f.lat, lng: f.lng } : null" keepable @done="picked" @close="picking = false" /></div>
    </div>
  </PlazaPage>
</template>

<style scoped>
.pub { border: 0; background: #fff; color: var(--red, #9b1c1c); font-weight: 700; border-radius: 8px; padding: 5px 12px; cursor: pointer; }
.pub:disabled { opacity: .5; }
@media (min-width: 768px) { .pub { background: var(--red, #9b1c1c); color: #fff; } }
.fillrow { display: flex; align-items: center; gap: 10px; background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; }
.fillrow .btn { flex: none; }
.fillrow small { line-height: 1.5; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.gate { display: grid; gap: 4px; }
.gate h3 { margin: 0; }
.gi { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; }
.gi > span { flex: none; width: 20px; color: #23784b; font-weight: 700; }
.gi b { flex: 1; display: grid; font-weight: 500; }
.gi b small { font-weight: 400; color: var(--muted); font-size: 12px; }
.gi input[type=checkbox] { width: 20px; height: 20px; accent-color: var(--red, #9b1c1c); }
.gi .nick { width: 40%; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; }
.gate .btn { margin-top: 10px; }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; font: inherit; padding: 0; text-align: center; }
.lform { display: grid; gap: 12px; }
.photos { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.ph { position: relative; aspect-ratio: 1; border-radius: 10px; overflow: hidden; background: #efe6d8; }
.ph img { width: 100%; height: 100%; object-fit: cover; display: block; cursor: pointer; }
.ph.cover::after { content: ''; position: absolute; inset: 0; box-shadow: inset 0 0 0 3px var(--gold, #d8a64a); border-radius: 10px; pointer-events: none; }
.ph .x { position: absolute; top: 4px; right: 4px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: rgba(40, 28, 20, .65); color: #fff; cursor: pointer; line-height: 1; }
.ph.add { display: grid; place-content: center; justify-items: center; gap: 4px; border: 1.5px dashed #d9c6a8; background: #fffaf2; cursor: pointer; color: var(--muted); }
.ph.add span { font-size: 22px; }
.fld { display: grid; grid-template-columns: 72px minmax(0, 1fr); align-items: center; gap: 10px; background: var(--paper, #fff); border-radius: 12px; padding: 10px 12px; }
.fld.col { grid-template-columns: minmax(0, 1fr); gap: 8px; }
.fld > span { color: var(--muted); font-size: 14px; }
.fld input:not([type=checkbox]), .fld textarea { width: 100%; box-sizing: border-box; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.fld textarea { resize: vertical; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 12px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.price { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.two { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 10px; }
.two .col { display: grid; gap: 4px; }
.two .price { flex-wrap: nowrap; }
.price b { color: var(--red, #9b1c1c); }
.price input[type=number] { flex: 1; min-width: 90px; }
.price label, .ck { display: flex; align-items: center; gap: 6px; font-size: 14px; white-space: nowrap; }
.ck input, .price label input { width: 18px; height: 18px; accent-color: var(--red, #9b1c1c); }
.ck.sw { justify-content: space-between; }
.fixed { margin: 0; color: #23784b; font-size: 14px; }
.row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.banned { line-height: 1.7; color: #7a4c00; background: #fff8e8 !important; }
.pickm { z-index: 90; }
.sheet.tall { height: min(90vh, 720px); display: flex; flex-direction: column; }
.bad { color: var(--red, #9b1c1c); }
</style>
