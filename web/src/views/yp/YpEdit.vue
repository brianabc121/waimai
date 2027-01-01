<script setup lang="ts">
// Listing an entry, or changing one (docs/YELLOW_PAGES_DESIGN.md §7, HY17–HY27,
// 效果图 05): three steps. ① whose (登我自己的 or 推荐一家, ?add=1), its type
// and category, its name and number: once both are in, the server says what
// may be the same shop (HY20), "就是这家" opens it, "不是，继续登" goes on;
// ② its line, checking its numbers with a code (a person's must be, HY21),
// keeping them back (a person), messaging apps, where (an address on the map,
// how far one goes to people, never where they live; or online), hours,
// languages, prices, about, photos and a website; ③ how it will look, the
// notes the first time (HY54), and whether it is checked first (HY23).
// The community's profile comes first, as on the plaza. The server checks all
// of it again.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, newKey } from '../../api'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { HIRE_LANGS } from '../../jobs'
import { locale, t } from '../../i18n'
import { mall, mallCountry, shortPlace } from '../../mall'
import { chosenCity, postPhoto } from '../../plaza'
import type { Picked } from '../../picked'
import {
  YP_KINDS, YP_LANGS_MAX, YP_MESSENGERS, YP_NAME_MAX, YP_PHOTOS_MAX, YP_PRICE_MAX, YP_TAGLINE_MAX, YP_INTRO_MAX, YP_VISIT_KMS,
  catName, createYp, editYp, langNameYp, ypCategories, ypError, ypFormError, ypPage, ypPhoneCheck, ypPhoneCode, ypQuota, ypSame,
  type YpCard, type YpCategory, type YpHours, type YpIn, type YpKind, type YpPlace, type YpQuota, type YpSame,
} from '../../yp'
import { nextSpan, shownSpan } from '../../ypSpans'
import MeetupGate from '../meetups/MeetupGate.vue'
import PlacePicker from '../PlacePicker.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import YpItem from './YpItem.vue'
import { useCodeWait } from './codeWait'

const props = defineProps<{ code?: string }>()
const route = useRoute(), router = useRouter()
const editing = computed(() => !!props.code)
const quota = ref<YpQuota | null>(null), cats = ref<YpCategory[]>([])
const step = ref(1), error = ref(''), busy = ref(false), uploading = ref(0), picking = ref(false), notesOK = ref(false)
// 同时发到动态 (HY26): not unless said; it is the day's post
const toFeed = ref(false)
// a home to rent or sell goes to 房屋, not the directory (HY50): the error leads there
const goHomes = ref(false)
// the try before this one was listed after all, only its answer was lost
const listedBefore = ref(false)
const plazaID = ref(0)
const same = ref<YpSame[]>([])
// "不是，继续登", said of each of them: moving the pin asks again only of one not seen yet
const refused = ref<string[]>([])
const sameKey = (x: YpSame) => x.code || 'hidden:' + x.why
const notSame = computed(() => same.value.length > 0 && same.value.every(x => refused.value.includes(sameKey(x))))
function notThese() { refused.value = [...new Set([...refused.value, ...same.value.map(sameKey)])] }
const shownSame = computed(() => same.value.filter(x => !x.hidden))
const openSame = computed(() => shownSame.value.find(x => !x.deleted))
const day = (): [string, string][] => [['09:00', '18:00']]
const f = reactive({
  own: route.query.add !== '1', kind: 'business' as YpKind, top: '', category: '', extra: [] as string[],
  name: '', phones: ['', ''], tagline: '', phones_shown: true,
  messengers: Object.fromEntries(YP_MESSENGERS.map(k => [k, ''])) as Record<string, string>, website: '',
  place_mode: 'shop' as YpPlace, address: '', at: null as [number, number] | null, area: '', visit_km: 10,
  hours: { mode: 'week', days: Array.from({ length: 7 }, day) } as YpHours, rest_until: '',
  langs: ['zh'] as string[], price_note: '', intro: '', photos: [] as { url: string; w: number; h: number }[],
})
// numbers checked with a code: what was typed → as kept
const checked = reactive<Record<string, string>>({})
// the code of each number, not of its line: another number typed there has its own to send
const codes = reactive<Record<string, { sent: boolean; code: string; busy: boolean; error: string }>>({})
const wait = useCodeWait()
let key = newKey()

// where it is decides how its numbers are read, as the server does: the point
// picked, or the entry's own country; until there is one, the country looked at
const placeCC = ref('')
const country = computed(() => placeCC.value || mallCountry() || '')
const tops = computed(() => cats.value)
const top = computed(() => cats.value.find(c => c.slug === f.top) ?? null)
const subsOf = (c: YpCategory | null) => (c?.subs ?? []).filter(s => s.mode !== 'banned' && s.kinds.includes(f.kind))
const sub = computed(() => top.value?.subs?.find(s => s.slug === f.category) ?? null)
const phones = computed(() => f.phones.map(p => p.trim()).filter(Boolean))
const digits = (s: string) => s.replace(/\D/g, '')
// the account's own number is taken as checked (the server agrees)
const isMine = (p: string) => !!customer.phone && digits(p).length >= 7 && digits(customer.phone).endsWith(digits(p).replace(/^0+/, ''))
const isChecked = (p: string) => !!checked[p.trim()] || isMine(p)
const codeKey = (p: string) => country.value + ' ' + p.trim()
// a number checked goes as it was checked, whichever country it is then read in
const numberOut = (p: string) => checked[p] || (isMine(p) && customer.phone?.startsWith('+') ? customer.phone : p)
const nameLen = computed(() => [...f.name.trim()].length)
const held = computed(() => !!quota.value?.newbie || sub.value?.mode === 'held')

const ok1 = computed(() => !!f.category && sub.value?.mode !== 'platform' && nameLen.value >= 2 && phones.value.length > 0 && (!same.value.length || notSame.value))
const ok2 = computed(() => (f.kind !== 'person' || phones.value.every(isChecked)) &&
  (f.place_mode !== 'shop' || (!!f.at && !!f.address.trim())) && !uploading.value)
const blocked = computed(() => quota.value?.why && quota.value.why !== 'gate' ? quota.value.why : '')

// the kinds one may list: a person's services are their own (HY18)
watch(() => f.own, own => { if (!own && f.kind === 'person') f.kind = 'business' })
watch(() => f.kind, k => {
  if (k === 'person') f.own = true
  if (k !== 'person') f.phones_shown = true
  if (sub.value && !sub.value.kinds.includes(k)) f.category = ''
  // more categories not for this kind are not on the page to be taken off
  f.extra = f.extra.filter(x => subsOf(top.value).some(s => s.slug === x))
})
watch(() => f.top, () => { if (!top.value?.subs?.some(s => s.slug === f.category)) f.category = ''; f.extra = [] })

// the same shop listed before (HY20): asked once the name and a number are in
let sameSeq = 0, sameTimer = 0
watch(() => [f.name.trim(), phones.value.join(',')].join('|'), () => { refused.value = [] })
watch(() => [f.name.trim(), phones.value.join(','), f.at?.join(',')].join('|'), () => {
  clearTimeout(sameTimer)
  if (nameLen.value < 2 || !phones.value.length) { ++sameSeq; same.value = []; return }
  sameTimer = window.setTimeout(async () => {
    const n = ++sameSeq
    try {
      const l = await ypSame({ name: f.name.trim(), phones: phones.value, at: f.place_mode === 'shop' ? f.at : null, country: country.value, except: props.code })
      if (n !== sameSeq) return
      same.value = l.filter(x => x.code !== props.code || !x.code)
      // found once past the first step: it is asked there
      if (step.value > 1 && same.value.length && !notSame.value) { step.value = 1; error.value = t('yp.f.same_new') }
    } catch { if (n === sameSeq) same.value = [] }
  }, 600)
})

async function loadQuota() {
  try { quota.value = await ypQuota(country.value) } catch (e) { error.value = ypError(e) }
}
onMounted(async () => {
  if (!(await loadCustomer())) { void router.replace(loginRoute(route.fullPath)); return }
  void chosenCity().then(c => { plazaID.value = c?.id ?? 0 }).catch(() => null)
  const cl = ypCategories().then(c => { cats.value = c }).catch(e => { error.value = ypError(e) })
  await loadQuota()
  await cl
  if (!props.code) return
  try {
    const x = await ypPage(props.code, true), m = x.mine
    if (!m) { error.value = t('yp.e.gone'); return }
    placeCC.value = x.country
    const topOf = cats.value.find(c => c.subs?.some(s => s.slug === m.category))
    Object.assign(f, {
      own: !x.by_others, kind: x.kind, top: topOf?.slug ?? '', name: x.name, tagline: x.tagline ?? '',
      phones: [m.phones[0]?.n ?? '', m.phones[1]?.n ?? ''], phones_shown: x.phones_shown, website: x.website ?? '',
      messengers: { ...Object.fromEntries(YP_MESSENGERS.map(k => [k, ''])), ...m.messengers },
      place_mode: x.place_mode, address: x.address ?? '', at: x.place_mode === 'shop' && x.lat != null && x.lng != null ? [x.lat, x.lng] : m.at ?? null,
      area: x.area ?? '', visit_km: x.place_mode === 'visit' ? m.visit_km : 10,
      hours: x.hours.mode === 'week' ? { mode: 'week', days: x.hours.days?.map(d => d.map(shownSpan)) ?? Array.from({ length: 7 }, day) } : { mode: x.hours.mode, days: Array.from({ length: 7 }, day) },
      rest_until: x.rest_until ?? '', langs: [...x.langs], price_note: x.price_note ?? '', intro: x.intro ?? '',
      photos: x.photos.filter(p => p.t !== 'video').map(p => ({ url: p.url, w: p.w ?? 0, h: p.h ?? 0 })),
    })
    // the top's watcher empties these: set them after it ran
    setTimeout(() => { f.category = m.category; f.extra = [...m.extra] })
    for (const p of m.phones) if (p.ok) checked[p.n] = p.n
  } catch (e) { error.value = await ypFormError(e) }
})

async function sendCode(typed: string) {
  const p = typed.trim(), k = codeKey(typed)
  if (!p) return
  // through the reactive map, so that the row redraws
  if (!codes[k]) codes[k] = { sent: false, code: '', busy: false, error: '' }
  const c = codes[k]
  if (c.busy) return
  c.busy = true; c.error = ''
  try {
    const r = await ypPhoneCode(p, country.value)
    c.sent = true; c.code = r.dev_code ?? ''
    wait.sent(k)
  } catch (e) { c.error = await ypFormError(e) }
  c.busy = false
}
async function checkCode(typed: string) {
  const p = typed.trim(), c = codes[codeKey(typed)]
  if (!p || !c?.code.trim() || c.busy) return
  c.busy = true; c.error = ''
  try { checked[p] = await ypPhoneCheck(p, country.value, c.code.trim()); c.sent = false } catch (e) { c.error = await ypFormError(e) }
  c.busy = false
}
async function addPhotos(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])].slice(0, Math.max(0, YP_PHOTOS_MAX - f.photos.length - uploading.value))
  input.value = ''
  uploading.value += files.length
  for (const file of files) {
    try {
      const p = await postPhoto(file)
      if (f.photos.length < YP_PHOTOS_MAX) f.photos.push(p)
    } catch { error.value = t('yp.f.photo_err') }
    uploading.value--
  }
}
function picked(p: Picked) {
  f.at = [p.lat, p.lng]
  if (f.place_mode === 'shop' && !f.address.trim()) f.address = (p.address || p.name || '').slice(0, 200)
  f.area = shortPlace(p.name || '').slice(0, 60)
  picking.value = false
  void countryOf(f.at, p.region?.country_code)
}
// the country of the point picked: the map's word, else the server's, which
// says by the city there as it will when the entry is saved. Left as it was,
// the numbers were read as the last place's (review 1184f67 F26a-8).
async function countryOf(at: [number, number], cc?: string) {
  if (cc) { placeCC.value = cc; return }
  try {
    const q = await ypQuota('', at)
    if (f.at === at && q.country) placeCC.value = q.country
  } catch { /* the server says when it is saved */ }
}
function toggleLang(l: string) {
  f.langs = f.langs.includes(l) ? f.langs.filter(x => x !== l) : f.langs.length < YP_LANGS_MAX ? [...f.langs, l] : f.langs
}
function toggleExtra(s: string) {
  f.extra = f.extra.includes(s) ? f.extra.filter(x => x !== s) : f.extra.length < 2 ? [...f.extra, s] : f.extra
}
function sameEvery() { const d = f.hours.days?.[0] ?? []; f.hours.days = Array.from({ length: 7 }, () => d.map(s => [s[0], s[1]] as [string, string])) }
function dayOpen(i: number, on: boolean) { if (f.hours.days) f.hours.days[i] = on ? day() : [] }
// a day has three spans at most (lunch and dinner, HY19)
function spanAdd(i: number) { const d = f.hours.days?.[i]; if (d && d.length < 3) d.push(nextSpan(d)) }

function body(): YpIn {
  const h: YpHours = f.hours.mode === 'week' ? { mode: 'week', days: f.hours.days } : { mode: f.hours.mode }
  return {
    kind: f.kind, own: f.own, category: f.category, extra: f.extra.filter(x => x !== f.category), name: f.name.trim(), tagline: f.tagline.trim(),
    intro: f.intro.trim(), photos: f.photos, phones: phones.value.map(numberOut), phones_shown: f.kind === 'person' ? f.phones_shown : true,
    messengers: Object.fromEntries(Object.entries(f.messengers).map(([k, v]) => [k, v.trim()]).filter(([, v]) => v)),
    website: f.kind === 'person' ? '' : f.website.trim(), place_mode: f.place_mode, address: f.place_mode === 'shop' ? f.address.trim() : '',
    at: f.at, visit_km: f.place_mode === 'visit' ? f.visit_km : 0, plaza: plazaID.value, hours: h, rest_until: f.rest_until,
    langs: f.langs, price_note: f.price_note.trim(), not_same: notSame.value || editing.value, notes_ok: notesOK.value, lang: locale.value,
    to_feed: !editing.value && toFeed.value,
  }
}
// what the list will show of it
const preview = computed<YpCard>(() => ({
  code: props.code ?? 'XXXXXXXX', kind: f.kind, name: f.name.trim() || t('yp.f.name'), tagline: f.tagline.trim(),
  category: sub.value ? { slug: sub.value.slug, names: sub.value.names, icon: top.value?.icon, top: top.value?.slug } : null,
  area: f.area, place_mode: f.place_mode, visit_km: f.visit_km, open: { state: f.hours.mode === 'ask' ? 'ask' : f.hours.mode === 'none' ? 'none' : 'open', h24: f.hours.mode === '24h' },
  langs: f.langs, recs: 0, comments: 0, marks: phones.value.length && phones.value.every(isChecked) && f.own ? ['phone'] : [], post_id: 0,
  phones: f.phones_shown, photo: f.photos[0]?.url, unclaimed: !f.own,
}))
async function publish() {
  if (!ok1.value || !ok2.value || busy.value) return
  if (!editing.value && quota.value?.need_notes && !notesOK.value) { error.value = t('yp.e.notes'); return }
  busy.value = true; error.value = ''; goHomes.value = false; listedBefore.value = false
  try {
    if (editing.value && props.code) {
      await editYp(props.code, body())
      void router.replace(`/directory/${props.code}`)
    } else {
      const out = await createYp(body(), key)
      key = newKey()
      void router.replace(`/directory/${out.code}`)
    }
  } catch (e) {
    error.value = await ypFormError(e)
    goHomes.value = e instanceof ApiError && e.code === 'YP_GO_HOMES'
    // the same key with other words: the try before was listed, its answer lost
    if (e instanceof ApiError && e.code === 'IDEMPOTENCY_CONFLICT') { error.value = t('yp.f.saved_before'); listedBefore.value = true; key = newKey() }
    if (e instanceof ApiError && e.code === 'YP_SAME') { same.value = ((e.details ?? {}) as { entries?: YpSame[] }).entries ?? []; step.value = 1 }
    if (e instanceof ApiError && ['YP_PHONE_UNCHECKED', 'YP_PERSONAL_NUMBER', 'YP_PHONE_FULL'].includes(e.code)) step.value = step.value === 3 ? 2 : step.value
  }
  busy.value = false
}
function next() { error.value = ''; if (step.value === 1 && ok1.value) step.value = 2; else if (step.value === 2 && ok2.value) step.value = 3; else if (step.value === 3) void publish() }
</script>

<template>
  <PlazaPage channel="yp" :title="editing ? t('yp.f.title_edit') : f.own ? t('yp.f.title_new') : t('yp.f.title_add')" back="/directory" :open="false" narrow tab="me">
    <div v-if="!quota && !error" class="muted">{{ t('loading') }}</div>
    <div v-if="error && !quota" class="banner bad">{{ error }}</div>
    <template v-if="quota">
      <div v-if="quota.why === 'gate'" class="card"><MeetupGate @done="loadQuota" /></div>
      <div v-else-if="blocked && !editing" class="card empty" data-testid="yp-form-blocked" :data-why="blocked">{{ t('yp.why.' + blocked) }}</div>

      <form v-else class="yf" data-testid="yp-form" @submit.prevent="next">
        <div class="steps"><span v-for="n in 3" :key="n" :class="{ on: step >= n, now: step === n }">{{ n }} {{ t('yp.f.step' + n) }}</span></div>

        <template v-if="step === 1">
          <div v-if="!editing" class="seg2">
            <button type="button" :class="{ on: f.own }" data-testid="yp-f-own" @click="f.own = true"><b>{{ t('yp.f.own') }}</b><small>{{ t('yp.f.own_sub') }}</small></button>
            <button type="button" :class="{ on: !f.own }" data-testid="yp-f-adds" @click="f.own = false"><b>{{ t('yp.f.adds') }}</b><small>{{ t('yp.f.adds_sub') }}</small></button>
          </div>
          <div class="kinds">
            <button v-for="k in YP_KINDS" :key="k" type="button" :class="{ on: f.kind === k }" :disabled="(k === 'person' && !f.own) || editing" :data-kind="k" @click="f.kind = k">
              <i>{{ k === 'business' ? '🏪' : k === 'person' ? '🧑‍🔧' : '🏮' }}</i><b>{{ t('yp.kind.' + k) }}</b><small>{{ t('yp.kind_sub.' + k) }}</small></button>
          </div>
          <div class="fld"><span>{{ t('yp.f.category') }}</span>
            <div class="two">
              <select v-model="f.top" data-testid="yp-f-top"><option value="">{{ t('yp.f.cat_top') }}</option>
                <option v-for="c in tops" :key="c.slug" :value="c.slug" :disabled="!subsOf(c).length">{{ c.icon }} {{ catName(c) }}</option></select>
              <select v-model="f.category" :disabled="!top" data-testid="yp-f-cat"><option value="">{{ t('yp.f.cat_sub') }}</option>
                <option v-for="s in subsOf(top)" :key="s.slug" :value="s.slug" :disabled="s.mode === 'platform'">{{ catName(s) }}{{ s.mode === 'held' ? ' · ' + t('yp.f.cat_held') : s.mode === 'platform' ? ' · ' + t('yp.f.cat_platform') : '' }}</option></select>
            </div>
            <template v-if="f.category && subsOf(top).length > 1">
              <small class="muted">{{ t('yp.f.extra') }}</small>
              <div class="chips"><button v-for="s in subsOf(top).filter(x => x.slug !== f.category && x.mode !== 'platform')" :key="s.slug" type="button" :class="{ on: f.extra.includes(s.slug) }" @click="toggleExtra(s.slug)">{{ catName(s) }}{{ s.mode === 'held' ? ' · ' + t('yp.f.cat_held') : '' }}</button></div>
            </template>
          </div>
          <label class="fld"><span>{{ t('yp.f.name') }} <small class="muted">{{ f.kind === 'person' ? t('yp.f.name_hint_person') : t('yp.f.name_hint') }}</small></span>
            <input v-model="f.name" :maxlength="YP_NAME_MAX" data-testid="yp-f-name" /></label>
          <label class="fld"><span>{{ t('yp.f.phone') }}</span>
            <input v-model="f.phones[0]" type="tel" inputmode="tel" maxlength="24" :placeholder="t('yp.f.phone_ph')" data-testid="yp-f-phone" />
            <input v-model="f.phones[1]" type="tel" inputmode="tel" maxlength="24" :placeholder="t('yp.f.phone2')" data-testid="yp-f-phone2" /></label>
          <div v-if="same.length" class="same" data-testid="yp-same">
            <h4>⚠ {{ t('yp.f.same_h') }}</h4>
            <div v-if="same.some(x => x.hidden)" class="same-row" data-testid="yp-same-hidden"><b>{{ t('yp.f.same_hidden') }}</b></div>
            <div v-for="x in shownSame.filter(y => y.deleted)" :key="x.code" class="same-row" data-testid="yp-same-deleted" :data-code="x.code">
              <b>{{ x.name }}</b><small>{{ [x.area, t('yp.f.same_deleted')].filter(Boolean).join(' · ') }}</small><small>{{ t('yp.f.same_deleted_d') }}</small></div>
            <router-link v-for="x in shownSame.filter(y => !y.deleted)" :key="x.code" :to="`/directory/${x.code}`" class="same-row" target="_blank" :data-code="x.code">
              <b>{{ x.name }}</b><small>{{ [x.area, t('yp.kind.' + x.kind), x.claimed ? t('yp.mark.claimed') : t('yp.unclaimed'), x.why === 'phone' ? t('yp.f.same_phone') : t('yp.f.same_name'), x.mine ? t('yp.f.same_mine') : ''].filter(Boolean).join(' · ') }}</small></router-link>
            <div class="same-acts">
              <router-link v-if="openSame" :to="`/directory/${openSame.code}`" class="btn primary small">{{ t('yp.f.same_yes') }}</router-link>
              <button type="button" class="btn small" :class="{ on: notSame }" data-testid="yp-same-no" @click="notThese">{{ notSame ? '✓ ' : '' }}{{ t('yp.f.same_no') }}</button>
            </div>
            <small class="muted">{{ t('yp.f.same_note', { n: quota.phone_max }) }}</small>
          </div>
        </template>

        <template v-else-if="step === 2">
          <label class="fld"><span>{{ t('yp.f.tagline') }} <small class="muted">{{ [...f.tagline].length }}/{{ YP_TAGLINE_MAX }}</small></span>
            <input v-model="f.tagline" :maxlength="YP_TAGLINE_MAX" :placeholder="t('yp.f.tagline_ph')" data-testid="yp-f-tagline" /></label>
          <div class="fld"><span>{{ t('yp.f.phone') }} <small class="muted">{{ f.kind === 'person' ? t('yp.f.verify_need') : t('yp.f.verify_hint') }}</small></span>
            <div v-for="(p, i) in f.phones" v-show="p.trim()" :key="i" class="ph-row" data-testid="yp-f-phone-row">
              <b>{{ p }}</b>
              <span v-if="isChecked(p)" class="ok" data-testid="yp-f-checked">✓ {{ t('yp.f.verified') }}</span>
              <template v-else-if="f.own">
                <button v-if="!codes[codeKey(p)]?.sent" type="button" class="btn small" :disabled="codes[codeKey(p)]?.busy" data-testid="yp-f-verify" @click="sendCode(p)">{{ t('yp.f.verify') }}</button>
                <template v-else>
                  <input v-model="codes[codeKey(p)].code" inputmode="numeric" maxlength="6" :placeholder="t('yp.f.code_ph')" class="code" data-testid="yp-f-code" />
                  <button type="button" class="btn small primary" :disabled="codes[codeKey(p)].busy" data-testid="yp-f-code-go" @click="checkCode(p)">{{ t('yp.f.code_go') }}</button>
                  <button type="button" class="btn small" :disabled="codes[codeKey(p)].busy || wait.left(codeKey(p)) > 0" data-testid="yp-f-code-again" @click="sendCode(p)">{{ wait.left(codeKey(p)) ? t('yp.code_again_in', { n: wait.left(codeKey(p)) }) : t('yp.code_again') }}</button>
                </template>
              </template>
              <small v-if="codes[codeKey(p)]?.error" class="bad">{{ codes[codeKey(p)].error }}</small>
            </div>
            <label v-if="f.kind === 'person'" class="sw"><span>{{ t('yp.f.shown') }}<small>{{ t('yp.f.shown_sub') }}</small></span><input v-model="f.phones_shown" type="checkbox" data-testid="yp-f-shown" /></label>
          </div>
          <div class="fld"><span>{{ t('yp.f.messengers') }}</span>
            <label v-for="k in YP_MESSENGERS" :key="k" class="msg"><small>{{ t('yp.msg.' + k) }}</small><input v-model="f.messengers[k]" maxlength="40" :placeholder="t('yp.f.msg_ph')" :data-testid="'yp-f-msg-' + k" /></label>
          </div>
          <div class="fld"><span>{{ t('yp.f.where') }}</span>
            <div class="seg3"><button v-for="k in (['shop', 'visit', 'online'] as const)" :key="k" type="button" :class="{ on: f.place_mode === k }" :data-pm="k" @click="f.place_mode = k">
              {{ t('yp.f.pm.' + k) }}<small>{{ t('yp.f.pm.' + k + '_sub') }}</small></button></div>
            <template v-if="f.place_mode === 'shop'">
              <button type="button" class="btn small" data-testid="yp-f-map" @click="picking = true">{{ f.at ? '✓ ' + t('yp.f.picked') + (f.area ? ' · ' + f.area : '') : t('yp.f.pick_map') }}</button>
              <input v-model="f.address" maxlength="200" :placeholder="t('yp.f.address_ph')" data-testid="yp-f-address" />
            </template>
            <template v-else-if="f.place_mode === 'visit'">
              <div class="chips"><button v-for="k in YP_VISIT_KMS" :key="k" type="button" :class="{ on: f.visit_km === k }" :data-km="k" @click="f.visit_km = k">{{ k ? t('yp.f.km', { n: k }) : t('yp.f.km_city') }}</button></div>
              <button type="button" class="btn small" data-testid="yp-f-map" @click="picking = true">{{ f.at ? '✓ ' + t('yp.f.picked') + (f.area ? ' · ' + f.area : '') : t('yp.f.visit_from') }}</button>
              <small class="muted">{{ f.visit_km ? t('yp.f.visit_note', { n: f.visit_km }) : t('yp.f.visit_note_city') }}</small>
            </template>
          </div>
          <div class="fld"><span>{{ t('yp.f.hours') }}</span>
            <div class="seg3"><button v-for="k in (['week', '24h', 'ask', 'none'] as const)" :key="k" type="button" :class="{ on: f.hours.mode === k }" :data-hm="k" @click="f.hours.mode = k">{{ t('yp.f.hm.' + k) }}</button></div>
            <template v-if="f.hours.mode === 'week' && f.hours.days">
              <div v-for="(d, i) in f.hours.days" :key="i" class="hrow">
                <label class="ck"><input type="checkbox" :checked="d.length > 0" @change="dayOpen(i, ($event.target as HTMLInputElement).checked)" />{{ t('yp.day.' + i) }}</label>
                <div v-if="d.length" class="spans">
                  <div v-for="(s, j) in d" :key="j" class="span" data-testid="yp-f-span"><input v-model="s[0]" type="time" /><span>–</span><input v-model="s[1]" type="time" />
                    <button v-if="d.length > 1" type="button" class="sx" :aria-label="t('yp.f.span_del')" data-testid="yp-f-span-del" @click="d.splice(j, 1)">×</button></div>
                  <button v-if="d.length < 3" type="button" class="lnk sp" data-testid="yp-f-span-add" @click="spanAdd(i)">＋ {{ t('yp.f.span_add') }}</button>
                </div>
                <small v-else class="muted">{{ t('yp.closed_day') }}</small>
              </div>
              <button type="button" class="btn small" @click="sameEvery">{{ t('yp.f.same_all') }}</button>
            </template>
            <label class="sub">{{ t('yp.f.rest') }}<input v-model="f.rest_until" type="date" /></label>
          </div>
          <div class="fld"><span>{{ t('yp.f.langs') }}</span>
            <div class="chips"><button v-for="l in HIRE_LANGS" :key="l" type="button" :class="{ on: f.langs.includes(l) }" :data-lang="l" @click="toggleLang(l)">{{ langNameYp(l) }}</button></div></div>
          <label class="fld"><span>{{ t('yp.f.price') }}</span><input v-model="f.price_note" :maxlength="YP_PRICE_MAX" :placeholder="t('yp.f.price_ph')" data-testid="yp-f-price" /></label>
          <label class="fld"><span>{{ t('yp.f.intro') }}</span><textarea v-model="f.intro" rows="5" :maxlength="YP_INTRO_MAX" :placeholder="t('yp.f.intro_ph')" data-testid="yp-f-intro"></textarea></label>
          <div class="fld"><span>{{ t('yp.f.photos') }}</span>
            <div class="photos">
              <div v-for="(p, i) in f.photos" :key="p.url" class="ph"><img v-small="150" :src="p.url" alt="" /><button type="button" class="x" @click="f.photos.splice(i, 1)">×</button></div>
              <label v-if="f.photos.length + uploading < YP_PHOTOS_MAX" class="ph add"><input type="file" accept="image/*" multiple hidden data-testid="yp-f-photo" @change="addPhotos" />
                <span>📷</span><small>{{ uploading ? t('loading') : t('yp.f.photo_add') }}</small></label>
            </div></div>
          <label v-if="f.kind !== 'person'" class="fld"><span>{{ t('yp.f.website') }}</span><input v-model="f.website" type="url" maxlength="200" :placeholder="t('yp.f.website_ph')" data-testid="yp-f-website" /></label>
        </template>

        <template v-else>
          <div class="fld"><span>{{ t('yp.f.preview') }}</span><YpItem :e="preview" still /></div>
          <div v-if="!editing && quota.need_notes" class="fld notes" data-testid="yp-notes">
            <span>🛡 {{ t('yp.f.notes') }} <small class="muted">{{ t('yp.f.notes_sub') }}</small></span>
            <ol><li v-for="n in 5" :key="n">{{ t('yp.notes.' + n) }}</li></ol>
            <label class="ck"><input v-model="notesOK" type="checkbox" data-testid="yp-notes-ok" />{{ t('yp.f.notes_ok') }}</label>
          </div>
          <label v-if="!editing" class="ck feed" data-testid="yp-f-feed"><input v-model="toFeed" type="checkbox" data-testid="yp-f-feed-on" />
            <span><b>{{ t('yp.f.feed') }}</b><small class="muted">{{ t('yp.f.feed_sub') }}</small></span></label>
          <p v-if="held && !editing" class="note small" data-testid="yp-held">ⓘ {{ quota.newbie ? t('yp.f.held') : t('yp.f.held_cat') }}</p>
          <p v-if="!editing" class="small muted">{{ t('yp.f.quota', { own: quota.own, max: quota.max, adds: quota.adds_today, day: quota.adds_day }) }}</p>
        </template>

        <div v-if="error" class="banner bad" data-testid="yp-form-error">⚠ {{ error }}
          <router-link v-if="goHomes" to="/homes/new" class="lnk" data-testid="yp-go-homes">{{ t('yp.go_homes') }} ›</router-link>
          <router-link v-if="listedBefore" to="/me/directory" class="lnk" data-testid="yp-to-mine">{{ t('yp.mine') }} ›</router-link></div>
        <div class="foot">
          <button v-if="step > 1" type="button" class="btn" @click="step--">{{ t('yp.f.back') }}</button>
          <button v-if="step < 3" class="btn primary" :disabled="step === 1 ? !ok1 : !ok2" data-testid="yp-f-next">{{ t('yp.f.next') }}</button>
          <button v-else class="btn primary" :disabled="!ok1 || !ok2 || busy || (!editing && quota.need_notes && !notesOK)" data-testid="yp-f-publish">{{ editing ? t('yp.f.save') : t('yp.f.publish') }}</button>
        </div>
      </form>
    </template>

    <div v-if="picking" class="sheet-mask pickm" @click.self="picking = false">
      <div class="sheet tall"><PlacePicker :start="f.at ? { lat: f.at[0], lng: f.at[1] } : mall.loc?.lat != null && mall.loc?.lng != null ? { lat: mall.loc.lat, lng: mall.loc.lng } : null" keepable region @done="picked" @close="picking = false" /></div>
    </div>
  </PlazaPage>
</template>

<style scoped>
.yf { display: grid; gap: 12px; min-width: 0; }
.yf > * { min-width: 0; }
.steps { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; }
.steps span { border-top: 4px solid #e8dccb; padding-top: 6px; text-align: center; font-size: 13px; color: var(--muted); }
.steps span.on { border-color: var(--red); }
.steps span.now { color: var(--red); font-weight: 600; }
.seg2 { display: grid; grid-template-columns: 1fr 1fr; border: 1px solid #e3d5c0; border-radius: 12px; overflow: hidden; }
.seg2 button { display: grid; gap: 2px; border: 0; background: #fff; padding: 10px 6px; cursor: pointer; font: inherit; color: #5b4636; }
.seg2 button + button { border-inline-start: 1px solid #e3d5c0; }
.seg2 button.on { background: #fdeae4; color: var(--red); box-shadow: inset 0 0 0 2px var(--red); }
.seg2 small { font-size: 12px; color: var(--muted); }
.kinds { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.kinds button { display: grid; justify-items: center; gap: 2px; border: 1px solid #e3d5c0; border-radius: 12px; background: #fff; padding: 10px 4px; cursor: pointer; font: inherit; color: #5b4636; }
.kinds button i { font-style: normal; font-size: 24px; }
.kinds button small { font-size: 11.5px; color: var(--muted); text-align: center; }
.kinds button.on { border-color: var(--red); background: #fdeae4; color: var(--red); }
.kinds button:disabled:not(.on) { opacity: .45; }
.fld { display: grid; gap: 8px; background: var(--paper, #fff); border-radius: 12px; padding: 12px; }
.fld > span { color: var(--ink); font-size: 14px; font-weight: 600; }
.fld > span small { font-weight: 400; }
.fld input:not([type=checkbox]), .fld textarea, .fld select { width: 100%; box-sizing: border-box; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 12px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red); color: var(--red); background: #fff3ee; }
.seg3 { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; border: 1px solid #e3d5c0; border-radius: 10px; overflow: hidden; }
.seg3 button { border: 0; background: #fff; padding: 8px 4px; font-size: 14px; cursor: pointer; color: #5b4636; display: grid; gap: 1px; }
.seg3 button + button { border-inline-start: 1px solid #e3d5c0; }
.seg3 button.on { background: #fdeae4; color: var(--red); font-weight: 600; }
.seg3 button small { font-size: 11px; color: var(--muted); font-weight: 400; }
.same { display: grid; gap: 8px; border: 1px solid #f0c48a; background: #fff8ec; border-radius: 12px; padding: 12px; }
.same h4 { margin: 0; font-size: 14px; color: #a15c07; }
.same-row { display: grid; gap: 2px; padding: 8px 10px; border-radius: 10px; background: #fff; text-decoration: none; color: var(--ink); }
.same-row small { color: var(--muted); font-size: 12.5px; }
.same-acts { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.same-acts .btn.on { border-color: var(--red); color: var(--red); }
.ph-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.ph-row b { margin-inline-end: auto; }
.ph-row .ok { color: #23784b; font-size: 13.5px; font-weight: 600; }
.ph-row .code { width: 120px !important; }
.msg { display: grid; grid-template-columns: 90px minmax(0, 1fr); align-items: center; gap: 8px; }
.msg small { color: var(--muted); }
.hrow { display: grid; grid-template-columns: 64px minmax(0, 1fr); align-items: center; gap: 6px; }
.spans { display: grid; gap: 6px; min-width: 0; }
.span { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr) 28px; align-items: center; gap: 6px; }
.span .sx { border: 0; background: none; color: var(--muted); font-size: 18px; line-height: 1; cursor: pointer; min-height: 0; padding: 0; }
.lnk.sp { justify-self: start; border: 0; background: none; padding: 0; color: var(--red); font: inherit; font-size: 13px; cursor: pointer; min-height: 0; }
.hrow input[type=time] { padding: 5px 6px !important; min-width: 0; }
.sub input { min-width: 0; }
.ck { display: flex; align-items: center; gap: 6px; font-size: 14px; }
.ck input { width: 18px; height: 18px; accent-color: var(--red); flex: none; }
.ck.feed { align-items: flex-start; padding: 10px 12px; border: 1px solid #ead9c4; border-radius: 10px; background: #fffaf2; }
.ck.feed span { display: grid; gap: 2px; }
.ck.feed small { font-size: 12.5px; line-height: 1.5; }
.sw { display: flex; align-items: center; justify-content: space-between; gap: 10px; font-size: 14px; }
.sw > span { display: grid; } .sw small { color: var(--muted); font-size: 12px; }
.sw input { width: 20px; height: 20px; accent-color: var(--red); }
.sub { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.photos { display: grid; grid-template-columns: repeat(4, 1fr); gap: 8px; }
.ph { position: relative; aspect-ratio: 1; border-radius: 10px; overflow: hidden; background: #efe6d8; }
.ph img { width: 100%; height: 100%; object-fit: cover; display: block; }
.ph .x { position: absolute; top: 4px; right: 4px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: rgba(40, 28, 20, .65); color: #fff; cursor: pointer; line-height: 1; }
.ph.add { display: grid; place-content: center; justify-items: center; gap: 4px; border: 1.5px dashed #d9c6a8; background: #fffaf2; cursor: pointer; color: var(--muted); }
.notes ol { margin: 0; padding-inline-start: 20px; display: grid; gap: 6px; line-height: 1.6; font-size: 14px; }
.note { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; margin: 0; }
.foot { display: flex; gap: 10px; }
.foot .btn { flex: 1; min-height: 44px; }
.bad { color: var(--red); }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.pickm { z-index: 90; }
.sheet.tall { height: min(90vh, 720px); display: flex; flex-direction: column; }
</style>
