<script setup lang="ts">
// 出货批次 (docs/PARCEL_DESIGN.md §5.6, effect picture 09): the boxes that
// leave together on a line. A batch is made with its day and carrier; boxes
// of paid (or pay-on-delivery) shipments of that line are scanned in by their
// label; it ships once every box is in; then each step on the way is posted
// to every shipment in it at once.
import { storeDay } from '../../storeDay'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post } from '../../api'
import { t, whenText } from '../../i18n'
import { can } from '../../session'
import type { Order } from '../../types'
import { NODES, kg, lineName, nodeText, parcelBase, type ParcelBatch, type ParcelLine } from '../../parcel'
import ParcelImportSheet from './ParcelImportSheet.vue'

const route = useRoute(), router = useRouter()
const status = ref(''), list = ref<ParcelBatch[]>([]), lines = ref<ParcelLine[]>([]), error = ref(''), notice = ref(''), busy = ref(false)
const picked = ref<ParcelBatch | null>(null)
const waiting = ref<Order[]>([])
async function load() {
  try { list.value = (await get<{ batches: ParcelBatch[] }>(`${parcelBase()}/batches?status=${status.value}`)).batches; error.value = '' }
  catch (e) { error.value = (e as Error).message }
}
async function open(id: number) {
  try {
    picked.value = await get<ParcelBatch>(`${parcelBase()}/batches/${id}`)
    void router.replace({ query: { ...route.query, b: id } })
    await loadWaiting()
  } catch (e) { error.value = (e as Error).message }
}
async function loadWaiting() {
  const b = picked.value
  if (!b || b.status !== 'loading') { waiting.value = []; return }
  const all = (await get<{ orders: Order[] }>(`${parcelBase()}/shipments?view=ready`).catch(() => ({ orders: [] }))).orders
  waiting.value = all.filter(o => o.parcel?.line_id === b.line_id && !o.parcel?.batch_id)
}
onMounted(async () => {
  lines.value = (await get<{ lines: ParcelLine[] }>(`${parcelBase()}/lines`).catch(() => ({ lines: [] }))).lines
  nb.value.line_id = lines.value.find(l => l.active)?.id ?? 0
  await load()
  if (route.query.b) await open(Number(route.query.b))
})
watch(status, load)

async function run<T>(fn: () => Promise<T>, done = ''): Promise<T | undefined> {
  busy.value = true; error.value = ''; notice.value = ''
  try { const r = await fn(); notice.value = done; return r } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
// ---- a new batch ----
const making = ref(false)
// today on this computer's clock, where the warehouse is, not in UTC (review 5b80f72 F08-13)
const today = () => storeDay(new Date().toISOString())
const nb = ref({ line_id: 0, depart_on: today(), carrier: '' })
async function create() {
  const b = await run(() => post<ParcelBatch>(`${parcelBase()}/batches`, { ...nb.value, carrier: nb.value.carrier.trim() }))
  if (b) { making.value = false; await load(); await open(b.id) }
}
// ---- scanning boxes in ----
const code = ref(''), codeIn = ref<HTMLInputElement>()
const mayLoad = computed(() => can('parcel.batch', 'warehouse'))
const mayRun = computed(() => can('parcel.batch'))
// an upstream line's track, from its sheet (第四批)
const importing = ref(false)
async function loadBox() {
  const c = code.value.trim()
  if (!c || !picked.value) return
  const b = await run(() => post<ParcelBatch>(`${parcelBase()}/batches/${picked.value!.id}/load`, { code: c }), t('jy.b.loaded', { code: c }))
  if (b) { picked.value = b; code.value = ''; void loadWaiting(); void load() }
  codeIn.value?.focus()
}
async function unload(orderId: number) {
  const b = await run(() => post<ParcelBatch>(`${parcelBase()}/batches/${picked.value!.id}/unload`, { order_id: orderId }))
  if (b) { picked.value = b; void loadWaiting(); void load() }
}
async function depart() {
  if (!picked.value || !confirm(t('jy.b.depart_ask'))) return
  const b = await run(() => post<ParcelBatch>(`${parcelBase()}/batches/${picked.value!.id}/depart`), t('jy.o.saved'))
  if (b) { picked.value = b; void load() }
}
// ---- a step for the whole batch ----
const step = ref({ node: 'flight', at: '', note: '' })
async function postStep() {
  const at = step.value.at ? new Date(step.value.at).toISOString() : null
  const b = await run(() => post<ParcelBatch>(`${parcelBase()}/batches/${picked.value!.id}/step`, { node: step.value.node, at, note: step.value.note.trim() }), t('jy.o.saved'))
  if (b) { picked.value = b; step.value.note = ''; step.value.at = '' }
}
const allIn = computed(() => !!picked.value && picked.value.boxes > 0 && picked.value.loaded === picked.value.boxes)
</script>

<template>
  <div class="page ox-page" data-testid="parcel-batches">
    <div class="ox-head">
      <div><h1>{{ t('jy.b.title') }}</h1><p class="ox-sub">{{ t('jy.b.sub') }}</p></div>
      <div class="ox-acts"><button v-if="mayRun" class="btn" data-testid="batch-import" @click="importing = true">{{ t('jy.im.steps_button') }}</button>
        <button v-if="mayRun" class="btn primary" data-testid="batch-new" @click="making = true">{{ t('jy.b.new') }}</button></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="batch-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="batch-notice">{{ notice }}</div>
    <div class="ox-tools"><div class="ox-chips">
      <button v-for="s in ['', 'loading', 'departed', 'arrived']" :key="s" :class="{ on: status === s }" @click="status = s">{{ s ? t('jy.b.st.' + s) : t('jy.b.all') }}</button>
    </div></div>
    <div class="ox-split">
      <div class="ox-panel flush ox-scroll">
        <table class="data">
          <tbody>
            <tr v-for="b in list" :key="b.id" class="click" :class="{ on: picked?.id === b.id }" data-testid="batch-row" :data-no="b.no" @click="open(b.id)">
              <td><b>{{ b.no }}</b><div class="muted small">{{ b.line_name }} · {{ b.depart_on }}</div></td>
              <td class="small">{{ t('jy.b.counts', { s: b.shipments, b: b.boxes, l: b.loaded }) }}<template v-if="b.arrived"> · {{ t('jy.b.arrived_n', { n: b.arrived }) }}</template></td>
              <td><span class="ox-pill" :class="b.status === 'loading' ? 'warn' : b.status === 'arrived' ? 'ok' : 'info'">{{ t('jy.b.st.' + b.status) }}</span></td>
            </tr>
            <tr v-if="!list.length"><td colspan="3" class="ox-empty">{{ t('jy.b.none') }}</td></tr>
          </tbody>
        </table>
      </div>

      <aside v-if="picked" class="ox-panel batch" data-testid="batch-panel">
        <div class="row between"><h2>{{ picked.no }} <span class="ox-pill" :class="picked.status === 'loading' ? 'warn' : 'info'">{{ t('jy.b.st.' + picked.status) }}</span></h2>
          <button class="btn link" :aria-label="t('close')" @click="picked = null">×</button></div>
        <div class="muted small">{{ picked.line_name }} · {{ picked.depart_on }}<template v-if="picked.carrier"> · {{ picked.carrier }}</template></div>
        <div class="small">{{ t('jy.b.counts', { s: picked.shipments, b: picked.boxes, l: picked.loaded }) }}</div>

        <template v-if="picked.status === 'loading' && mayLoad">
          <input ref="codeIn" v-model="code" class="big-in" maxlength="40" :placeholder="t('jy.b.scan')" autocomplete="off" data-testid="batch-scan" @keydown.enter.prevent="loadBox" />
          <button v-if="mayRun" class="btn primary block" :disabled="busy || !allIn" :title="allIn ? '' : t('jy.b.not_all')" data-testid="batch-depart" @click="depart">{{ t('jy.b.depart') }}</button>
        </template>

        <div v-for="o in picked.orders ?? []" :key="o.order_id" class="ord" data-testid="batch-order">
          <div class="row between"><b>{{ o.public_no }}</b><span class="small">{{ o.mark }} {{ o.name }} · {{ t(o.how === 'pickup' ? 'jy.how.pickup' : 'jy.how.delivery') }}</span>
            <button v-if="picked.status === 'loading' && mayLoad" class="btn small" :disabled="busy" @click="unload(o.order_id)">{{ t('jy.b.unload') }}</button></div>
          <div class="boxes"><span v-for="x in o.boxes" :key="x.id" class="tag" :class="x.loaded_at ? 'ok' : ''">{{ x.code }} · {{ kg(x.weight_g) }}<template v-if="x.loaded_at"> ✓</template></span></div>
        </div>

        <template v-if="waiting.length">
          <h3>{{ t('jy.b.waiting') }}</h3>
          <div v-for="o in waiting" :key="o.id" class="small">{{ o.public_no }} · {{ o.parcel?.mark }} · {{ t('jy.boxes_n', { n: o.parcel?.boxes.length ?? 0 }) }}
            <span class="muted">{{ o.parcel?.boxes.map(b => b.code).join(' ') }}</span></div>
        </template>

        <section v-if="picked.status !== 'loading' && mayRun" class="sub">
          <h3>{{ t('jy.b.step') }}</h3>
          <div class="row wrap"><select v-model="step.node" data-testid="batch-node"><option v-for="n in NODES" :key="n" :value="n">{{ nodeText(n) }}</option></select>
            <input v-model="step.at" type="datetime-local" :title="t('jy.b.step_at')" />
            <input v-model="step.note" maxlength="200" :placeholder="t('jy.o.step_note')" class="grow" />
            <button class="btn small primary" :disabled="busy" data-testid="batch-step" @click="postStep">{{ t('jy.b.post') }}</button></div>
        </section>
        <ol v-if="picked.events?.length" class="track">
          <li v-for="(e, i) in picked.events" :key="i"><b>{{ nodeText(e.node) }}</b> <span class="muted small">{{ whenText(e.at) }}</span><div v-if="e.note" class="small">{{ e.note }}</div></li>
        </ol>
      </aside>
    </div>

    <div v-if="making" class="sheet-mask" @click.self="making = false">
      <div class="sheet center">
        <div class="sheet-head"><b>{{ t('jy.b.new') }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.line') }}</span>
            <select v-model.number="nb.line_id" data-testid="nb-line"><option v-for="l in lines.filter(x => x.active)" :key="l.id" :value="l.id">{{ lineName(l) }}</option></select></label>
          <label class="field"><span>{{ t('jy.b.depart_on') }}</span><input v-model="nb.depart_on" type="date" /></label>
          <label class="field"><span>{{ t('jy.b.carrier') }}</span><input v-model="nb.carrier" maxlength="100" /></label>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="making = false">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn primary" :disabled="busy || !nb.line_id" data-testid="nb-create" @click="create">{{ t('jy.b.create') }}</button></div>
      </div>
    </div>
    <ParcelImportSheet v-if="importing" kind="steps" @close="importing = false" @done="load()" />
  </div>
</template>

<style scoped>
tr.click { cursor: pointer; } tr.on td { background: var(--pink); }
.batch { display: grid; gap: 8px; align-content: start; }
.batch h2 { margin: 0; font-size: 18px; display: flex; gap: 8px; align-items: center; }
h3 { font-size: 15px; margin: 8px 0 2px; }
.big-in { font-size: 18px; }
.ord { border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.boxes { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 6px; }
.sub { border-top: 1px dashed var(--line); padding-top: 4px; }
.track { margin: 0; padding-inline-start: 18px; display: grid; gap: 4px; }
</style>
