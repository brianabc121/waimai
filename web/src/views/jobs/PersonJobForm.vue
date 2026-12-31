<script setup lang="ts">
// A person's job (docs/OPEN_HIRING_DESIGN.md §6.2, 效果图 04): the store's
// form less the store, with the place of work picked on the map, its door
// kept and never shown, the area that shows, living in for help at home,
// the name it goes under and at most 3 pictures. The checks run beside it.
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { newKey } from '../../api'
import { currencySymbol, t, toMinor } from '../../i18n'
import { CHECKS, minWageText, type JobCheck } from '../../hiring'
import { EXPERIENCE, HIRE_LANGS, JOB_KINDS, PAY_UNITS, catIcon, catName, gigText, langName, payText, perkName } from '../../jobs'
import { shortPlace } from '../../mall'
import { money } from '../../moneyFmt'
import { createPersonJob, editPersonJob, personHireCheck, personHireError, type PersonHireForm, type PersonJobIn } from '../../personHire'
import '../../market' // the word for a picture that did not go up
import { postPhoto } from '../../plaza'
import PlacePicker from '../PlacePicker.vue'
import type { Picked } from '../../picked'

const props = defineProps<{ form: PersonHireForm; job: PersonJobIn; id?: number }>()
// place and kind carry what is filled in so far: the page draws the form again
// from it, not from the job it started with (F11b-2)
const emit = defineEmits<{ done: [id: number, status: string]; place: [lat: number, lng: number, draft: PersonJobIn]; kind: [draft: PersonJobIn] }>()
const draft = (): PersonJobIn => JSON.parse(JSON.stringify(j))
// the page asks for what is filled in now (the place's country was read
// meanwhile, and the form is drawn again from this)
defineExpose({ draft })

const PHOTOS_MAX = 3
const LIVE_IN_INDS = ['domestic', 'care']
const j = reactive<PersonJobIn>(JSON.parse(JSON.stringify(props.job)))
const pay = reactive({ min: j.pay_min ? String(j.pay_min / 100) : '', max: j.pay_max ? String(j.pay_max / 100) : '' })
watch(pay, p => { j.pay_min = toMinor(p.min); j.pay_max = toMinor(p.max) })
const check = ref<JobCheck | null>(null)
const busy = ref(false), error = ref(''), uploading = ref(0), picking = ref(false)
const key = newKey()

const cat = computed(() => props.form.categories.find(c => c.code === j.category))
const liveInOK = computed(() => LIVE_IN_INDS.includes(cat.value?.industry ?? ''))
// also at once: a form drawn again for a kind of job that does not live in (F11b-12)
watch(liveInOK, ok => { if (!ok) j.live_in = false }, { immediate: true })
const units = computed(() => PAY_UNITS.filter(u => j.kind === 'gig' ? u !== 'month' : u !== 'job'))
watch(() => j.kind, k => {
  if (!units.value.includes(j.pay_unit as any)) j.pay_unit = k === 'gig' ? 'job' : 'month'
  if (k === 'gig' && !j.gig_dates.length) addGigDay()
})
function addGigDay() {
  if (j.gig_dates.length >= 14) return
  const last = j.gig_dates[j.gig_dates.length - 1]
  const d = last ? new Date(last.date + 'T12:00:00') : new Date()
  d.setDate(d.getDate() + 1)
  const ymd = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  j.gig_dates.push({ date: ymd, start: last?.start ?? '09:00', end: last?.end ?? '13:00' })
  if (!j.gig_hours) j.gig_hours = 4
}
function toggle<T>(list: T[], v: T) { const i = list.indexOf(v); if (i >= 0) list.splice(i, 1); else list.push(v) }
function toggleLang(code: string) {
  const i = j.langs.findIndex(l => l.code === code)
  if (i >= 0) j.langs.splice(i, 1); else if (j.langs.length < 6) j.langs.push({ code, level: 'speak' })
}
const langOf = (code: string) => j.langs.find(l => l.code === code)

// the place of work: picked on the map; the area is what shows
const placed = computed(() => !!(j.lat || j.lng))
function picked(p: Picked) {
  const moved = p.lat !== j.lat || p.lng !== j.lng
  j.lat = p.lat; j.lng = p.lng
  if (p.name) j.area = shortPlace(p.name).slice(0, 60)
  if (!j.addr.trim() && p.address) j.addr = p.address.slice(0, 120)
  picking.value = false
  if (moved) emit('place', p.lat, p.lng, draft())
}

let timer = 0
watch(j, () => { clearTimeout(timer); timer = window.setTimeout(runCheck, 500) }, { deep: true, immediate: true })
onBeforeUnmount(() => clearTimeout(timer))
// numbered: an older check that answers late does not stand over a newer one (F11b-9)
let checkSeq = 0
async function runCheck() {
  const n = ++checkSeq
  if (!placed.value) { check.value = null; return }
  const c = await personHireCheck(j, props.id ?? 0).catch(() => null)
  if (n === checkSeq && c) check.value = c
}

async function addPhotos(e: Event) {
  const input = e.target as HTMLInputElement
  // the pictures still going up count too: two quick picks stay within the most (F11b-23)
  const files = [...(input.files ?? [])].slice(0, Math.max(0, PHOTOS_MAX - j.photos.length - uploading.value))
  input.value = ''
  uploading.value += files.length
  for (const f of files) {
    try {
      const p = await postPhoto(f)
      if (j.photos.length < PHOTOS_MAX) j.photos.push({ t: 'image', url: p.url, w: p.w, h: p.h })
    } catch { error.value = t('xz.e.photo') }
    uploading.value--
  }
}

const sym = computed(() => currencySymbol(props.form.currency))
const checks = computed(() => [...CHECKS, 'person_cat', ...(check.value?.checks.min_wage !== undefined ? ['min_wage'] : [])])
const checkName = (c: string) => c === 'min_wage' ? t('hr.ck.min_wage_ok') : c === 'person_cat' ? t('hp.ck.person_cat') : c === 'place' ? t('hp.ck.place') : t('hr.ck.' + c)
const ready = computed(() => !!j.title.trim() && !!j.poster_name.trim() && placed.value && j.pay_min > 0 && j.pay_max >= j.pay_min && !!j.permit &&
  !!check.value && checks.value.every(c => check.value!.checks[c] !== false) && (j.kind !== 'gig' || (j.gig_dates.length > 0 && j.gig_hours > 0)) && !uploading.value)
async function save() {
  if (!ready.value || busy.value) return
  busy.value = true; error.value = ''
  try {
    const r = props.id ? await editPersonJob(props.id, j) : await createPersonJob(j, key)
    emit('done', r.id, r.status)
  } catch (e) { error.value = personHireError(e) }
  busy.value = false
}
const preview = computed(() => ({ pay_min: j.pay_min, pay_max: Math.max(j.pay_max, j.pay_min), pay_unit: j.pay_unit, currency: props.form.currency }))
const left = computed(() => Math.max(0, props.form.today_max - props.form.today))
</script>

<template>
  <form class="pjf" data-testid="person-job-form" @submit.prevent="save">
    <div class="fld kindrow">
      <span class="ci"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="catIcon(j.category)" /></svg></span>
      <span class="grow"><small>{{ t('hp.f.kind_of') }}</small><b data-testid="pj-cat">{{ catName(j.category) }}</b></span>
      <button type="button" class="btn small" data-testid="pj-change-cat" @click="emit('kind', draft())">{{ t('hp.f.change') }}</button>
    </div>
    <label class="fld col"><span>{{ t('hr.f.title') }}</span>
      <input v-model="j.title" maxlength="20" :placeholder="t('hp.f.title_ph')" data-testid="pj-title" /></label>
    <div class="fld col"><span>{{ t('hr.f.kind') }}</span>
      <div class="seg"><button v-for="k in JOB_KINDS" :key="k" type="button" :class="{ on: j.kind === k }" :data-kind="k" @click="j.kind = k">{{ t('jb.kind.' + k) }}</button></div>
      <label class="row"><span class="small muted">{{ t('hr.f.headcount') }}</span><input v-model.number="j.headcount" class="num" type="number" min="1" max="20" /></label></div>
    <label v-if="liveInOK" class="fld sw" data-testid="pj-live-in-row">
      <span><b>{{ t('hp.f.live_in') }}</b><small v-if="j.live_in">{{ t('hp.f.live_in_note') }}</small></span>
      <input v-model="j.live_in" type="checkbox" role="switch" data-testid="pj-live-in" /><i aria-hidden="true"></i></label>
    <div class="fld col"><span>{{ t('hr.f.pay') }}</span>
      <div class="pay"><b class="sym">{{ sym }}</b><input v-model="pay.min" type="number" min="0" inputmode="decimal" :placeholder="t('hr.f.pay_min')" data-testid="pj-pay-min" />
        <span>–</span><input v-model="pay.max" type="number" min="0" inputmode="decimal" :placeholder="t('hr.f.pay_max')" data-testid="pj-pay-max" /></div>
      <div class="seg"><button v-for="u in units" :key="u" type="button" :class="{ on: j.pay_unit === u }" :data-unit="u" @click="j.pay_unit = u">{{ t('jb.unit.' + u) }}</button></div>
      <input v-model="j.pay_note" maxlength="40" :placeholder="t('hr.f.pay_note_ph')" />
      <small v-if="form.min_wage" class="muted">{{ t('hr.ck.min_wage', { pay: minWageText(form.min_wage) }) }}</small></div>
    <div v-if="j.kind === 'gig'" class="fld col" data-testid="pj-gig"><span>{{ t('hr.f.gig') }} <small class="muted">{{ t('hr.f.gig_hint') }}</small></span>
      <div v-for="(d, i) in j.gig_dates" :key="i" class="shift">
        <input v-model="d.date" type="date" :data-gig-date="i" /><input v-model="d.start" type="time" /><input v-model="d.end" type="time" />
        <button type="button" class="btn link small" @click="j.gig_dates.splice(i, 1)">✕</button></div>
      <button v-if="j.gig_dates.length < 14" type="button" class="btn small" @click="addGigDay">+ {{ t('hr.f.gig_add') }}</button>
      <label class="row"><span class="small muted">{{ t('hr.f.gig_hours') }}</span><input v-model.number="j.gig_hours" class="num" type="number" min="1" max="24" data-testid="pj-gig-hours" /></label></div>
    <div v-else class="fld col"><span>{{ t('hr.f.hours') }}</span>
      <input v-model="j.hours_note" maxlength="60" :placeholder="t('hr.f.hours_note_ph')" data-testid="pj-hours" />
      <div class="row"><label class="row"><span class="small muted">{{ t('hr.f.days_week') }}</span><input v-model.number="j.days_week" class="num" type="number" min="0" max="7" /></label>
        <label class="row"><span class="small muted">{{ t('hr.f.hours_week') }}</span><input v-model.number="j.hours_week" class="num" type="number" min="0" max="84" /></label></div></div>

    <div class="fld col" data-testid="pj-place"><span>{{ t('hp.f.place') }}</span>
      <button type="button" class="btn small" data-testid="pj-place-pick" @click="picking = true">📍 {{ placed ? t('hp.f.place_change') : t('hp.f.place_pick') }}</button>
      <template v-if="placed">
        <label class="sub"><small class="muted">{{ t('hp.f.area') }}</small><input v-model="j.area" maxlength="60" :placeholder="t('hp.f.area_ph')" data-testid="pj-area" /></label>
        <label class="sub"><small class="muted">{{ t('hp.f.door') }}</small><input v-model="j.addr" maxlength="120" :placeholder="t('hp.f.door_ph')" data-testid="pj-door" /></label>
        <p class="lock" data-testid="pj-place-note">🔒 {{ t('hp.f.place_note', { area: j.area || form.city }) }}</p>
      </template>
    </div>

    <div class="fld col"><span>{{ t('hr.f.perks') }}</span>
      <div class="chips"><button v-for="p in form.perks" :key="p" type="button" :class="{ on: j.perks.includes(p) }" :data-perk="p" @click="toggle(j.perks, p)">{{ perkName(p) }}</button></div></div>
    <div class="fld col"><span>{{ t('hr.f.langs') }}</span>
      <small class="muted">{{ t('hr.f.lang_hint') }}</small>
      <div class="chips"><button v-for="l in (form.langs.length ? form.langs : HIRE_LANGS)" :key="l" type="button" :class="{ on: !!langOf(l) }" :data-lang="l" @click="toggleLang(l)">{{ langName(l) }}</button></div>
      <div v-for="l in j.langs" :key="l.code" class="row lvl"><span>{{ langName(l.code) }}</span>
        <select v-model="l.level"><option value="speak">{{ t('jb.level.speak') }}</option><option value="fluent">{{ t('jb.level.fluent') }}</option></select></div></div>
    <div class="fld col"><span>{{ t('hr.f.experience') }}</span>
      <div class="seg"><button v-for="x in EXPERIENCE" :key="x" type="button" :class="{ on: j.experience === x }" @click="j.experience = x">{{ t('jb.exp.' + x) }}</button></div></div>
    <div class="fld col"><span>{{ t('hr.f.permit') }}</span>
      <label v-for="p in ['have', 'help']" :key="p" class="row"><input v-model="j.permit" type="radio" :value="p" :data-permit="p" /> {{ t('jb.permit.' + p) }}</label></div>
    <label class="fld col"><span>{{ t('hr.f.body') }}</span>
      <textarea v-model="j.body" rows="5" maxlength="1000" :placeholder="t('hr.f.body_ph')" data-testid="pj-body"></textarea>
      <small class="muted cnt">{{ j.body.length }} / 1000</small></label>
    <div class="fld col"><span>{{ t('hp.f.photos') }}</span>
      <div class="photos">
        <span v-for="(p, i) in j.photos" :key="p.url" class="ph"><img v-small="200" :src="p.url" alt="" /><button type="button" class="x" @click="j.photos.splice(i, 1)">×</button></span>
        <label v-if="j.photos.length + uploading < PHOTOS_MAX" class="ph add"><input type="file" accept="image/*" multiple hidden @change="addPhotos" /><span>📷</span><small>{{ uploading ? t('loading') : t('hr.f.add_photo') }}</small></label>
      </div>
      <small class="muted">{{ t('hp.f.photos_hint') }}</small></div>
    <label class="fld col"><span>{{ t('hp.f.name') }}</span>
      <input v-model="j.poster_name" maxlength="20" data-testid="pj-name" />
      <small class="muted">{{ t('hp.f.name_hint') }}</small></label>

    <div class="fld col ck" data-testid="pj-checks">
      <span>{{ t('hr.ck.title') }}</span>
      <ul>
        <li v-for="c in checks" :key="c" :class="{ ok: check?.checks[c] !== false, bad: check?.checks[c] === false }" :data-check="c" :data-ok="check?.checks[c] !== false">
          <span class="mk">{{ check?.checks[c] === false ? '✕' : '✓' }}</span>{{ checkName(c) }}
          <small v-if="c === 'banned' && check?.rule" class="found">{{ t('hr.e.banned', { rule: t('hr.rule.' + check.rule) }) }}</small>
          <small v-if="c === 'min_wage' && check?.checks.min_wage === false" class="found">{{ t('hr.ck.min_wage_block') }}</small>
          <small v-if="check?.found[c]?.length" class="found">{{ t('hr.ck.found', { words: check.found[c].join('、') }) }}</small></li>
      </ul>
      <p v-for="f in check?.flags ?? []" :key="f" class="flag small" :data-flag="f">⚠ {{ t('hr.flag.' + f) }}</p>
      <p v-if="check?.held" class="small held" data-testid="pj-held">{{ t('hp.f.held') }}</p>
      <p v-if="check?.median_hour" class="small muted">{{ t('hr.ck.median', { pay: money(Math.round(check.median_hour), form.currency) }) }}</p>
    </div>
    <div class="pv">
      <div class="jt"><b>{{ j.title || t('hr.f.title') }}</b><b class="red">{{ j.pay_min ? payText(preview) : '—' }}</b></div>
      <div class="tags"><span>{{ t('jb.kind.' + j.kind) }}</span><span v-if="j.live_in" class="hot">{{ t('jb.p.live_in') }}</span>
        <span v-if="j.kind === 'gig' && j.gig_dates.length" class="gig">{{ gigText(j.gig_dates) }}</span><span>{{ t('jb.exp.' + j.experience) }}</span></div>
      <div class="st">👤 {{ j.poster_name || form.name }} · {{ t('jb.p.badge') }}<template v-if="j.area"> · {{ t('jb.p.area', { area: j.area }) }}</template></div>
    </div>
    <p class="small muted">{{ t('hp.f.level', { live: form.live, live_max: form.live_max, n: left }) }} · {{ t('hr.f.days', { n: form.job_days }) }}</p>
    <div v-if="error" class="banner bad" data-testid="pj-error">⚠ {{ error }}</div>
    <button class="btn primary block" :disabled="!ready || busy" data-testid="pj-save">{{ id ? t('hr.f.save') : t('hr.f.publish') }}</button>
  </form>
  <div v-if="picking" class="sheet-mask pickm" @click.self="picking = false">
    <div class="sheet tall"><PlacePicker :start="placed ? { lat: j.lat, lng: j.lng } : null" keepable @done="picked" @close="picking = false" /></div>
  </div>
</template>

<style scoped>
.pjf { display: grid; gap: 12px; }
.fld { display: grid; gap: 8px; background: var(--paper, #fff); border-radius: 12px; padding: 10px 12px; min-width: 0; }
.fld > span { color: var(--muted); font-size: 14px; }
.fld input:not([type=checkbox]):not([type=radio]), .fld textarea, .fld select { width: 100%; box-sizing: border-box; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; min-width: 0; }
.fld textarea { resize: vertical; }
.fld .num { width: 80px !important; }
.kindrow { display: flex; align-items: center; gap: 10px; }
.kindrow .ci { flex: none; width: 38px; height: 38px; border-radius: 10px; background: #fbf1df; color: #b07d2a; display: grid; place-items: center; }
.kindrow small { display: block; color: var(--muted); font-size: 12px; }
.kindrow b { display: block; font-size: 15px; }
.grow { flex: 1; min-width: 0; }
.row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 14px; }
.lvl { justify-content: space-between; }
.lvl select { width: auto !important; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 12px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.seg { display: flex; flex-wrap: wrap; background: #f2ebe0; border-radius: 10px; padding: 3px; gap: 2px; }
.seg button { flex: 1; border: 0; background: none; border-radius: 8px; padding: 6px 8px; cursor: pointer; font-size: 14px; color: #6b5a48; white-space: nowrap; }
.seg button.on { background: #fff; color: var(--red, #9b1c1c); font-weight: 600; }
.pay { display: flex; align-items: center; gap: 6px; }
.pay input { flex: 1; }
.sym { color: var(--red, #9b1c1c); }
.shift { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr) minmax(0, 1fr) auto; gap: 6px; align-items: center; }
.sub { display: grid; gap: 4px; }
.lock { margin: 0; font-size: 13px; color: #2f6a47; background: #eef6f0; border-radius: 8px; padding: 6px 8px; line-height: 1.5; }
.sw { display: flex; align-items: center; gap: 12px; position: relative; cursor: pointer; }
.sw > span { flex: 1; min-width: 0; display: grid; gap: 2px; }
.sw b { font-size: 14px; font-weight: 600; color: var(--ink); }
.sw small { font-size: 12px; color: #9a5b00; line-height: 1.45; }
.sw input { position: absolute; opacity: 0; width: 1px; height: 1px; }
.sw i { flex: none; width: 44px; height: 26px; border-radius: 13px; background: #dccfbf; position: relative; transition: background .15s; }
.sw i::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .2); transition: inset-inline-start .15s; }
.sw input:checked + i { background: #2f7d4f; }
.sw input:checked + i::after { inset-inline-start: 21px; }
.sw input:focus-visible + i { outline: 2px solid var(--red); outline-offset: 2px; }
.cnt { justify-self: end; }
.photos { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.ph { position: relative; aspect-ratio: 1; border-radius: 10px; overflow: hidden; background: #efe6d8; }
.ph img { width: 100%; height: 100%; object-fit: cover; display: block; }
.ph .x { position: absolute; top: 4px; inset-inline-end: 4px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: rgba(40, 28, 20, .65); color: #fff; cursor: pointer; line-height: 1; }
.ph.add { display: grid; place-content: center; justify-items: center; gap: 4px; border: 1.5px dashed #d9c6a8; background: #fffaf2; cursor: pointer; color: var(--muted); }
.ph.add span { font-size: 22px; }
.ck ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; font-size: 14px; }
.ck li { display: grid; grid-template-columns: 20px 1fr; align-items: baseline; }
.ck li .mk { font-weight: 800; }
.ck li.ok .mk { color: #2f7a2a; }
.ck li.bad { color: var(--bad); }
.ck .found { grid-column: 2; color: var(--bad); }
.flag { color: #a15c07; margin: 0; }
.held { color: #2556a8; margin: 0; }
.pv { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; background: #fbf6ee; display: grid; gap: 6px; }
.pv .jt { display: flex; justify-content: space-between; gap: 8px; }
.red { color: var(--red, #9b1c1c); white-space: nowrap; }
.tags { display: flex; flex-wrap: wrap; gap: 4px; }
.tags span { font-size: 12px; padding: 0 6px; border-radius: 5px; background: #efe6d8; }
.tags span.hot { background: #fbe9c8; color: #9a5b00; }
.tags span.gig { background: #e8eefb; color: #3a5a9b; }
.st { font-size: 13px; color: var(--muted); }
.pickm { z-index: 90; }
.sheet.tall { height: min(90vh, 720px); display: flex; flex-direction: column; }
</style>
