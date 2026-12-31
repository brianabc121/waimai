<script setup lang="ts">
// Writing a job (docs/SECONDHAND_JOBS_DESIGN.md §7.2, screen 09). No field
// for age, sex, looks, marriage, birthplace, people or religion; the list on
// the right ticks itself as the store writes, with what customers will see.
// The kind of job is picked under its industry, a one-off job says its days
// and is paid by the job (docs/OPEN_HIRING_DESIGN.md §5.4, §6.2).
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { newKey } from '../../api'
import { currencySymbol, t, toMinor } from '../../i18n'
import { CHECKS, createJob, editJob, hireCheck, hireError, minWageText, writeJob, type JobCheck, type JobForm, type JobIn } from '../../hiring'
import { EXPERIENCE, HIRE_LANGS, JOB_KINDS, PAY_UNITS, catIcon, catName, gigText, indIcon, indName, langName, payText, perkName } from '../../jobs'
import { money } from '../../moneyFmt'
import { uploadPostImage } from '../feed/postUpload'

const props = defineProps<{ bid: number; form: JobForm; job: JobIn; id?: number }>()
const emit = defineEmits<{ done: [status: string]; cancel: [] }>()

const j = reactive<JobIn>(JSON.parse(JSON.stringify(props.job)))
// the pay is typed in the money's main unit and kept in its minor unit
const pay = reactive({ min: j.pay_min ? String(j.pay_min / 100) : '', max: j.pay_max ? String(j.pay_max / 100) : '' })
watch(pay, p => { j.pay_min = toMinor(p.min); j.pay_max = toMinor(p.max) })
const check = ref<JobCheck | null>(null)
const busy = ref(false), error = ref(''), uploading = ref(false)
// "帮我写描述" (§7.2): the form and a few words, into the box
const hint = ref(''), writing = ref(false)
const canWrite = computed(() => !!j.category && !!j.title.trim())
async function write() {
  if (!canWrite.value || writing.value) return
  writing.value = true; error.value = ''
  try {
    const r = await writeJob(props.bid, j, hint.value.trim())
    if (r.text && (!j.body.trim() || confirm(t('hr.w.replace')))) j.body = r.text
  } catch (e) { error.value = hireError(e) }
  writing.value = false
}
const key = newKey()

// the industry the kinds of job are picked under: the job's own, else the
// one the form opens on
const catOf = (code: string) => props.form.categories.find(c => c.code === code)
const ind = ref(catOf(j.category)?.industry ?? props.form.industry ?? 'food')
const inds = computed(() => props.form.industries.filter(i => props.form.categories.some(c => c.industry === i.code)))
const indCats = computed(() => props.form.categories.filter(c => c.industry === ind.value))
function pickInd(i: string) {
  ind.value = i
  if (catOf(j.category)?.industry !== i) j.category = indCats.value[0]?.code ?? j.category
}
// a one-off job is paid by the hour, the day or the job; by the job only it
const units = computed(() => PAY_UNITS.filter(u => j.kind === 'gig' ? u !== 'month' : u !== 'job'))
watch(() => j.kind, k => {
  if (!units.value.includes(j.pay_unit as any)) j.pay_unit = k === 'gig' ? 'job' : 'day'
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

let timer = 0
watch(j, () => { clearTimeout(timer); timer = window.setTimeout(runCheck, 500) }, { deep: true, immediate: true })
onBeforeUnmount(() => clearTimeout(timer))
// numbered: an older check that answers late does not stand over a newer one (F11b-9)
let checkSeq = 0
async function runCheck() {
  const n = ++checkSeq
  const c = await hireCheck(props.bid, j, props.id ?? 0).catch(() => null)
  if (n === checkSeq && c) check.value = c
}

function toggle<T>(list: T[], v: T) { const i = list.indexOf(v); if (i >= 0) list.splice(i, 1); else list.push(v) }
const hasShift = (name: string) => j.shifts.some(s => s.name === name)
function toggleShift(s: { name: string; start: string; end: string }) {
  const i = j.shifts.findIndex(x => x.name === s.name)
  if (i >= 0) j.shifts.splice(i, 1); else if (j.shifts.length < 6) j.shifts.push({ ...s })
}
function toggleLang(code: string) {
  const i = j.langs.findIndex(l => l.code === code)
  if (i >= 0) j.langs.splice(i, 1); else if (j.langs.length < 6) j.langs.push({ code, level: 'speak' })
}
const langOf = (code: string) => j.langs.find(l => l.code === code)
const ownShifts = computed(() => j.shifts.filter(s => !props.form.shifts.some(f => f.name === s.name)))
function addShift() { if (j.shifts.length < 6) j.shifts.push({ name: '', start: '09:00', end: '17:00' }) }

async function addPhotos(e: Event) {
  const files = [...((e.target as HTMLInputElement).files ?? [])].slice(0, 6 - j.photos.length)
  ;(e.target as HTMLInputElement).value = ''
  uploading.value = true; error.value = ''
  try { for (const f of files) j.photos.push(await uploadPostImage(props.bid, f)) } catch (err) { error.value = hireError(err) }
  uploading.value = false
}

const sym = computed(() => currencySymbol(props.form.currency))
// the checks on the list: the minimum wage too where the law blocks under it
const checks = computed(() => [...CHECKS, ...(check.value?.checks.min_wage !== undefined ? ['min_wage'] as const : [])])
const ready = computed(() => !!j.title.trim() && j.pay_min > 0 && j.pay_max >= j.pay_min && !!j.permit && !!check.value &&
  checks.value.every(c => check.value!.checks[c] !== false) && (j.kind !== 'gig' || (j.gig_dates.length > 0 && j.gig_hours > 0)))
async function save() {
  busy.value = true; error.value = ''
  try {
    const r = props.id ? await editJob(props.bid, props.id, j) : await createJob(props.bid, j, key)
    emit('done', r.status)
  } catch (e) { error.value = hireError(e) }
  busy.value = false
}
const preview = computed(() => ({ pay_min: j.pay_min, pay_max: Math.max(j.pay_max, j.pay_min), pay_unit: j.pay_unit, currency: props.form.currency }))
const brandName = (id: number) => props.form.brands.find((b, i) => props.form.brand_ids[i] === id)?.name ?? ''
</script>

<template>
  <div class="jf" data-testid="job-form">
    <form class="ox-panel fm" @submit.prevent="save">
      <label v-if="form.brands.length > 1" class="f"><span>{{ t('hr.f.brand') }}</span>
        <select v-model="j.brand_id"><option v-for="(b, i) in form.brands" :key="form.brand_ids[i]" :value="form.brand_ids[i]">{{ b.name }}</option></select></label>
      <div v-if="inds.length > 1" class="f"><span>{{ t('hr.f.industry') }}</span>
        <div class="chips inds" data-testid="job-inds"><button v-for="i in inds" :key="i.code" type="button" :class="{ on: ind === i.code }" :data-ind="i.code" @click="pickInd(i.code)">
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="indIcon(i.code)" /></svg>{{ indName(i.code) }}</button></div></div>
      <div class="f"><span>{{ t('hr.f.category') }}</span>
        <div class="chips"><button v-for="c in indCats" :key="c.code" type="button" :class="{ on: j.category === c.code }" :data-cat="c.code" @click="j.category = c.code">
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="catIcon(c.code)" /></svg>{{ catName(c.code) }}</button></div>
        <small v-if="catOf(j.category)?.prereview" class="muted" data-testid="job-prereview">{{ t('hr.f.prereview') }}</small></div>
      <label class="f"><span>{{ t('hr.f.title') }}</span>
        <input v-model="j.title" maxlength="20" :placeholder="t('hr.f.title_ph')" data-testid="job-title" /></label>
      <div class="two">
        <div class="f"><span>{{ t('hr.f.kind') }}</span>
          <div class="seg"><button v-for="k in JOB_KINDS" :key="k" type="button" :class="{ on: j.kind === k }" :data-kind="k" @click="j.kind = k">{{ t('jb.kind.' + k) }}</button></div></div>
        <label class="f"><span>{{ t('hr.f.headcount') }}</span><input v-model.number="j.headcount" type="number" min="1" max="20" data-testid="job-headcount" /></label>
      </div>
      <div class="f"><span>{{ t('hr.f.pay') }}</span>
        <div class="pay">
          <span class="sym">{{ sym }}</span><input v-model="pay.min" type="number" min="0" inputmode="decimal" :placeholder="t('hr.f.pay_min')" data-testid="job-pay-min" />
          <span>–</span><input v-model="pay.max" type="number" min="0" inputmode="decimal" :placeholder="t('hr.f.pay_max')" data-testid="job-pay-max" />
          <div class="seg"><button v-for="u in units" :key="u" type="button" :class="{ on: j.pay_unit === u }" :data-unit="u" @click="j.pay_unit = u">{{ t('jb.unit.' + u) }}</button></div>
        </div>
        <input v-model="j.pay_note" maxlength="40" :placeholder="t('hr.f.pay_note_ph')" /></div>
      <div v-if="j.kind === 'gig'" class="f gig" data-testid="job-gig"><span>{{ t('hr.f.gig') }} <small class="muted">{{ t('hr.f.gig_hint') }}</small></span>
        <div v-for="(d, i) in j.gig_dates" :key="i" class="shift">
          <input v-model="d.date" type="date" :data-gig-date="i" /><input v-model="d.start" type="time" /><input v-model="d.end" type="time" />
          <button type="button" class="btn link small" @click="j.gig_dates.splice(i, 1)">✕</button></div>
        <button v-if="j.gig_dates.length < 14" type="button" class="btn small" data-testid="job-gig-add" @click="addGigDay">+ {{ t('hr.f.gig_add') }}</button>
        <label class="f"><span class="small">{{ t('hr.f.gig_hours') }}</span><input v-model.number="j.gig_hours" type="number" min="1" max="24" data-testid="job-gig-hours" /></label></div>
      <div v-if="j.kind !== 'gig'" class="f"><span>{{ t('hr.f.hours') }} <small class="muted">{{ t('hr.f.shifts_hint') }}</small></span>
        <div v-if="form.shifts.length" class="chips"><button v-for="s in form.shifts" :key="s.name" type="button" :class="{ on: hasShift(s.name) }" @click="toggleShift(s)">{{ s.name }} {{ s.start }}–{{ s.end }}</button></div>
        <div v-for="(s, i) in ownShifts" :key="i" class="shift">
          <input v-model="s.name" maxlength="20" :placeholder="t('hr.f.shift_ph')" /><input v-model="s.start" type="time" /><input v-model="s.end" type="time" />
          <button type="button" class="btn link small" @click="j.shifts.splice(j.shifts.indexOf(s), 1)">✕</button></div>
        <button v-if="j.shifts.length < 6" type="button" class="btn small" @click="addShift">+ {{ t('hr.f.add_shift') }}</button>
        <input v-model="j.hours_note" maxlength="60" :placeholder="t('hr.f.hours_note_ph')" />
        <div class="two"><label class="f"><span class="small">{{ t('hr.f.days_week') }}</span><input v-model.number="j.days_week" type="number" min="0" max="7" /></label>
          <label class="f"><span class="small">{{ t('hr.f.hours_week') }}</span><input v-model.number="j.hours_week" type="number" min="0" max="84" /></label></div></div>
      <div class="f"><span>{{ t('hr.f.perks') }}</span>
        <div class="chips"><button v-for="p in form.perks" :key="p" type="button" :class="{ on: j.perks.includes(p) }" :data-perk="p" @click="toggle(j.perks, p)">{{ perkName(p) }}</button></div></div>
      <div class="f"><span>{{ t('hr.f.langs') }} <small class="muted">{{ t('hr.f.lang_hint') }}</small></span>
        <div class="chips"><button v-for="l in (form.langs.length ? form.langs : HIRE_LANGS)" :key="l" type="button" :class="{ on: !!langOf(l) }" :data-lang="l" @click="toggleLang(l)">{{ langName(l) }}</button></div>
        <div v-for="l in j.langs" :key="l.code" class="lvl"><span>{{ langName(l.code) }}</span>
          <select v-model="l.level"><option value="speak">{{ t('jb.level.speak') }}</option><option value="fluent">{{ t('jb.level.fluent') }}</option></select></div></div>
      <div class="f"><span>{{ t('hr.f.experience') }}</span>
        <div class="seg"><button v-for="x in EXPERIENCE" :key="x" type="button" :class="{ on: j.experience === x }" @click="j.experience = x">{{ t('jb.exp.' + x) }}</button></div></div>
      <div class="f"><span>{{ t('hr.f.permit') }}</span>
        <label v-for="p in ['have', 'help']" :key="p" class="radio"><input v-model="j.permit" type="radio" :value="p" :data-permit="p" /> {{ t('jb.permit.' + p) }}</label></div>
      <div v-if="form.write" class="aiw" data-testid="job-write-row">
        <input v-model="hint" maxlength="200" :placeholder="t('hr.w.hint_ph')" data-testid="job-write-hint" />
        <button type="button" class="btn small" :disabled="writing || !canWrite" data-testid="job-write" @click="write">✨ {{ writing ? t('hr.w.busy') : t('hr.w.go') }}</button>
        <small class="muted">{{ t('hr.w.note') }}</small>
      </div>
      <label class="f"><span>{{ t('hr.f.body') }}</span>
        <textarea v-model="j.body" rows="6" maxlength="1000" :placeholder="t('hr.f.body_ph')" data-testid="job-body"></textarea>
        <small class="muted cnt">{{ j.body.length }} / 1000</small></label>
      <div class="f"><span>{{ t('hr.f.photos') }}</span>
        <div class="photos">
          <span v-for="(p, i) in j.photos" :key="i" class="ph"><img v-small="84" :src="p.url" alt="" /><button type="button" @click="j.photos.splice(i, 1)">✕</button></span>
          <label v-if="j.photos.length < 6" class="ph add">{{ uploading ? t('hr.f.uploading') : '+ ' + t('hr.f.add_photo') }}
            <input type="file" accept="image/*" multiple hidden :disabled="uploading" @change="addPhotos" /></label>
        </div></div>
      <div class="f"><span>{{ t('hr.f.place') }} <small class="muted">{{ t('hr.f.place_hint') }}</small></span><p class="addr">{{ form.address }}</p></div>
      <p class="small muted">{{ t('hr.f.days', { n: form.job_days }) }}</p>
      <div v-if="error" class="banner bad" data-testid="job-form-error">{{ error }}</div>
      <div class="acts">
        <button type="button" class="btn" @click="emit('cancel')">{{ t('hr.f.cancel') }}</button>
        <button class="btn primary" :disabled="busy || uploading || !ready" data-testid="job-save">{{ id ? t('hr.f.save') : t('hr.f.publish') }}</button>
      </div>
    </form>

    <aside class="side">
      <div class="ox-panel ck" data-testid="job-checks">
        <h3>{{ t('hr.ck.title') }}</h3>
        <ul>
          <li v-for="c in checks" :key="c" :class="{ ok: check?.checks[c] !== false, bad: check?.checks[c] === false }" :data-check="c" :data-ok="check?.checks[c] !== false">
            <span class="mk">{{ check?.checks[c] === false ? '✕' : '✓' }}</span>{{ t(c === 'min_wage' ? 'hr.ck.min_wage_ok' : 'hr.ck.' + c) }}
            <small v-if="c === 'banned' && check?.rule" class="found">{{ t('hr.e.banned', { rule: t('hr.rule.' + check.rule) }) }}</small>
            <small v-if="c === 'min_wage' && check?.checks.min_wage === false" class="found">{{ t('hr.ck.min_wage_block') }}</small>
            <small v-if="check?.found[c]?.length" class="found">{{ t('hr.ck.found', { words: check.found[c].join('、') }) }}</small></li>
        </ul>
        <p v-for="f in check?.flags ?? []" :key="f" class="flag small" :data-flag="f">⚠ {{ t('hr.flag.' + f) }}</p>
        <p v-if="check?.held" class="small held" data-testid="job-held">{{ t('hr.ck.held') }}</p>
        <p v-if="check?.min_wage" class="small muted">{{ t('hr.ck.min_wage', { pay: minWageText(check.min_wage) }) }}<template v-if="check.min_wage.region"> · {{ check.min_wage.region }}</template></p>
        <p v-if="check?.median_hour" class="small muted">{{ t('hr.ck.median', { pay: money(Math.round(check.median_hour), form.currency) }) }}</p>
      </div>
      <div class="ox-panel pv">
        <h3>{{ t('hr.preview') }}</h3>
        <div class="pvcard">
          <div class="jt"><b>{{ j.title || t('hr.f.title') }}</b><b class="red">{{ j.pay_min ? payText(preview) : '—' }}</b></div>
          <div class="tags"><span>{{ t('jb.kind.' + j.kind) }}</span><span v-if="j.kind === 'gig' && j.gig_dates.length" class="gig">{{ gigText(j.gig_dates) }}</span><span v-for="p in j.perks.filter(x => x === 'meals' || x === 'housing')" :key="p" class="hot">{{ perkName(p) }}</span>
            <span v-if="j.langs.length">{{ j.langs.slice(0, 2).map(l => langName(l.code)).join(' / ') }}</span><span>{{ t('jb.exp.' + j.experience) }}</span></div>
          <div class="st">{{ brandName(j.brand_id) || form.brands[0]?.name }} · {{ catName(j.category) }}</div>
          <p v-if="j.body" class="body">{{ j.body.slice(0, 160) }}</p>
          <p class="promise">🛡 {{ form.hire_only ? t('jb.ho.promise') : t('jb.promise_text') }}</p>
        </div>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.jf { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 14px; align-items: start; }
.fm { display: grid; gap: 14px; }
.f { display: grid; gap: 6px; min-width: 0; }
.f > span { font-weight: 600; color: #2f1810; }
input, select, textarea { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; background: #fff; min-width: 0; }
textarea { resize: vertical; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips button { border: 1px solid var(--line); background: #fff; color: #5b4636; border-radius: 999px; padding: 4px 12px; cursor: pointer; font: inherit; font-size: 14px; }
.chips button.on { border-color: var(--brand); color: var(--brand); background: var(--pink); font-weight: 600; }
.seg { display: inline-flex; flex-wrap: wrap; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; }
.seg button { border: 0; background: none; padding: 6px 12px; cursor: pointer; font: inherit; color: #5b4636; }
.seg button.on { background: var(--pink); color: var(--brand); font-weight: 700; }
.pay { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.pay input { width: 110px; }
.sym { color: var(--muted); }
.shift { display: grid; grid-template-columns: 1fr auto auto auto; gap: 6px; align-items: center; }
.lvl { display: flex; align-items: center; justify-content: space-between; gap: 8px; max-width: 320px; }
.radio { display: flex; gap: 8px; align-items: center; font-weight: 400; }
.cnt { justify-self: end; }
.aiw { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 6px 8px; align-items: center; background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; }
.aiw small { grid-column: 1 / -1; }
.photos { display: flex; flex-wrap: wrap; gap: 8px; }
.ph { position: relative; width: 84px; height: 84px; border-radius: 8px; overflow: hidden; border: 1px solid var(--line); display: grid; place-items: center; background: #fbf6ee; cursor: pointer; font-size: 12px; color: #6f5a4b; text-align: center; }
.ph img { width: 100%; height: 100%; object-fit: cover; }
.ph button { position: absolute; top: 2px; inset-inline-end: 2px; border: 0; border-radius: 50%; width: 20px; height: 20px; background: rgba(0, 0, 0, .55); color: #fff; cursor: pointer; font-size: 11px; }
.addr { margin: 0; }
.acts { display: flex; justify-content: flex-end; gap: 10px; }
.side { display: grid; gap: 14px; position: sticky; top: 12px; }
.ck ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 8px; }
.ck li { display: grid; grid-template-columns: 20px 1fr; align-items: baseline; }
.ck li .mk { font-weight: 800; }
.ck li.ok .mk { color: #2f7a2a; }
.ck li.bad { color: var(--bad); }
.ck .found { grid-column: 2; color: var(--bad); }
.flag { color: #a15c07; margin: 8px 0 0; }
.held { color: #2556a8; margin: 8px 0 0; }
.pvcard { border: 1px solid var(--line); border-radius: 14px; padding: 12px; background: #fbf6ee; display: grid; gap: 8px; }
.pvcard .jt { display: flex; justify-content: space-between; gap: 8px; }
.red { color: var(--brand); white-space: nowrap; }
.tags { display: flex; flex-wrap: wrap; gap: 4px; }
.tags span { font-size: 12px; padding: 0 6px; border-radius: 5px; background: #efe6d8; }
.tags span.hot { background: #fbe9c8; color: #9a5b00; }
.tags span.gig { background: #e8eefb; color: #3a5a9b; }
.chips button svg { margin-inline-end: 4px; vertical-align: -2px; }
.gig .shift { grid-template-columns: 1fr auto auto auto; }
.st { font-size: 13px; color: var(--muted); }
.body { margin: 0; font-size: 13px; white-space: pre-wrap; }
.promise { margin: 0; font-size: 12px; color: #2f6a47; background: #eef6f0; border-radius: 8px; padding: 6px 8px; }
@media (max-width: 1023px) {
  .jf { grid-template-columns: minmax(0, 1fr); }
  .side { position: static; }
}
</style>
