<script setup lang="ts">
// 库存 → 损耗 (docs/INVENTORY_DESIGN.md §11, mockup 07): this week against
// last, by reason (退货损耗 of voids made after they were made as one more),
// the write-offs waiting for a manager, the latest write-offs and 退货损耗,
// by stock item and by person, and the merchant's reasons. Amounts only to
// who may see costs.
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, blob, del, get, post, put } from '../../api'
import { money, t, whenText } from '../../i18n'
import { dayText } from '../../requests'
import { qtyText, reasonName, stockError, wasteWhat, type VoidWaste, type Waste, type WasteList, type WasteReason, type WasteReport } from '../../stock'
import '../../deliveryFail'
import '../../riderSwap'

const props = defineProps<{ base: string; cur: string; manage: boolean; limit: number | null }>()
const emit = defineEmits<{ changed: [] }>()

const list = ref<WasteList | null>(null)
const report = ref<WasteReport | null>(null)
const reasons = ref<WasteReason[]>([])
const error = ref('')
const notice = ref('')
async function load() {
  try {
    const [l, r, rs] = await Promise.all([get<WasteList>(`${props.base}/stock/wastes`), get<WasteReport>(`${props.base}/stock/waste-report`),
      get<{ reasons: WasteReason[] }>(`${props.base}/stock/waste-reasons?all=1`)])
    list.value = l; report.value = r; reasons.value = rs.reasons; error.value = ''
    void openAsked()
  } catch (e) { error.value = stockError(e) }
}
// a waste asked for by the link it came from (店铺统计 → 报损单号), opened once
const route = useRoute()
// One older than the list shows (the statistics page lists up to 200 of a
// reason over 90 days, this table the latest 60) is read by itself and shown
// first; one that is no more says so. Before, nothing opened and nothing was
// said (review 21f1e0c F05a+F05b-7).
let asked = 0
const askedFor = ref<Waste | null>(null)
async function openAsked() {
  const id = Number(route.query.doc) || 0
  if (!id || id === asked) return
  asked = id
  let w = rows.value.find(r => r.w?.id === id)?.w
  if (!w) {
    try { w = await get<Waste>(`${props.base}/stock/wastes/${id}`) } catch (e) {
      // only a waste the server does not have is gone; no network, or a server busy, asks again with the next refresh (review d70f746 F05a-9)
      if (e instanceof ApiError && e.status === 404) notice.value = t('kc.ws.asked_gone')
      else { asked = 0; error.value = stockError(e) }
      return
    }
    askedFor.value = w
  }
  if (open.value !== id) await show(w)
  await nextTick()
  document.querySelector(`[data-doc="${w.no}"]`)?.scrollIntoView({ block: 'center' })
}
// a new message from the page above takes this one's place
function quiet() { notice.value = ''; error.value = '' }
defineExpose({ load, quiet })

const amt = (v: number | null | undefined) => v != null ? money(v, props.cur) : '—'
const costs = computed(() => report.value?.total != null)
// this week's day average against last week's
const daily = computed(() => {
  const r = report.value
  if (!r || r.total == null || r.last_total == null) return null
  const now = Math.round(r.total / Math.max(1, r.days)), last = Math.round(r.last_total / 7)
  return { now, last, high: r.last_total > 0 && now > last * 1.2 }
})
const ofBuys = computed(() => {
  const r = report.value
  if (!r || r.total == null || !r.purchases) return ''
  return t('kc.ws.of_buys', { pct: (r.total * 100 / r.purchases).toFixed(1) + '%', amount: amt(r.purchases) })
})
const top = computed(() => Math.max(1, ...(report.value?.reasons ?? []).map(x => Math.abs(x.amount ?? x.n))))
const share = (v: number | null) => report.value?.total ? ((v ?? 0) * 100 / report.value.total).toFixed(1) + '%' : ''

// the write-offs and the 退货损耗, newest first
type Row = { at: string; w?: Waste; v?: VoidWaste }
const rows = computed<Row[]>(() => {
  const l: Row[] = [...(list.value?.wastes ?? []).map(w => ({ at: w.created_at, w })),
    ...(list.value?.voids ?? []).map(v => ({ at: v.at, v }))].sort((a, b) => b.at.localeCompare(a.at)).slice(0, 60)
  // the one asked for by a link, when it is older than these: first, as the list has it now if it has it
  const a = askedFor.value
  if (a && !l.some(r => r.w?.id === a.id)) l.unshift({ at: a.created_at, w: list.value?.wastes.find(x => x.id === a.id) ?? a })
  return l
})
const waiting = computed(() => (list.value?.wastes ?? []).filter(w => w.status === 'waiting'))
const open = ref(0)
const pics = reactive<Record<number, string>>({})
async function show(w: Waste) {
  open.value = open.value === w.id ? 0 : w.id
  for (const id of w.photos) {
    if (!pics[id]) try { pics[id] = await blob(`${props.base}/stock/waste-photos/${id}`) } catch { /* gone */ }
  }
}
async function loadPics(ws: Waste[]) {
  for (const w of ws) for (const id of w.photos.slice(0, 1)) {
    if (!pics[id]) try { pics[id] = await blob(`${props.base}/stock/waste-photos/${id}`) } catch { /* gone */ }
  }
}
// a failed delivery's (送失败带回): why it was closed, whose side, what went back
const failWhy = (o: NonNullable<Waste['order']>) => [o.code === 'other' ? (o.reason || t('sb.cl.code.other')) : t('sb.cl.code.' + o.code),
  o.fault ? t('sb.cl.f.' + o.fault) : ''].filter(Boolean).join(' · ')
const putBack = (w: Waste) => (w.goods ?? []).filter(g => g.back).map(g => `${g.name} × ${g.back}`).join('、')
const pill = (s: string) => s === 'waiting' ? 'warn' : s === 'posted' ? 'ok' : s === 'rejected' ? 'bad' : 'info'
const initial = (name: string) => [...(name || '?')][0]

async function act(w: Waste, what: 'approve' | 'reject' | 'drop' | 'undo', note?: string) {
  if (what === 'undo' && !confirm(t('kc.ws.undo_confirm', { no: w.no }))) return
  error.value = ''; notice.value = ''
  try {
    await post(`${props.base}/stock/wastes/${w.id}/${what}`, what === 'reject' ? { note } : {})
    notice.value = t(what === 'approve' ? 'kc.ws.approved' : what === 'reject' ? 'kc.ws.rejected' : what === 'drop' ? 'kc.ws.dropped' : 'kc.ws.undone',
      { no: w.no })
    rejecting.value = 0; rejectNote.value = ''
    await load()
    emit('changed')
  } catch (e) { error.value = stockError(e) }
}
const rejecting = ref(0)
const rejectNote = ref('')

// ---- the merchant's reasons ----
const newReason = reactive({ name: '', photo: false, wasted: true })
async function saveReason(r: WasteReason) {
  try { await put(`${props.base}/stock/waste-reasons/${r.id}`, { name: r.name.trim(), photo: r.photo, wasted: r.wasted }); notice.value = t('kc.ws.rs.saved'); await load() } catch (e) { error.value = stockError(e) }
}
async function addReason() {
  if (!newReason.name.trim()) return
  try {
    await post(`${props.base}/stock/waste-reasons`, { ...newReason, name: newReason.name.trim() })
    newReason.name = ''; newReason.photo = false; newReason.wasted = true
    notice.value = t('kc.ws.rs.saved'); await load()
  } catch (e) { error.value = stockError(e) }
}
async function archiveReason(r: WasteReason) {
  try { await del(`${props.base}/stock/waste-reasons/${r.id}`); await load() } catch (e) { error.value = stockError(e) }
}
const shown = computed(() => reasons.value.filter(r => !r.archived))
const photoNames = computed(() => shown.value.filter(r => r.photo).map(reasonName).join('、') || '—')
onMounted(async () => { await load(); await loadPics(waiting.value) })
</script>

<template>
  <div class="wpanel" data-testid="waste-panel">
    <div v-if="error" class="banner bad" data-testid="waste-panel-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="waste-notice">{{ notice }}</div>
    <div v-if="report" class="ox-stats" data-testid="waste-stats">
      <div class="ox-stat"><span class="l">{{ t('kc.ws.week', { n: report.days }) }}</span><b class="v" data-testid="waste-week">{{ costs ? amt(report.total) : report.reasons.reduce((s, x) => s + x.n, 0) }}</b>
        <span class="small muted">{{ ofBuys || (costs ? t('kc.ws.no_buys') : '') }}</span></div>
      <div v-if="costs" class="ox-stat"><span class="l">{{ t('kc.ws.last_week') }}</span><b class="v">{{ amt(report.last_total) }}</b>
        <span v-if="daily" class="small muted">{{ t('kc.ws.daily', { last: amt(daily.last), now: amt(daily.now) }) }}<b v-if="daily.high" class="red"> {{ t('kc.ws.high') }}</b></span></div>
      <div class="ox-stat"><span class="l">{{ t('kc.ws.waiting_n') }}</span><b class="v" :class="{ warnv: report.waiting }" data-testid="waste-waiting">{{ report.waiting }}</b>
        <span v-if="report.waiting && costs" class="small muted">{{ t('kc.ws.waiting_amt', { amount: amt(report.waiting_amount) }) }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('kc.ws.voids') }}</span><b class="v">{{ t('kc.ws.voids_n', { n: report.voids }) }}</b>
        <span class="small muted">{{ costs ? amt(report.void_amount) + ' · ' : '' }}{{ t('kc.ws.voids_hint') }}</span></div>
    </div>

    <div class="cols">
      <div class="main">
        <section v-if="report" class="ox-panel" data-testid="waste-reasons-report">
          <div class="ox-panel-h row between"><h2>{{ t('kc.ws.by_reason') }}</h2>
            <span class="small muted">{{ t('kc.ws.week_from', { from: dayText(report.from_day) }) }}</span></div>
          <div v-for="x in report.reasons" :key="x.reason.id + x.reason.code" class="bar" :data-reason="x.reason.code || x.reason.name">
            <span class="nm">{{ reasonName(x.reason) }}</span>
            <span class="track"><i :class="{ grey: !x.reason.wasted, void: x.reason.code === 'void' }"
              :style="{ width: Math.max(2, Math.abs(x.amount ?? x.n) * 100 / top) + '%' }"></i></span>
            <b class="ox-money">{{ costs ? amt(x.amount) : x.n }}</b>
            <span class="small muted pct">{{ costs ? share(x.amount) : '' }}</span>
          </div>
          <div v-if="!report.reasons.length" class="ox-empty">{{ t('kc.ws.none_week') }}</div>
          <div v-else-if="costs" class="row between sum"><span class="muted">{{ t('kc.ws.sum') }}</span><b data-testid="waste-sum">{{ amt(report.total) }}</b></div>
          <p class="small muted">{{ t('kc.ws.grey_note') }}</p>
        </section>

        <section class="ox-panel" data-testid="waste-list">
          <div class="ox-panel-h"><h2>{{ t('kc.ws.tab.list') }}</h2></div>
          <div class="ox-scroll">
            <table class="data">
              <thead><tr><th>{{ t('kc.col.ref') }}</th><th>{{ t('kc.col.time') }}</th><th>{{ t('kc.ws.col.what') }}</th><th>{{ t('kc.ws.col.reason') }}</th>
                <th v-if="costs" class="right">{{ t('kc.ws.col.cost') }}</th><th>{{ t('kc.col.by') }}</th></tr></thead>
              <tbody>
                <template v-for="r in rows" :key="r.w ? 'w' + r.w.id : 'v' + r.v!.void_id">
                  <tr v-if="r.w" class="click" :class="{ waiting: r.w.status === 'waiting' }" :data-doc="r.w.no" :data-status="r.w.status" @click="show(r.w)">
                    <td><span class="ox-code">{{ r.w.no }}</span></td>
                    <td :data-label="t('kc.col.time')" class="nowrap">{{ whenText(r.w.created_at) }}</td>
                    <td :data-label="t('kc.ws.col.what')">{{ wasteWhat(r.w) }}</td>
                    <td :data-label="t('kc.ws.col.reason')"><span :class="{ 'ox-pill warn': r.w.order || r.w.swap }">{{ reasonName(r.w.reason) }}</span><span v-if="r.w.photos.length"> 📷</span>
                      <router-link v-if="r.w.order" class="ordlink small" :to="`/merchant/orders?order=${r.w.order.id}`" data-testid="waste-order"
                        @click.stop>{{ t('kc.ws.fail_order', { no: r.w.order.no }) }} ↗</router-link>
                      <router-link v-if="r.w.swap" class="ordlink small" :to="`/merchant/orders?order=${r.w.swap.order_id}`" data-testid="waste-order"
                        @click.stop>{{ t('kc.ws.fail_order', { no: r.w.swap.no }) }} ↗</router-link></td>
                    <td v-if="costs" class="right ox-money" :data-label="t('kc.ws.col.cost')">{{ amt(r.w.total) }}</td>
                    <td :data-label="t('kc.col.by')"><span v-if="r.w.status !== 'posted'" class="ox-pill" :class="pill(r.w.status)">{{ t('kc.ws.st.' + r.w.status) }}</span>
                      <span v-else class="who" :title="r.w.by">{{ initial(r.w.by) }}</span></td>
                  </tr>
                  <tr v-if="r.w && open === r.w.id" class="lines"><td :colspan="costs ? 6 : 5">
                    <div v-for="(l, i) in r.w.lines" :key="i" class="row between small"><span>{{ l.name }}</span>
                      <span>{{ qtyText(l.unit_qty, l.unit_name) }}<span v-if="l.unit_name !== l.unit" class="muted"> = {{ qtyText(l.qty, l.unit) }}</span></span>
                      <span class="ox-money">{{ l.amount != null ? amt(l.amount) : '' }}</span></div>
                    <div v-if="r.w.photos.length" class="pics"><img v-for="id in r.w.photos" :key="id" :src="pics[id]" alt="" /></div>
                    <div v-if="r.w.note" class="small">“{{ r.w.note }}”</div>
                    <div v-if="r.w.order" class="small" data-testid="waste-fail">{{ failWhy(r.w.order) }}<span v-if="r.w.order.rider" class="muted"> · {{ t('kc.ws.fail_rider', { name: r.w.order.rider }) }}</span>
                      <span v-if="putBack(r.w)" class="muted"> · {{ t('kc.ws.fail_put', { s: putBack(r.w) }) }}</span></div>
                    <div v-if="r.w.swap" class="small" data-testid="waste-swap">{{ t('jj.w.line', { name: r.w.swap.rider }) }} · {{ t('jj.w.old.' + (r.w.swap.old || 'bring')) }}</div>
                    <div class="small muted">{{ r.w.by }}<span v-if="r.w.posted_by && r.w.posted_by !== r.w.by"> · {{ t('kc.ws.decided', { name: r.w.posted_by }) }}</span>
                      <span v-if="r.w.status === 'rejected'"> · {{ t('kc.ws.back_by', { name: r.w.voided_by, note: r.w.reject_note }) }}</span></div>
                    <div class="row acts">
                      <template v-if="r.w.undo_until"><span class="small muted">{{ t('kc.ws.undo_until', { when: whenText(r.w.undo_until) }) }}</span>
                        <button class="btn small danger" data-act="undo" @click.stop="act(r.w, 'undo')">{{ t('kc.ws.undo') }}</button></template>
                      <button v-if="r.w.status === 'waiting' && (manage || r.w.mine)" class="btn small" data-act="drop" @click.stop="act(r.w, 'drop')">{{ t('kc.ws.drop') }}</button>
                    </div>
                  </td></tr>
                  <tr v-if="r.v" class="void" :data-void="r.v.void_id">
                    <td><span class="vno">{{ t('kc.ws.order', { no: r.v.order_no }) }}</span></td>
                    <td :data-label="t('kc.col.time')" class="nowrap">{{ whenText(r.v.at) }}</td>
                    <td :data-label="t('kc.ws.col.what')">{{ r.v.name }} × {{ r.v.qty }}</td>
                    <td :data-label="t('kc.ws.col.reason')">{{ t('kc.ws.r.void') }}</td>
                    <td v-if="costs" class="right ox-money" :data-label="t('kc.ws.col.cost')">{{ amt(r.v.amount) }}</td>
                    <td :data-label="t('kc.col.by')" class="small muted">{{ r.v.by }}</td>
                  </tr>
                </template>
                <tr v-if="!rows.length"><td :colspan="costs ? 6 : 5" class="ox-empty">{{ t('kc.ws.none') }}</td></tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <div class="side">
        <section v-for="w in manage ? waiting : []" :key="w.id" class="ox-panel waitcard" :data-wait="w.no">
          <div class="row between"><b>⚠ {{ t('kc.ws.wait_you', { no: w.no }) }}</b>
            <span v-if="limit" class="ox-pill warn">{{ t('kc.ws.over', { amount: amt(limit) }) }}</span></div>
          <div class="row wrow">
            <img v-if="w.photos.length && pics[w.photos[0]]" :src="pics[w.photos[0]]" alt="" class="wph" />
            <div class="grow"><b>{{ wasteWhat(w) }} · {{ reasonName(w.reason) }}<span v-if="w.total != null"> · {{ amt(w.total) }}</span></b>
              <div class="small muted">{{ w.by }} · {{ whenText(w.created_at) }}</div>
              <div v-if="w.note" class="small">“{{ w.note }}”</div></div>
          </div>
          <p class="small muted">{{ t('kc.ws.wait_note') }}</p>
          <div v-if="rejecting === w.id" class="row rj">
            <input v-model="rejectNote" class="grow" maxlength="200" :placeholder="t('kc.ws.reject_why')" data-testid="waste-reject-note" />
            <button class="btn small" :disabled="!rejectNote.trim()" data-act="reject-send" @click="act(w, 'reject', rejectNote)">{{ t('kc.ws.reject') }}</button>
          </div>
          <div v-else class="row acts end">
            <button class="btn small" data-act="reject" @click="rejecting = w.id; rejectNote = ''">{{ t('kc.ws.reject') }}</button>
            <button class="btn small primary" data-act="approve" @click="act(w, 'approve')">{{ t('kc.ws.approve') }}</button>
          </div>
        </section>

        <section v-if="report?.items.length" class="ox-panel" data-testid="waste-items">
          <div class="ox-panel-h"><h2>{{ t('kc.ws.by_item') }}</h2></div>
          <div v-for="x in report.items" :key="x.stock_item_id" class="row between irow" :data-stock="x.name">
            <span>{{ x.name }}</span><span class="muted">{{ qtyText(x.qty, x.unit) }}</span><b v-if="costs" class="ox-money">{{ amt(x.amount) }}</b></div>
        </section>

        <section v-if="report?.people.length" class="ox-panel" data-testid="waste-people">
          <div class="ox-panel-h"><h2>{{ t('kc.ws.by_person') }}</h2></div>
          <div v-for="x in report.people" :key="x.name" class="row between irow">
            <span><span class="who">{{ initial(x.name) }}</span> {{ x.name }}</span><span class="muted">{{ t('kc.ws.n_docs', { n: x.n }) }}</span>
            <b v-if="costs" class="ox-money">{{ amt(x.amount) }}</b></div>
        </section>

        <section class="ox-panel" data-testid="waste-reason-set">
          <div class="ox-panel-h row between"><h2>{{ t('kc.ws.tab.reasons') }}</h2></div>
          <template v-if="!manage">
            <div class="row between small irow"><span class="muted">{{ t('kc.ws.rs.must_photo') }}</span><span>{{ photoNames }}</span></div>
            <div class="row between small irow"><span class="muted">{{ t('kc.set.waste_approve') }}</span><span>{{ limit ? amt(limit) : '—' }}</span></div>
          </template>
          <template v-else>
            <div v-for="r in shown" :key="r.id" class="rsrow" :data-reason="r.code || r.name">
              <input v-model="r.name" maxlength="20" :placeholder="r.code ? t('kc.ws.r.' + r.code) : ''" :aria-label="t('kc.it.name')" @change="saveReason(r)" />
              <label class="check small"><input v-model="r.photo" type="checkbox" @change="saveReason(r)" />{{ t('kc.ws.rs.must_photo') }}</label>
              <label class="check small"><input v-model="r.wasted" type="checkbox" @change="saveReason(r)" />{{ t('kc.ws.rs.wasted') }}</label>
              <button class="btn small link danger" :aria-label="t('kc.it.archive')" @click="archiveReason(r)">×</button>
            </div>
            <form class="rsrow" @submit.prevent="addReason">
              <input v-model="newReason.name" maxlength="20" :placeholder="t('kc.ws.rs.name_ph')" data-testid="waste-reason-new" />
              <label class="check small"><input v-model="newReason.photo" type="checkbox" />{{ t('kc.ws.rs.must_photo') }}</label>
              <label class="check small"><input v-model="newReason.wasted" type="checkbox" />{{ t('kc.ws.rs.wasted') }}</label>
              <button class="btn small">{{ t('kc.ws.rs.add') }}</button>
            </form>
          </template>
          <p class="small muted">{{ t('kc.ws.rs.hint') }}</p>
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wpanel { display: grid; gap: 14px; }
.cols { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr); gap: 14px; align-items: start; }
.main, .side { display: grid; gap: 14px; }
@media (max-width: 1000px) { .cols { grid-template-columns: 1fr; } }
.ox-stat .red { color: var(--brand); }
.warnv { color: var(--warn); }
.bar { display: grid; grid-template-columns: 96px minmax(0, 1fr) 96px 48px; gap: 10px; align-items: center; padding: 5px 0; }
.track { height: 10px; background: #f3e9dc; border-radius: 999px; overflow: hidden; }
.track i { display: block; height: 100%; background: #c0392b; border-radius: 999px; }
.track i.grey { background: #b9a990; }
.track i.void { background: #7c3aed; }
.bar .ox-money { text-align: right; }
.pct { text-align: right; }
.sum { border-top: 1px dashed var(--line); padding-top: 8px; margin-top: 4px; }
tr.click { cursor: pointer; }
tr.waiting td { background: #fff8ea; }
tr.lines td { background: #fdf8f1; display: grid; gap: 6px; }
tr.void .vno { color: #7c3aed; }
.pics { display: flex; gap: 6px; }
.pics img { width: 88px; height: 88px; object-fit: cover; border-radius: 8px; }
.acts { gap: 8px; align-items: center; }
.acts.end { justify-content: flex-end; }
.who { display: inline-grid; place-items: center; width: 22px; height: 22px; border-radius: 50%; background: #c2410c; color: #fff; font-size: 12px; }
.waitcard { border: 1px solid #f0c36d; background: #fffaf0; display: grid; gap: 8px; }
.wrow { gap: 10px; align-items: flex-start; }
.wph { width: 64px; height: 64px; object-fit: cover; border-radius: 8px; }
.rj { gap: 6px; }
.irow { gap: 8px; border-top: 1px solid var(--line); padding: 7px 0; }
.irow > span:first-child { flex: 1; }
.rsrow { display: grid; grid-template-columns: minmax(0, 1fr) auto auto auto; gap: 8px; align-items: center; padding: 4px 0; }
.rsrow input:not([type]) , .rsrow input[maxlength] { min-width: 0; }
.ordlink { margin-inline-start: 6px; color: var(--blue, #2b5c8a); white-space: nowrap; }
</style>
