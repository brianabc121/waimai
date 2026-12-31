<script setup lang="ts">
// 入库台 (docs/PARCEL_DESIGN.md §5.3, effect picture 06): the tracking
// number first (a scanner types it and presses Enter); a forecast parcel
// shows whose it is, otherwise the mark read off the label finds the member
// (three characters suggest), and nothing leaves it unclaimed. Weigh, measure
// if wanted, shelve, take in; then a photo of the outside. On the right the
// parcels by view: today's, unclaimed, claims to check, forecast and not in,
// in stock, problems.
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, upload } from '../../api'
import { t } from '../../i18n'
import { shrink } from '../../photo'
import ScaleButton from './ScaleButton.vue'
import { labelSettings, parcelLabel, printLabels } from './labels'
import ParcelImportSheet from './ParcelImportSheet.vue'
import { GOODS, PROBLEMS, goodsText, kg, myWarehouse, parcelBase, parcelStateText, pillTone, sides, parcelPhoto,
  type LabelResult, type MarkHint, type ParcelView, type ParcelWarehouse } from '../../parcel'

const route = useRoute(), router = useRouter()
const VIEWS = ['today', 'unknown', 'claims', 'forecast', 'stored', 'problem', 'all'] as const
const view = ref<string>(VIEWS.includes(route.query.view as never) ? String(route.query.view) : 'today')
const q = ref(''), list = ref<ParcelView[]>([]), error = ref(''), notice = ref(''), busy = ref(false)
const warehouses = ref<ParcelWarehouse[]>([])

async function load() {
  try {
    list.value = (await get<{ parcels: ParcelView[] }>(`${parcelBase()}/parcels?view=${view.value}&q=${encodeURIComponent(q.value.trim())}`)).parcels
  } catch (e) { error.value = (e as Error).message }
}
onMounted(async () => {
  try { warehouses.value = (await get<{ warehouses: ParcelWarehouse[] }>(`${parcelBase()}/warehouses`)).warehouses
    .filter(w => w.active && (!myWarehouse() || w.id === myWarehouse())) } catch { /* the desk still works */ }
  if (warehouses.value.length) f.value.warehouse_id = warehouses.value[0].id
  await load()
  if (focusFree(trackIn.value)) trackIn.value?.focus()
})
watch(view, v => { void router.replace({ query: { ...route.query, view: v } }); void load() })
watch(() => route.query.view, v => { if (typeof v === 'string' && VIEWS.includes(v as never)) view.value = v })
let typing = 0
watch(q, () => { clearTimeout(typing); typing = window.setTimeout(load, 300) })

// ---- taking one in ----
const blank = () => ({ tracking: '', courier: '', warehouse_id: warehouses.value[0]?.id ?? 0, mark: '', kg: '', l: '', w: '', h: '', goods_type: '', shelf: '', problem: '', problem_note: '' })
const f = ref(blank())
// a slow answer moves the cursor only when nobody has gone on typing in
// another box: the keys typed there would land in the wrong one (the weight
// typed into the tracking number, CI parcel.cjs)
function focusFree(from?: HTMLElement) {
  const a = document.activeElement
  return !a || a === document.body || a === from
}
const found = ref<ParcelView | null>(null), looked = ref(false)
const trackIn = ref<HTMLInputElement>()
// an answer for a number no longer in the box is dropped, and the number
// looked up already (Enter, then leaving the box) is not asked again
// (review 5b80f72 F08-7)
let asking = ''
async function lookUp() {
  const tr = f.value.tracking.trim()
  if (tr.length < 6 || looked.value || asking === tr) return
  asking = tr
  error.value = ''; notice.value = ''
  try {
    const got = (await get<{ parcel: ParcelView | null }>(`${parcelBase()}/inbound?tracking=${encodeURIComponent(tr)}`)).parcel
    if (f.value.tracking.trim() !== tr) return
    found.value = got
    looked.value = true
    if (found.value?.goods_type) f.value.goods_type = found.value.goods_type
    if (found.value?.courier) f.value.courier = found.value.courier
    await nextTick(); if (focusFree(trackIn.value)) kgIn.value?.focus()
  } catch (e) { if (f.value.tracking.trim() === tr) error.value = (e as Error).message } finally { if (asking === tr) asking = '' }
}
watch(() => f.value.tracking, () => { looked.value = false; found.value = null })
const kgIn = ref<HTMLInputElement>()
// a steady weight on the scale fills the weight of the parcel being taken in
function weighed(g: number) { if (looked.value && !already.value) f.value.kg = String(g / 1000) }
const already = computed(() => !!found.value && found.value.status !== 'forecast')
// the mark typed from the label: three characters suggest members
const hints = ref<MarkHint[]>([])
let hinting = 0
watch(() => f.value.mark, m => {
  clearTimeout(hinting)
  if (m.trim().length < 3) { hints.value = []; return }
  hinting = window.setTimeout(async () => {
    hints.value = (await get<{ marks: MarkHint[] }>(`${parcelBase()}/marks?q=${encodeURIComponent(m.trim())}`).catch(() => ({ marks: [] }))).marks
  }, 200)
})
const grams = (s: string) => Math.round(Number(s) * 1000)
const cm = (s: string) => Math.ceil(Number(s) || 0)
// a forecast parcel's label is checked: someone may have forecast another
// person's tracking number (docs/SECURITY_REVIEW_NEW_MODULES.md R14)
const canSave = computed(() => looked.value && !already.value && grams(f.value.kg) > 0 && !busy.value && (!found.value || !!f.value.mark.trim()))
const last = ref<ParcelView | null>(null)
// a partner warehouse's sheet (第四批)
const importing = ref(false)
// 库位标签: the mark big, the shelf, a QR of the tracking number, on the store's paper
async function printLabel(p: ParcelView) {
  const paper = await labelSettings()
  await printLabels([parcelLabel(p, paper.label_name)], paper.label_size)
}
async function save() {
  if (!canSave.value) return
  busy.value = true; error.value = ''
  try {
    const p = await post<ParcelView>(`${parcelBase()}/inbound`, {
      tracking: f.value.tracking.trim(), courier: f.value.courier.trim(), warehouse_id: f.value.warehouse_id, mark: f.value.mark.trim(),
      weight_g: grams(f.value.kg), l: cm(f.value.l), w: cm(f.value.w), h: cm(f.value.h), goods_type: f.value.goods_type, shelf: f.value.shelf.trim(),
      problem: f.value.problem, problem_note: f.value.problem_note.trim(),
    })
    last.value = p
    notice.value = found.value && !p.mark ? t('jy.d.mark_differs') : t('jy.d.saved', { tracking: p.tracking, who: p.mark ? `${p.mark} ${p.customer_name ?? ''}` : t('jy.d.unclaimed') })
    const keep = f.value.warehouse_id
    f.value = { ...blank(), warehouse_id: keep }
    found.value = null; looked.value = false
    void load()
    await nextTick(); trackIn.value?.focus()
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}

// ---- photos: of the outside, or inside when asked ----
const photoFor = ref<{ p: ParcelView; kind: 'outside' | 'open' | 'label' } | null>(null)
const photoIn = ref<HTMLInputElement>()
function takePhoto(p: ParcelView, kind: 'outside' | 'open' | 'label') { photoFor.value = { p, kind }; photoIn.value?.click() }
async function sendPhoto(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  const at = photoFor.value
  ;(e.target as HTMLInputElement).value = ''
  if (!file || !at) return
  if (at.kind === 'label') return readLabel(at.p, file)
  busy.value = true; error.value = ''
  try {
    const p = await upload<ParcelView>(`${parcelBase()}/parcels/${at.p.id}/photos?kind=${at.kind}`, await shrink(file))
    if (last.value?.id === p.id) last.value = p
    notice.value = t('jy.d.photo_done')
    void load()
  } catch (err) { error.value = (err as Error).message }
  busy.value = false
}

// ---- AI reads an unclaimed parcel's label (§20): the members it may be; the person chooses ----
const lr = ref<{ p: ParcelView; r: LabelResult } | null>(null)
async function readLabel(p: ParcelView, file?: File) {
  busy.value = true; error.value = ''
  try {
    const r = file ? await upload<LabelResult>(`${parcelBase()}/parcels/${p.id}/label`, await shrink(file))
      : await post<LabelResult>(`${parcelBase()}/parcels/${p.id}/label?again=1`, {})
    lr.value = { p, r }
    void load()
  } catch (err) { error.value = (err as Error).message }
  busy.value = false
}
// the number read off the label is not this parcel's: maybe the wrong label
const otherNo = computed(() => {
  const no = lr.value?.r.read?.tracking.replace(/[^A-Za-z0-9]/g, '').toUpperCase()
  return no && lr.value && no !== lr.value.p.tracking.toUpperCase() ? no : ''
})
const giveTo = (p: ParcelView, mark: string) => act(() => post(`${parcelBase()}/parcels/${p.id}/give`, { mark })).then(() => {
  if (!error.value) { lr.value = null; notice.value = t('jy.lr.given', { mark }) }
})

// ---- unclaimed, claims and problems ----
async function act(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
function give(p: ParcelView) {
  const mark = prompt(t('jy.d.give_ask'), '')
  if (mark?.trim()) void act(() => post(`${parcelBase()}/parcels/${p.id}/give`, { mark: mark.trim() }))
}
const claimOk = (p: ParcelView) => act(() => post(`${parcelBase()}/parcels/${p.id}/give`, { mark: p.claim_mark }))
function claimNo(p: ParcelView) {
  if (confirm(t('jy.d.claim_no_ask', { mark: p.claim_mark ?? '' }))) void act(() => post(`${parcelBase()}/parcels/${p.id}/give`, { mark: '' }))
}
const problemFor = ref<ParcelView | null>(null), pb = ref({ problem: 'confirm', note: '' })
function markProblem(p: ParcelView) { problemFor.value = p; pb.value = { problem: p.problem || 'confirm', note: p.problem_note } }
const saveProblem = () => act(async () => {
  await post(`${parcelBase()}/parcels/${problemFor.value!.id}/problem`, { problem: pb.value.problem, note: pb.value.note.trim() })
  problemFor.value = null
})
const clearProblem = (p: ParcelView) => act(() => post(`${parcelBase()}/parcels/${p.id}/problem`, { problem: '', note: '' }))
const day = (iso: string | null) => iso ? iso.slice(0, 10) : ''
</script>

<template>
  <div class="page ox-page" data-testid="parcel-desk">
    <div class="ox-head"><div><h1>{{ t('jy.d.title') }}</h1><p class="ox-sub">{{ t('jy.d.sub') }}</p></div>
      <div class="ox-acts"><button class="btn" data-testid="desk-import" @click="importing = true">{{ t('jy.im.button') }}</button></div></div>
    <div v-if="error" class="banner bad" data-testid="desk-error">{{ error }}</div>
    <div v-if="!warehouses.length" class="banner warn">{{ t('jy.d.need_warehouse') }}</div>

    <div class="ox-split wide">
      <section class="ox-panel" data-testid="desk-form">
        <label class="field"><span>{{ t('jy.tracking') }}</span>
          <input ref="trackIn" v-model="f.tracking" class="big-in" maxlength="40" :placeholder="t('jy.d.scan')" autocomplete="off" data-testid="desk-tracking"
            @keydown.enter.prevent="lookUp" @blur="lookUp" /></label>
        <template v-if="looked">
          <div v-if="already" class="banner warn" data-testid="desk-already">{{ t('jy.d.found_in') }} · {{ found!.mark || t('jy.d.unclaimed') }} · {{ parcelStateText(found!) }}</div>
          <div v-else-if="found" class="banner ok" data-testid="desk-forecast">
            <b>{{ t('jy.d.found_forecast') }}</b> · {{ found.mark }} {{ found.customer_name }}
            <div class="small">{{ found.goods }}<template v-if="found.qty > 1"> ×{{ found.qty }}</template><template v-if="found.goods_type"> · {{ goodsText(found.goods_type) }}</template>
              <template v-if="found.value_cny"> · {{ t('jy.yuan', { n: found.value_cny / 100 }) }}</template></div>
            <div v-if="found.want_photo" class="small"><b>{{ t('jy.d.want_photo') }}</b></div>
            <div v-if="found.note" class="small">“{{ found.note }}”</div>
            <label class="field" style="margin-top: 8px"><span>{{ t('jy.d.check_mark') }}</span>
              <input v-model="f.mark" maxlength="20" autocomplete="off" data-testid="desk-check-mark" /></label>
          </div>
          <template v-else>
            <p class="muted small">{{ t('jy.d.not_found') }}</p>
            <label class="field"><span>{{ t('jy.mark') }} <i class="muted">{{ t('jy.d.mark_hint') }}</i></span>
              <input v-model="f.mark" maxlength="20" autocomplete="off" data-testid="desk-mark" /></label>
            <div v-if="hints.length" class="hints">
              <button v-for="h in hints" :key="h.member_id" type="button" class="btn small" @click="f.mark = h.mark; hints = []">{{ h.mark }} · {{ h.name }} · ****{{ h.phone4 }}</button>
            </div>
          </template>
          <div v-if="!already" class="grid">
            <label v-if="warehouses.length > 1" class="field"><span>{{ t('jy.d.warehouse') }}</span>
              <select v-model.number="f.warehouse_id"><option v-for="w in warehouses" :key="w.id" :value="w.id">{{ w.name }}</option></select></label>
            <ScaleButton class="wide" @weight="weighed" />
            <label class="field"><span>{{ t('jy.d.kg') }}</span><input ref="kgIn" v-model="f.kg" type="number" min="0.001" step="0.001" inputmode="decimal" data-testid="desk-kg" @keydown.enter.prevent="save" /></label>
            <label class="field"><span>{{ t('jy.shelf') }}</span><input v-model="f.shelf" maxlength="20" data-testid="desk-shelf" /></label>
            <label class="field"><span>{{ t('jy.courier') }}</span><input v-model="f.courier" maxlength="30" /></label>
            <label class="field"><span>{{ t('jy.goods_type') }}</span>
              <select v-model="f.goods_type"><option value="">—</option><option v-for="g in GOODS" :key="g" :value="g">{{ goodsText(g) }}</option></select></label>
            <div class="field wide"><span class="lbl">{{ t('jy.d.lwh') }}</span>
              <div class="lwh"><input v-model="f.l" type="number" min="1" max="1000" inputmode="numeric" /><i>×</i><input v-model="f.w" type="number" min="1" max="1000" inputmode="numeric" /><i>×</i><input v-model="f.h" type="number" min="1" max="1000" inputmode="numeric" /></div></div>
            <label class="field"><span>{{ t('jy.d.problem') }}</span>
              <select v-model="f.problem" data-testid="desk-problem"><option value="">{{ t('jy.d.no_problem') }}</option><option v-for="x in PROBLEMS" :key="x" :value="x">{{ t('jy.pb.' + x) }}</option></select></label>
            <label v-if="f.problem" class="field"><span>{{ t('jy.d.problem_note') }}</span><input v-model="f.problem_note" maxlength="200" data-testid="desk-problem-note" /></label>
          </div>
          <button v-if="!already" class="btn primary block" :disabled="!canSave" data-testid="desk-save" @click="save">{{ t('jy.d.save') }}</button>
        </template>
        <div v-if="notice" class="banner ok saved" data-testid="desk-notice">{{ notice }}</div>
        <div v-if="last" class="row wrap acts">
          <button class="btn small primary" data-testid="desk-print" @click="printLabel(last)">{{ t('jy.lb.print') }}</button>
          <button class="btn small" :disabled="busy" data-testid="desk-photo" @click="takePhoto(last, 'outside')">{{ t('jy.d.photo_out') }}</button>
          <button class="btn small" :disabled="busy" @click="takePhoto(last, 'open')">{{ t('jy.d.photo_open') }}</button>
          <span class="muted small">{{ t('jy.photos') }} {{ last.photos.length }}</span>
        </div>
        <input ref="photoIn" type="file" accept="image/*" capture="environment" hidden @change="sendPhoto" />
      </section>

      <section class="ox-panel flush">
        <div class="ox-tools pad">
          <div class="ox-chips">
            <button v-for="v in VIEWS" :key="v" :class="{ on: view === v }" :data-view="v" @click="view = v">{{ t('jy.d.v.' + v) }}</button>
          </div>
          <label class="ox-search"><input v-model="q" type="search" maxlength="40" :placeholder="t('jy.d.search')" /></label>
        </div>
        <div class="ox-scroll">
          <table class="data">
            <tbody>
              <tr v-for="p in list" :key="p.id" data-testid="desk-row" :data-tracking="p.tracking">
                <td>
                  <div class="row wrap gap4"><b class="mono">{{ p.tracking }}</b><span class="ox-pill" :class="pillTone(p.status)">{{ parcelStateText(p) }}</span></div>
                  <div class="small">{{ p.mark ? `${p.mark} ${p.customer_name ?? ''}` : t('jy.d.unclaimed') }}<template v-if="p.courier"> · {{ p.courier }}</template></div>
                  <div class="muted small">
                    <template v-if="p.weight_g">{{ kg(p.weight_g) }}</template><template v-if="p.l"> · {{ sides(p) }}</template>
                    <template v-if="p.goods_type"> · {{ goodsText(p.goods_type) }}</template><template v-if="p.shelf"> · {{ t('jy.shelf') }} {{ p.shelf }}</template>
                    <template v-if="p.stored_at"> · {{ day(p.stored_at) }}</template><template v-if="p.days != null"> · {{ t('jy.d.days_in', { n: p.days }) }}</template>
                    <template v-if="p.shipment_no"> · {{ p.shipment_no }}</template>
                  </div>
                  <div v-if="p.problem_note" class="small bad-t">{{ p.problem_note }}</div>
                  <div v-if="p.claim_mark" class="small warn-t" data-testid="desk-claim">{{ t('jy.d.claim_by', { mark: p.claim_mark }) }}</div>
                  <a v-if="p.photo_link" class="small" :href="p.photo_link" target="_blank" rel="noopener noreferrer" data-testid="desk-photo-link">{{ t('jy.photo_link') }} ›</a>
                  <div v-if="p.photos.length" class="thumbs"><a v-for="ph in p.photos" :key="ph.id" :href="parcelPhoto(ph.id, true)" target="_blank" rel="noopener"><img :src="parcelPhoto(ph.id)" alt="" loading="lazy" /></a></div>
                </td>
                <td class="acts-col">
                  <template v-if="!p.member_id && p.status !== 'forecast'">
                    <template v-if="p.claim_mark">
                      <button class="btn small primary" :disabled="busy" data-testid="desk-claim-ok" @click="claimOk(p)">{{ t('jy.d.claim_ok') }}</button>
                      <button class="btn small" :disabled="busy" @click="claimNo(p)">{{ t('jy.d.claim_no') }}</button>
                    </template>
                    <template v-else>
                      <button class="btn small" :disabled="busy" data-testid="desk-give" @click="give(p)">{{ t('jy.d.give') }}</button>
                      <button class="btn small" :disabled="busy" data-testid="desk-read-label" @click="takePhoto(p, 'label')">{{ t('jy.lr.button') }}</button>
                    </template>
                  </template>
                  <template v-if="p.status === 'stored' || p.status === 'problem'">
                    <button class="btn small" data-testid="desk-row-print" @click="printLabel(p)">{{ t('jy.lb.print') }}</button>
                    <button class="btn small" :disabled="busy" @click="takePhoto(p, 'outside')">{{ t('jy.d.photo_out') }}</button>
                    <button v-if="p.status === 'problem'" class="btn small" :disabled="busy" @click="clearProblem(p)">{{ t('jy.d.clear_problem') }}</button>
                    <button v-else class="btn small" :disabled="busy" @click="markProblem(p)">{{ t('jy.d.mark_problem') }}</button>
                  </template>
                </td>
              </tr>
              <tr v-if="!list.length"><td colspan="2" class="ox-empty">{{ t('jy.d.none') }}</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>

    <div v-if="problemFor" class="sheet-mask" @click.self="problemFor = null">
      <div class="sheet center">
        <div class="sheet-head"><b>{{ t('jy.d.mark_problem') }} · {{ problemFor.tracking }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.d.problem') }}</span><select v-model="pb.problem"><option v-for="x in PROBLEMS" :key="x" :value="x">{{ t('jy.pb.' + x) }}</option></select></label>
          <label class="field"><span>{{ t('jy.d.problem_note') }}</span><input v-model="pb.note" maxlength="200" /></label>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="problemFor = null">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn primary" :disabled="busy" @click="saveProblem">{{ t('jy.s.save') }}</button></div>
      </div>
    </div>
    <div v-if="lr" class="sheet-mask" @click.self="lr = null">
      <div class="sheet center" data-testid="label-sheet">
        <div class="sheet-head"><b>{{ t('jy.lr.title') }} · {{ lr.p.tracking }}</b></div>
        <div class="sheet-body">
          <p v-if="lr.r.failed" class="bad-t" data-testid="label-failed">{{ t('jy.lr.f.' + lr.r.failed) }}</p>
          <template v-else-if="lr.r.read">
            <p v-if="lr.r.read.kind !== 'label'" class="warn-t">{{ t('jy.lr.k.' + lr.r.read.kind) }}</p>
            <dl v-else class="lread" data-testid="label-read">
              <template v-for="k in (['name', 'phone', 'mark', 'tracking', 'courier'] as const)" :key="k">
                <template v-if="lr.r.read[k]"><dt>{{ t('jy.lr.r.' + k) }}</dt><dd>{{ lr.r.read[k] }}</dd></template>
              </template>
            </dl>
            <p v-if="otherNo" class="warn-t small">{{ t('jy.lr.other_no', { no: otherNo }) }}</p>
            <p class="muted small">{{ t('jy.lr.check') }}</p>
            <div v-for="m in lr.r.matches" :key="m.member_id" class="lmatch" data-testid="label-match">
              <div class="grow"><b class="mk">{{ m.mark }}</b><template v-if="m.name"> · {{ m.name }}</template><template v-if="m.phone4"> · ****{{ m.phone4 }}</template>
                <div class="small muted">{{ m.why.map(w => t('jy.lr.w.' + w)).join(' · ') }}</div></div>
              <button class="btn small primary" :disabled="busy" data-testid="label-give" @click="giveTo(lr.p, m.mark)">{{ t('jy.lr.give') }}</button>
            </div>
            <p v-if="lr.r.read.kind === 'label' && !lr.r.matches.length" class="muted">{{ t('jy.lr.none') }}</p>
          </template>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="lr = null">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn small" :disabled="busy" @click="readLabel(lr.p)">{{ t('jy.lr.again') }}</button>
          <button class="btn small" :disabled="busy" @click="takePhoto(lr.p, 'label')">{{ t('jy.lr.retake') }}</button></div>
      </div>
    </div>
    <ParcelImportSheet v-if="importing" kind="inbound" :warehouses="warehouses" @close="importing = false" @done="load()" />
  </div>
</template>

<style scoped>
.big-in { font-size: 20px; letter-spacing: .5px; }
.grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0 12px; }
.grid .wide { grid-column: 1 / -1; }
.field .lbl { display: block; font-size: 13px; color: var(--muted); margin-bottom: 4px; }
.lwh { display: flex; align-items: center; gap: 6px; } .lwh i { color: var(--muted); font-style: normal; }
.hints { display: flex; flex-wrap: wrap; gap: 6px; margin: -6px 0 10px; }
.lread { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 0 0 8px; }
.lread dt { color: var(--muted); } .lread dd { margin: 0; word-break: break-all; }
.lmatch { display: flex; align-items: center; gap: 10px; padding: 8px 0; border-top: 1px solid var(--line); }
.lmatch .mk { font-family: ui-monospace, Menlo, monospace; color: var(--red); }
.saved, .acts { margin-top: 10px; }
.pad { padding: 12px 12px 0; }
.mono { font-family: ui-monospace, Menlo, monospace; }
.gap4 { gap: 6px; }
.acts-col { white-space: nowrap; text-align: end; vertical-align: top; }
.acts-col .btn { margin: 2px; }
.thumbs { display: flex; gap: 6px; margin-top: 6px; } .thumbs img { width: 48px; height: 48px; object-fit: cover; border-radius: 6px; border: 1px solid var(--line); }
.bad-t { color: #b42318; } .warn-t { color: #a15c07; }
@media (max-width: 860px) { .grid { grid-template-columns: 1fr; } }
</style>
