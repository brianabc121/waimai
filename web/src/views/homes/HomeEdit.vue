<script setup lang="ts">
// Listing a home and changing it, /homes/new and /homes/<码>/edit
// (docs/HOMES_DESIGN.md §7, FY20–FY32, 效果图 04): four steps. 1 to rent or
// to sell, how it is let and who lists it (one's own only: an agent lists as a
// store, which comes with the second batch); 2 the photos (the first a real
// room), the floor plans and the videos; 3 where (a building's point, or a
// circle for a house) and the home; 4 the price, what one pays on moving in
// (the country's caps), what to know before signing, the title and the words,
// the number and the notes, with the card as the list will show it. First the
// community's gate, a picture of oneself, and the platform's decisions.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, newKey } from '../../api'
import { customer } from '../../customer'
import { locale, t } from '../../i18n'
import { mall, shortPlace } from '../../mall'
import { shrink } from '../../photo'
import type { Picked } from '../../picked'
import { postPhoto, type PostPhoto } from '../../plaza'
import { useOwnVideo } from '../../video/ours'
import { job, oncemore, PERSON } from '../../video/send'
import VideoCard from '../../video/VideoCard.vue'
import {
  HOUSE_FEE_HOWS, HOUSE_FURNISH, HOUSE_INTRO_MAX, HOUSE_LANGS, HOUSE_MESSENGERS, HOUSE_RENT_KINDS, HOUSE_ROLES, HOUSE_TITLE_MAX, HOUSE_VIDEO_NAMES,
  createHouse, editHouse, homesError, houseForm, houseMoney, langLabel, myHouse,
  type HouseCard, type HouseDeal, type HouseForm, type HouseIn, type HouseVideo,
} from '../../homes'
import { saveAvatar } from '../me/me'
import MeetupGate from '../meetups/MeetupGate.vue'
import PlacePicker from '../PlacePicker.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import HomeCard from './HomeCard.vue'

type FeeName = 'assoc' | 'utilities' | 'internet' | 'parking'
const props = defineProps<{ code?: string }>()
const router = useRouter()
const editing = computed(() => !!props.code)
const form = ref<HouseForm | null>(null)
const step = ref(1), error = ref(''), busy = ref(false), uploading = ref(0), picking = ref(false), notesOK = ref(false), avatarBusy = ref(false)
const status = ref('')
let key = newKey()
const fee = () => ({ how: '', amount: '' })
const f = reactive({
  deal: 'rent' as HouseDeal, kind: 'whole', role: 'owner',
  photos: [] as PostPhoto[], plans: [] as PostPhoto[], videos: [] as HouseVideo[], vname: 'tour' as HouseVideo['name'],
  building: '', tower: '', street: '', area: '', floor_band: '', floor: '', at: null as [number, number] | null,
  beds: 1, baths: 1, size: '', furnish: 'full', items: [] as string[], amenities: [] as string[], cook: '', pets: '',
  mates: { people: 1, gender: 'any' as 'any' | 'female' | 'male', bath: 'shared' as 'own' | 'shared' },
  price: '', advance: 1, deposit: 2, fees: { assoc: fee(), utilities: fee(), internet: fee(), parking: fee() } as Record<FeeName, { how: string; amount: string }>,
  title_type: '', foreign_ok: '', loan: '', finish: '', built_year: '', tax_note: '', min_months: '', move_in: '', view_times: '',
  langs: [locale.value] as string[], title: '', intro: '', show_phone: true, phone: '',
  messengers: Object.fromEntries(HOUSE_MESSENGERS.map(k => [k, ''])) as Record<string, string>,
})

// ---- what the form is told ----
const need = computed(() => form.value?.need ?? [])
const gate = computed(() => ['age', 'rules', 'name'].some(n => need.value.includes(n)))
const stopped = computed(() => need.value.includes('stopped'))
const full = computed(() => !editing.value && !!form.value && (form.value.live >= form.value.live_max || form.value.today >= form.value.today_max))
async function loadForm() {
  try { form.value = await houseForm(); error.value = '' } catch (e) { error.value = homesError(e) }
}
const minor = (s: string | number) => Math.round(Number(s || 0) * 100)
const major = (n?: number | null) => n ? String(n / 100) : ''
async function loadHome() {
  if (!props.code) return
  const h = await myHouse(props.code)
  const fees = Object.fromEntries((['assoc', 'utilities', 'internet', 'parking'] as FeeName[]).map(k => [k, { how: h.fees[k].how, amount: major(h.fees[k].amount) }]))
  Object.assign(f, {
    deal: h.deal, kind: h.kind, role: h.role, photos: h.photos, plans: h.plans, videos: h.videos,
    building: h.building, tower: h.tower, street: h.street, area: h.area, floor_band: h.floor_band, floor: h.floor == null ? '' : String(h.floor),
    at: [h.lat, h.lng], beds: h.beds, baths: h.baths, size: String(h.size_sqm), furnish: h.furnish, items: h.items, amenities: h.amenities,
    cook: h.cook, pets: h.pets, mates: h.roommates ?? f.mates, price: major(h.price), advance: h.advance_months ?? 0, deposit: h.deposit_months ?? 0, fees,
    title_type: h.title_type, foreign_ok: h.foreign_ok, loan: h.loan, finish: h.finish, built_year: h.built_year ? String(h.built_year) : '', tax_note: h.tax_note,
    min_months: h.min_months ? String(h.min_months) : '', move_in: h.move_in, view_times: h.view_times, langs: h.langs, title: h.title, intro: h.intro,
    show_phone: h.show_phone, phone: h.phone, messengers: { ...f.messengers, ...h.messengers },
  })
}
onMounted(async () => {
  await loadForm()
  if (!f.phone) f.phone = customer.phone
  try { await loadHome() } catch (e) { error.value = homesError(e) }
})

// ---- 1 ----
const roles = computed(() => HOUSE_ROLES.filter(r => f.deal === 'rent' ? r !== 'roommate' || f.kind !== 'whole' : r === 'owner' || r === 'family'))
watch(() => [f.deal, f.kind], () => {
  if (f.deal === 'sale') f.kind = 'ready'
  else if (f.kind === 'ready') f.kind = 'whole'
  if (!roles.value.includes(f.role as typeof HOUSE_ROLES[number])) f.role = 'owner'
  if (f.deal === 'rent' && !f.furnish) f.furnish = 'full'
})
const ok1 = computed(() => !!f.kind && roles.value.includes(f.role as typeof HOUSE_ROLES[number]))

// ---- 2: the pictures and the videos ----
async function addPhotos(e: Event, which: 'photos' | 'plans') {
  const el = e.target as HTMLInputElement, max = which === 'photos' ? form.value?.photos_max ?? 30 : form.value?.plans_max ?? 5
  const files = [...(el.files ?? [])].slice(0, Math.max(0, max - f[which].length - uploading.value))
  el.value = ''
  uploading.value += files.length
  for (const file of files) {
    try { f[which].push(await postPhoto(file)) } catch { error.value = t('fy.f.photo_err') }
    uploading.value--
  }
}
const drop = (which: 'photos' | 'plans', i: number) => f[which].splice(i, 1)
const first = (i: number) => { const [p] = f.photos.splice(i, 1); f.photos.unshift(p) }
// one video on its way at a time, as with the plaza's (docs/PLAZA_VIDEO_DESIGN.md §6)
const { room, own, input: videoInput, ask: askVideo, picked, dropped, ok: videoOk, posted } = useOwnVideo({
  base: PERSON, draft: 'house-draft', editing: false, words: () => ({}), put: () => {}, say: e => { error.value = e },
})
const vmax = computed(() => form.value?.videos_max ?? 3)
const canVideo = computed(() => !!room.value?.on && room.value.why !== 'country' && f.videos.length + (own.value ? 1 : 0) < vmax.value)
// the one on its way goes into the list once it is ready, so another may follow
function keepVideo() {
  if (!own.value || job.id <= 0 || f.videos.some(v => v.id === job.id)) return
  f.videos.push({ id: job.id, name: f.vname })
  posted()
  dropped()
}
watch(() => own.value && job.step === 'ready' && job.id > 0, r => { if (r && f.videos.length < vmax.value) keepVideo() })
function another() { if (job.error === 'COMMUNITY_GATE') void loadForm().then(() => oncemore()); else void askVideo() }
const allVideos = computed<HouseVideo[]>(() => [...f.videos, ...(own.value && job.id > 0 && !f.videos.some(v => v.id === job.id) ? [{ id: job.id, name: f.vname }] : [])])
const ok2 = computed(() => f.photos.length >= (form.value?.photos_min ?? 3) && !uploading.value && videoOk.value)

// ---- 3: where and the home ----
function pickedPlace(p: Picked) {
  f.at = [p.lat, p.lng]
  if (!f.area) f.area = shortPlace(p.name || '').slice(0, 80)
  picking.value = false
}
const toggle = (l: string[], x: string) => { const i = l.indexOf(x); if (i >= 0) l.splice(i, 1); else l.push(x) }
const roomish = computed(() => f.kind === 'room' || f.kind === 'bed')
const ok3 = computed(() => !!f.at && (!!f.building.trim() || !!f.street.trim()) && Number(f.size) > 0 && (f.deal === 'sale' || !!f.furnish))

// ---- 4: the price, the costs, the words ----
const cur = computed(() => form.value?.currency ?? '')
const m$ = (n: number) => houseMoney(n, cur.value)
const caps = computed(() => {
  const c = form.value
  if (!c) return { a: 24, d: 24 }
  return c.rent_line > 0 && minor(f.price) <= c.rent_line ? { a: Math.min(c.line_advance, c.advance_max), d: Math.min(c.line_deposit, c.deposit_max) } : { a: c.advance_max, d: c.deposit_max }
})
watch(caps, c => { f.advance = Math.min(f.advance, c.a); f.deposit = Math.min(f.deposit, c.d) })
const upfront = computed(() => f.deal === 'rent' && Number(f.price) > 0 ? minor(f.price) * (f.advance + f.deposit) : 0)
const feeNames = computed<FeeName[]>(() => f.deal === 'rent' ? ['assoc', 'utilities', 'internet', 'parking'] : ['assoc', 'parking'])
const feeHow = (k: FeeName, how: string) => how ? t(`fy.fee.${k}.${how}`, { p: '…' }) : t('fy.f.unsaid')
const titleLen = computed(() => [...f.title.trim()].length)
const phoneOK = computed(() => !f.show_phone || /^\+[1-9]\d{6,14}$/.test(f.phone.replace(/[\s()-]/g, '')))
const notesNeeded = computed(() => !editing.value && need.value.includes('notes'))
const ok4 = computed(() => Number(f.price) > 0 && titleLen.value >= 6 && titleLen.value <= HOUSE_TITLE_MAX && phoneOK.value &&
  (f.deal === 'rent' || (!!f.title_type && !!f.foreign_ok)) && (!notesNeeded.value || notesOK.value))
const n = (s: string) => s.trim() === '' ? null : Number(s)
function body(): HouseIn {
  const fees = { agent_fee: { how: 'none' } } as HouseIn['fees']
  for (const k of ['assoc', 'utilities', 'internet', 'parking'] as FeeName[]) {
    const x = f.fees[k], keep = feeNames.value.includes(k)
    fees[k] = { how: keep ? x.how : '', amount: keep && (x.how === 'extra' || x.how === 'fixed') ? minor(x.amount) : undefined }
  }
  const rent = f.deal === 'rent'
  return {
    deal: f.deal, kind: f.kind, role: f.role, building: f.building.trim(), tower: f.tower.trim(), floor_band: f.floor_band, floor: n(f.floor),
    street: f.street.trim(), area: f.area.trim(), lat: f.at?.[0] ?? 0, lng: f.at?.[1] ?? 0, beds: f.beds, baths: f.baths, size_sqm: Number(f.size),
    furnish: f.furnish, items: f.items, amenities: f.amenities, cook: f.cook, pets: f.pets, roommates: roomish.value ? { ...f.mates } : null,
    price: minor(f.price), advance_months: rent ? f.advance : null, deposit_months: rent ? f.deposit : null, fees,
    title_type: rent ? '' : f.title_type, foreign_ok: rent ? '' : f.foreign_ok, loan: rent ? '' : f.loan, finish: rent ? '' : f.finish,
    built_year: rent ? null : n(f.built_year), tax_note: rent ? '' : f.tax_note.trim(), min_months: rent ? n(f.min_months) : null,
    move_in: f.move_in, view_times: f.view_times.trim(), langs: f.langs, title: f.title.trim(), intro: f.intro.trim(), lang: locale.value,
    photos: f.photos, plans: f.plans, videos: allVideos.value, phone: f.show_phone ? f.phone.replace(/[\s()-]/g, '') : '',
    messengers: Object.fromEntries(Object.entries(f.messengers).filter(([, v]) => v.trim())), show_phone: f.show_phone, notes_ok: notesOK.value || editing.value,
  }
}
// what the list will show
const preview = computed<HouseCard>(() => ({
  code: props.code ?? 'XXXXXXXX', deal: f.deal, kind: f.kind, title: f.title.trim() || t('fy.f.title_t'), price: minor(f.price), currency: cur.value,
  upfront: upfront.value || undefined, advance_months: f.deal === 'rent' ? f.advance : undefined, deposit_months: f.deal === 'rent' ? f.deposit : undefined,
  per_sqm: f.deal === 'sale' && Number(f.size) > 0 ? Math.round(minor(f.price) / Number(f.size)) : undefined,
  beds: f.beds, baths: f.baths, size_sqm: Number(f.size) || 0, floor_band: f.floor_band, building: f.building.trim(), tower: f.tower.trim(), area: f.area.trim(),
  cover: f.photos[0], photos: f.photos.length, plans: f.plans.length > 0, tags: [], phase: 'open', move_in: f.move_in || undefined,
  first_at: new Date().toISOString(), updated_at: new Date().toISOString(),
  lister: { kind: 'customer', role: f.role, face: { kind: 'customer', name: t('fy.f.preview') } },
}))

async function publish() {
  if (!ok1.value || !ok2.value || !ok3.value || !ok4.value || busy.value) return
  busy.value = true; error.value = ''
  try {
    const out = editing.value && props.code ? await editHouse(props.code, body()) : await createHouse(body(), key)
    if (!editing.value) key = newKey()
    posted()
    status.value = out.status
    void router.replace({ path: `/homes/${out.code}`, query: out.status === 'pending' ? { held: '1' } : {} })
  } catch (e) {
    error.value = homesError(e)
    const c = e instanceof ApiError ? e.code : ''
    if (c === 'HOUSE_PHOTOS' || c === 'VIDEO_FAILED') step.value = 2
    else if (c === 'HOUSE_NO_PLACE') step.value = 3
    else if (c === 'COMMUNITY_GATE' || c === 'HOUSE_NOTES') void loadForm()
  }
  busy.value = false
}
const oks = [ok1, ok2, ok3, ok4]
function next() {
  error.value = ''
  if (step.value < 4 && oks[step.value - 1].value) { step.value++; window.scrollTo(0, 0) } else if (step.value === 4) void publish()
}

// a picture of oneself, before the first (FY20)
async function pickAvatar(e: Event) {
  const el = e.target as HTMLInputElement, file = el.files?.[0]
  el.value = ''
  if (!file) return
  avatarBusy.value = true
  try { await saveAvatar(await shrink(file, 640)); await loadForm() } catch (err) { error.value = homesError(err) }
  avatarBusy.value = false
}
</script>

<template>
  <PlazaPage channel="homes" :title="editing ? t('fy.f.title_edit') : t('fy.f.title_new')" :back="editing ? `/homes/${code}` : '/homes'" :open="false" narrow tab="me">
    <div v-if="!form && !error" class="muted">{{ t('loading') }}</div>
    <div v-if="error && !form" class="banner bad">{{ error }}</div>
    <template v-if="form">
      <div v-if="form.mode !== 'open'" class="card empty" data-testid="home-form-closed">{{ form.mode === 'view' ? t('fy.view_only') : t('fy.off') }}</div>
      <div v-else-if="stopped" class="card empty" data-testid="home-form-stopped">{{ t('fy.f.stopped') }}<br />
        <small>{{ form.stopped_until ? t('fy.e.stopped', { day: new Date(form.stopped_until).toLocaleDateString() }) : t('fy.e.stopped_forever') }}</small></div>
      <div v-else-if="full" class="card empty" data-testid="home-form-full">{{ form.live >= form.live_max ? t('fy.e.too_many_new', { n: form.live_max }) : t('fy.e.daily', { n: form.today_max }) }}</div>
      <div v-else-if="gate && !editing" class="card"><MeetupGate :age-min="form.age_min" @done="loadForm" /></div>
      <div v-else-if="need.includes('avatar') && !editing" class="card hf-avatar" data-testid="home-form-avatar">
        <h3>{{ t('fy.f.need_h') }}</h3>
        <p>{{ t('fy.f.need_avatar') }}</p>
        <label class="btn primary block"><input type="file" accept="image/*" hidden data-testid="home-avatar-file" @change="pickAvatar" />{{ avatarBusy ? t('fy.f.uploading') : t('fy.f.set_avatar') }}</label>
        <div v-if="error" class="banner bad small">{{ error }}</div>
      </div>

      <form v-else class="hf" data-testid="home-form" :data-step="step" @submit.prevent="next">
        <div class="steps"><span v-for="i in 4" :key="i" :class="{ on: step >= i, now: step === i }">{{ i }} {{ t('fy.f.step' + i) }}</span></div>

        <template v-if="step === 1">
          <div class="seg2" :class="{ off: editing }">
            <button type="button" :class="{ on: f.deal === 'rent' }" :disabled="editing" data-testid="home-f-rent" @click="f.deal = 'rent'"><b>🔑 {{ t('fy.f.rent') }}</b></button>
            <button type="button" :class="{ on: f.deal === 'sale' }" :disabled="editing" data-testid="home-f-sale" @click="f.deal = 'sale'"><b>🏠 {{ t('fy.f.sale') }}</b><small>{{ t('fy.f.sale_sub') }}</small></button>
          </div>
          <div v-if="f.deal === 'rent'" class="fld"><span>{{ t('fy.fl.kind') }}</span>
            <label v-for="k in HOUSE_RENT_KINDS" :key="k" class="radio"><input v-model="f.kind" type="radio" :value="k" :data-kind="k" data-testid="home-f-kind" /> {{ t('fy.f.kind.' + k) }}</label>
          </div>
          <div class="fld"><span>{{ t('fy.f.role') }}</span>
            <label v-for="r in roles" :key="r" class="radio"><input v-model="f.role" type="radio" :value="r" :data-role="r" data-testid="home-f-role" /> {{ t('fy.f.role.' + r) }}</label>
            <small class="muted">{{ t('fy.f.agent_note') }}</small>
          </div>
        </template>

        <template v-else-if="step === 2">
          <div class="fld"><span>{{ t('fy.f.photos', { min: form.photos_min, max: form.photos_max }) }}</span>
            <small class="muted">{{ t('fy.f.photos_hint') }}</small>
            <div class="photos" data-testid="home-f-photos">
              <div v-for="(p, i) in f.photos" :key="p.url" class="ph"><img :src="p.url" alt="" />
                <b v-if="i === 0" class="first">{{ t('fy.f.cover') }}</b>
                <button v-else type="button" class="up" :aria-label="t('fy.f.cover')" @click="first(i)">↖</button>
                <button type="button" class="x" :aria-label="t('fy.delete')" @click="drop('photos', i)">✕</button></div>
              <label v-if="f.photos.length + uploading < form.photos_max" class="ph add"><input type="file" accept="image/*" multiple hidden data-testid="home-f-photo" @change="addPhotos($event, 'photos')" />
                <span>📷</span><small>{{ uploading ? t('fy.f.uploading') : t('fy.f.add_photo') }}</small></label>
            </div>
          </div>
          <div class="fld"><span>{{ t('fy.f.plans', { n: form.plans_max }) }}</span>
            <div class="photos">
              <div v-for="(p, i) in f.plans" :key="p.url" class="ph"><img :src="p.url" alt="" /><button type="button" class="x" :aria-label="t('fy.delete')" @click="drop('plans', i)">✕</button></div>
              <label v-if="f.plans.length < form.plans_max" class="ph add"><input type="file" accept="image/*" multiple hidden data-testid="home-f-plan" @change="addPhotos($event, 'plans')" />
                <span>📐</span><small>{{ t('fy.f.add_plan') }}</small></label>
            </div>
          </div>
          <div class="fld" data-testid="home-f-videos"><span>{{ t('fy.f.videos', { n: vmax }) }}</span>
            <small class="muted">{{ t('fy.f.video_note') }}</small>
            <div v-for="(v, i) in f.videos" :key="v.id" class="vrow"><b>🎬 {{ t('fy.f.video_had', { n: i + 1 }) }}</b>
              <select v-model="v.name" :aria-label="t('fy.video')"><option v-for="nm in HOUSE_VIDEO_NAMES" :key="nm" :value="nm">{{ t('fy.vname.' + nm) }}</option></select>
              <button type="button" class="btn small link" @click="f.videos.splice(i, 1)">✕</button></div>
            <template v-if="own">
              <div class="vrow"><b>🎬 {{ t('fy.f.video_had', { n: f.videos.length + 1 }) }}</b>
                <select v-model="f.vname" :aria-label="t('fy.video')"><option v-for="nm in HOUSE_VIDEO_NAMES" :key="nm" :value="nm">{{ t('fy.vname.' + nm) }}</option></select></div>
              <VideoCard @another="another" @dropped="dropped" />
            </template>
            <button v-else-if="canVideo" type="button" class="btn" data-testid="home-f-add-video" @click="askVideo">＋ {{ t('fy.f.add_video') }}</button>
            <input ref="videoInput" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="home-f-video-file" @change="picked" />
          </div>
        </template>

        <template v-else-if="step === 3">
          <div class="fld"><span>{{ t('fy.where_h') }}</span>
            <button type="button" class="btn" :class="{ primary: !f.at }" data-testid="home-f-pick" @click="picking = true">📍 {{ f.at ? t('fy.f.picked') + ' · ' + (f.area || '') : t('fy.f.pick') }}</button>
            <small class="muted">{{ t('fy.f.place_note') }}</small>
            <label class="sub"><span>{{ t('fy.f.building') }}</span><input v-model="f.building" maxlength="80" :placeholder="t('fy.f.building_ph')" data-testid="home-f-building" /></label>
            <div class="two">
              <label class="sub"><span>{{ t('fy.f.tower') }}</span><input v-model="f.tower" maxlength="30" /></label>
              <label class="sub"><span>{{ t('fy.f.area') }}</span><input v-model="f.area" maxlength="80" :placeholder="t('fy.f.area_ph')" data-testid="home-f-area" /></label>
            </div>
            <label class="sub"><span>{{ t('fy.f.street') }}</span><input v-model="f.street" maxlength="120" data-testid="home-f-street" /></label>
            <div class="two">
              <label class="sub"><span>{{ t('fy.f.band') }}</span><select v-model="f.floor_band"><option value="">{{ t('fy.f.unsaid') }}</option>
                <option v-for="b in ['low', 'mid', 'high']" :key="b" :value="b">{{ t('fy.band.' + b) }}</option></select></label>
              <label class="sub"><span>{{ t('fy.f.floor_n') }}</span><input v-model="f.floor" type="number" min="-5" max="200" inputmode="numeric" /></label>
            </div>
          </div>
          <div class="fld"><span>{{ t('fy.f.home') }}</span>
            <div class="three">
              <label class="sub"><span>{{ t('fy.f.beds') }}</span><input v-model.number="f.beds" type="number" min="0" max="20" inputmode="numeric" data-testid="home-f-beds" /></label>
              <label class="sub"><span>{{ t('fy.f.baths') }}</span><input v-model.number="f.baths" type="number" min="0" max="20" inputmode="numeric" data-testid="home-f-baths" /></label>
              <label class="sub"><span>{{ t('fy.f.size') }}</span><input v-model="f.size" type="number" min="1" step="0.1" inputmode="decimal" data-testid="home-f-size" /></label>
            </div>
            <div class="sub"><span>{{ t('fy.f.furnish') }}</span>
              <div class="chips"><button v-if="f.deal === 'sale'" type="button" :class="{ on: !f.furnish }" @click="f.furnish = ''">{{ t('fy.f.unsaid') }}</button>
                <button v-for="x in HOUSE_FURNISH" :key="x" type="button" :class="{ on: f.furnish === x }" :data-furnish="x" data-testid="home-f-furnish" @click="f.furnish = x">{{ t('fy.furnish.' + x) }}</button></div></div>
            <div class="sub"><span>{{ t('fy.f.items') }}</span>
              <div class="chips"><button v-for="x in form.items" :key="x" type="button" :class="{ on: f.items.includes(x) }" @click="toggle(f.items, x)">{{ t('fy.item.' + x) }}</button></div></div>
            <div class="sub"><span>{{ t('fy.f.amenities') }}</span>
              <div class="chips"><button v-for="x in form.amenities" :key="x" type="button" :class="{ on: f.amenities.includes(x) }" @click="toggle(f.amenities, x)">{{ t('fy.item.' + x) }}</button></div></div>
            <div class="two">
              <label class="sub"><span>{{ t('fy.f.cook') }}</span><select v-model="f.cook"><option value="">{{ t('fy.f.unsaid') }}</option>
                <option v-for="x in ['fire', 'electric', 'no']" :key="x" :value="x">{{ t('fy.cook.' + x) }}</option></select></label>
              <label class="sub"><span>{{ t('fy.f.pets') }}</span><select v-model="f.pets"><option value="">{{ t('fy.f.unsaid') }}</option>
                <option v-for="x in ['yes', 'no', 'ask']" :key="x" :value="x">{{ t('fy.pets.' + x) }}</option></select></label>
            </div>
            <div v-if="roomish" class="three">
              <label class="sub"><span>{{ t('fy.f.mates') }}</span><input v-model.number="f.mates.people" type="number" min="0" max="20" inputmode="numeric" /></label>
              <label class="sub"><span>{{ t('fy.f.gender') }}</span><select v-model="f.mates.gender" data-testid="home-f-gender">
                <option v-for="x in ['any', 'female', 'male']" :key="x" :value="x">{{ t('fy.gender.' + x) }}</option></select></label>
              <label class="sub"><span>{{ t('fy.f.bath') }}</span><select v-model="f.mates.bath">
                <option v-for="x in ['shared', 'own']" :key="x" :value="x">{{ t('fy.bath.' + x) }}</option></select></label>
            </div>
          </div>
        </template>

        <template v-else>
          <div class="fld"><span>{{ f.deal === 'rent' ? t('fy.f.price_rent') : t('fy.f.price_sale') }} <small class="muted">{{ cur }}</small></span>
            <input v-model="f.price" type="number" min="1" step="any" inputmode="decimal" data-testid="home-f-price" />
            <small class="muted">{{ t('fy.f.price_note') }}</small>
            <template v-if="f.deal === 'rent'">
              <div class="two">
                <label class="sub"><span>{{ t('fy.f.advance') }}</span><select v-model.number="f.advance" data-testid="home-f-advance"><option v-for="i in caps.a + 1" :key="i" :value="i - 1">{{ t('fy.months', { n: i - 1 }) }}</option></select></label>
                <label class="sub"><span>{{ t('fy.f.deposit') }}</span><select v-model.number="f.deposit" data-testid="home-f-deposit"><option v-for="i in caps.d + 1" :key="i" :value="i - 1">{{ t('fy.months', { n: i - 1 }) }}</option></select></label>
              </div>
              <small class="note" data-testid="home-f-caps">ⓘ <template v-if="form.rent_line > 0">{{ t('fy.f.caps_line', { line: m$(form.rent_line), a: Math.min(form.line_advance, form.advance_max), d: Math.min(form.line_deposit, form.deposit_max) }) }}；</template>{{ t('fy.f.caps', { a: form.advance_max, d: form.deposit_max }) }}</small>
              <b v-if="upfront" class="upf" data-testid="home-f-upfront">{{ t('fy.f.upfront', { p: m$(upfront) }) }}</b>
            </template>
          </div>
          <div class="fld"><span>{{ t('fy.need_h') }}</span>
            <div v-for="k in feeNames" :key="k" class="feerow">
              <b>{{ t('fy.n.' + k) }}</b>
              <select v-model="f.fees[k].how" :data-testid="'home-f-fee-' + k"><option v-for="how in ['', ...HOUSE_FEE_HOWS[k]]" :key="how" :value="how">{{ feeHow(k, how) }}</option></select>
              <input v-if="f.fees[k].how === 'extra' || f.fees[k].how === 'fixed'" v-model="f.fees[k].amount" type="number" min="0" step="any" inputmode="decimal" :placeholder="t('fy.f.amount')" />
            </div>
            <template v-if="f.deal === 'rent'">
              <div class="two">
                <label class="sub"><span>{{ t('fy.f.min') }}</span><input v-model="f.min_months" type="number" min="1" max="120" inputmode="numeric" /></label>
                <label class="sub"><span>{{ t('fy.f.move') }}</span><input v-model="f.move_in" type="date" /></label>
              </div>
            </template>
            <template v-else>
              <div class="two">
                <label class="sub"><span>{{ t('fy.f.title_type') }}</span><select v-model="f.title_type" data-testid="home-f-title-type"><option value="" disabled>—</option>
                  <option v-for="x in ['cct', 'tct', 'contract', 'other']" :key="x" :value="x">{{ t('fy.title.' + x) }}</option></select></label>
                <label class="sub"><span>{{ t('fy.f.foreign') }}</span><select v-model="f.foreign_ok" data-testid="home-f-foreign"><option value="" disabled>—</option>
                  <option v-for="x in ['yes', 'no', 'unsure']" :key="x" :value="x">{{ t('fy.foreign.' + x) }}</option></select></label>
                <label class="sub"><span>{{ t('fy.f.loan') }}</span><select v-model="f.loan"><option value="">{{ t('fy.f.unsaid') }}</option>
                  <option v-for="x in ['yes', 'cash', 'mortgaged']" :key="x" :value="x">{{ t('fy.loan.' + x) }}</option></select></label>
                <label class="sub"><span>{{ t('fy.f.finish') }}</span><select v-model="f.finish"><option value="">{{ t('fy.f.unsaid') }}</option>
                  <option v-for="x in ['fitted', 'basic', 'bare']" :key="x" :value="x">{{ t('fy.finish.' + x) }}</option></select></label>
                <label class="sub"><span>{{ t('fy.f.built') }}</span><input v-model="f.built_year" type="number" min="1800" inputmode="numeric" /></label>
                <label class="sub"><span>{{ t('fy.f.tax') }}</span><input v-model="f.tax_note" maxlength="100" /></label>
              </div>
              <small v-if="form.sale_note[locale] || form.sale_note.en" class="note">ⓘ {{ form.sale_note[locale] || form.sale_note.en }}</small>
            </template>
          </div>
          <div class="fld">
            <label class="sub"><span>{{ t('fy.f.title_t') }} <small class="muted">{{ titleLen }}/{{ HOUSE_TITLE_MAX }}</small></span>
              <input v-model="f.title" :maxlength="HOUSE_TITLE_MAX" :placeholder="t('fy.f.title_ph')" data-testid="home-f-title" /></label>
            <label class="sub"><span>{{ t('fy.f.intro') }}</span>
              <textarea v-model="f.intro" rows="5" :maxlength="HOUSE_INTRO_MAX" :placeholder="t('fy.f.intro_ph')" data-testid="home-f-intro"></textarea></label>
            <label class="sub"><span>{{ t('fy.f.view_times') }}</span><input v-model="f.view_times" maxlength="60" :placeholder="t('fy.f.view_ph')" /></label>
            <div class="sub"><span>{{ t('fy.f.langs') }}</span>
              <div class="chips"><button v-for="l in HOUSE_LANGS" :key="l" type="button" :class="{ on: f.langs.includes(l) }" @click="f.langs.includes(l) || f.langs.length < 6 ? toggle(f.langs, l) : null">{{ langLabel(l) }}</button></div></div>
          </div>
          <div class="fld">
            <label class="sw"><span><b>{{ t('fy.f.show_phone') }}</b><small>{{ t('fy.f.show_phone_sub') }}</small></span><input v-model="f.show_phone" type="checkbox" data-testid="home-f-show-phone" /></label>
            <template v-if="f.show_phone">
              <label class="sub"><span>{{ t('fy.f.phone') }}</span><input v-model="f.phone" type="tel" maxlength="20" :placeholder="t('fy.f.phone_ph')" data-testid="home-f-phone" /></label>
              <div class="sub"><span>{{ t('fy.f.messengers') }}</span>
                <label v-for="k in HOUSE_MESSENGERS" :key="k" class="msg"><small>{{ t('fy.msg.' + k) }}</small><input v-model="f.messengers[k]" maxlength="60" :placeholder="t('fy.f.msg_ph')" /></label></div>
            </template>
          </div>
          <div class="fld"><span>{{ t('fy.f.preview') }}</span><HomeCard :h="preview" still /></div>
          <div v-if="notesNeeded" class="fld notes" data-testid="home-notes">
            <span>🛡 {{ t('fy.f.notes') }}</span>
            <ol><li v-for="i in 6" :key="i">{{ t('fy.notes.' + i) }}</li></ol>
            <label class="ck"><input v-model="notesOK" type="checkbox" data-testid="home-notes-ok" />{{ t('fy.f.notes_ok') }}</label>
          </div>
          <p v-if="form.held && !editing" class="note small" data-testid="home-held">ⓘ {{ t('fy.f.held') }}</p>
          <p v-if="!editing" class="small muted">{{ t('fy.f.count', { live: form.live, max: form.live_max, today: form.today, day: form.today_max }) }}</p>
        </template>

        <div v-if="error" class="banner bad" data-testid="home-form-error">⚠ {{ error }}</div>
        <div class="foot">
          <button v-if="step > 1" type="button" class="btn" @click="step--">{{ t('fy.f.back') }}</button>
          <button v-if="step < 4" class="btn primary" :disabled="!oks[step - 1].value" data-testid="home-f-next">{{ t('fy.f.next') }}</button>
          <button v-else class="btn primary" :disabled="!ok1 || !ok2 || !ok3 || !ok4 || busy" data-testid="home-f-publish">{{ editing ? t('fy.f.save') : t('fy.f.publish') }}</button>
        </div>
      </form>
    </template>

    <div v-if="picking" class="sheet-mask pickm" @click.self="picking = false">
      <div class="sheet tall"><PlacePicker :start="f.at ? { lat: f.at[0], lng: f.at[1] } : mall.loc?.lat != null && mall.loc?.lng != null ? { lat: mall.loc.lat, lng: mall.loc.lng } : null" keepable @done="pickedPlace" @close="picking = false" /></div>
    </div>
  </PlazaPage>
</template>

<style scoped>
.hf { display: grid; gap: 12px; min-width: 0; }
.hf > * { min-width: 0; }
.steps { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; }
.steps span { border-top: 4px solid #e8dccb; padding-top: 6px; text-align: center; font-size: 12.5px; color: var(--muted); }
.steps span.on { border-color: var(--red); }
.steps span.now { color: var(--red); font-weight: 600; }
.seg2 { display: grid; grid-template-columns: 1fr 1fr; border: 1px solid #e3d5c0; border-radius: 12px; overflow: hidden; }
.seg2 button { display: grid; gap: 2px; border: 0; background: #fff; padding: 12px 6px; cursor: pointer; font: inherit; color: #5b4636; }
.seg2 button + button { border-inline-start: 1px solid #e3d5c0; }
.seg2 button.on { background: #fdeae4; color: var(--red); box-shadow: inset 0 0 0 2px var(--red); }
.seg2 small { font-size: 12px; color: var(--muted); }
.seg2.off button:not(.on) { opacity: .45; }
.fld { display: grid; gap: 8px; background: var(--paper, #fff); border-radius: 12px; padding: 12px; }
.fld > span { color: var(--ink); font-size: 14px; font-weight: 600; }
.fld input:not([type=checkbox]):not([type=radio]), .fld textarea, .fld select { width: 100%; box-sizing: border-box; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; min-width: 0; }
.radio { display: flex; align-items: center; gap: 8px; font-size: 14.5px; padding: 4px 0; }
.radio input { width: 18px; height: 18px; accent-color: var(--red); }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.three { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.sub { display: grid; gap: 4px; font-size: 13px; color: var(--muted); min-width: 0; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 4px 11px; font-size: 13.5px; cursor: pointer; min-height: 0; }
.chips button.on { border-color: var(--red); color: var(--red); background: #fff3ee; }
.photos { display: grid; grid-template-columns: repeat(4, 1fr); gap: 8px; }
.ph { position: relative; aspect-ratio: 1; border-radius: 10px; overflow: hidden; background: #efe6d8; }
.ph img { width: 100%; height: 100%; object-fit: cover; display: block; }
.ph .x, .ph .up { position: absolute; top: 4px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: rgba(40, 28, 20, .65); color: #fff; cursor: pointer; line-height: 1; min-height: 0; padding: 0; }
.ph .x { right: 4px; } .ph .up { left: 4px; }
.ph .first { position: absolute; left: 4px; bottom: 4px; font-size: 11px; color: #fff; background: var(--red); border-radius: 4px; padding: 0 5px; }
.ph.add { display: grid; place-content: center; justify-items: center; gap: 4px; border: 1.5px dashed #d9c6a8; background: #fffaf2; cursor: pointer; color: var(--muted); }
.vrow { display: flex; align-items: center; gap: 8px; }
.vrow b { flex: none; font-size: 14px; }
.vrow select { flex: 1; }
.feerow { display: grid; grid-template-columns: 90px minmax(0, 1fr) minmax(0, 120px); align-items: center; gap: 8px; font-size: 14px; }
.feerow b { font-weight: 400; color: #6b5444; }
.msg { display: grid; grid-template-columns: 90px minmax(0, 1fr); align-items: center; gap: 8px; }
.sw { display: flex; align-items: center; justify-content: space-between; gap: 10px; font-size: 14px; }
.sw > span { display: grid; } .sw small { color: var(--muted); font-size: 12px; }
.sw input { width: 20px; height: 20px; accent-color: var(--red); }
.ck { display: flex; align-items: center; gap: 6px; font-size: 14px; }
.ck input { width: 18px; height: 18px; accent-color: var(--red); flex: none; }
.notes ol { margin: 0; padding-inline-start: 20px; display: grid; gap: 6px; line-height: 1.6; font-size: 14px; }
.note { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; margin: 0; }
.upf { color: #8a4b0f; background: #fff3d8; border-radius: 8px; padding: 6px 10px; font-size: 14.5px; }
.foot { display: flex; gap: 10px; }
.foot .btn { flex: 1; min-height: 44px; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.hf-avatar { display: grid; gap: 10px; }
.hf-avatar h3 { margin: 0; }
.hf-avatar p { margin: 0; line-height: 1.6; }
.pickm { z-index: 90; }
.sheet.tall { height: min(90vh, 720px); display: flex; flex-direction: column; }
</style>
