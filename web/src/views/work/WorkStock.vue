<script setup lang="ts">
// The workbench's 库存 under 我的 (docs/INVENTORY_DESIGN.md §15): what the
// store has, quantities only, and taking goods in as the delivery note says
// (the same form as the back office's, at the workbench's own address), and
// counting the count sheets that are the person's (§10, blind as set). It
// shows to whoever may do the store's 库存日常 there, once stock is on.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { t, whenText } from '../../i18n'
import { currentRole, session } from '../../session'
import { bookText, stockError, type CountSheet, type StockCount, type StockDoc, type StockOverview } from '../../stock'
import ReceiveForm from '../stock/ReceiveForm.vue'
import CountRun from '../stock/CountRun.vue'

const bid = session.branchId!
const base = `/work/branches/${bid}`
const cur = currentRole()?.currency ?? 'PHP'
const ov = ref<StockOverview | null>(null)
const docs = ref<StockDoc[]>([])
const error = ref('')
const notice = ref('')
const receiving = ref(false)
const q = ref('')
const SHOW = 30

const sheets = ref<CountSheet[]>([])
const running = ref(0)
async function load() {
  try {
    const [o, r, s] = await Promise.all([get<StockOverview>(`${base}/stock`), get<{ docs: StockDoc[] }>(`${base}/stock/receipts`),
      get<{ sheets: CountSheet[] }>(`${base}/stock/count-sheets`)])
    ov.value = o; docs.value = r.docs.slice(0, 5); sheets.value = s.sheets; error.value = ''
  } catch (e) { error.value = stockError(e) }
}
async function startCount(s: CountSheet) {
  notice.value = ''; error.value = ''
  if (s.open) { running.value = s.open.id; return }
  try { running.value = (await post<StockCount>(`${base}/stock/counts`, { sheet_id: s.id })).id } catch (e) { error.value = stockError(e) }
}
async function counted(v: StockCount) {
  running.value = 0
  notice.value = v.status === 'posted' ? t('kc.ct.r.taken', { no: v.no }) : v.status === 'voided' ? t('kc.ct.r.dropped', { no: v.no })
    : t('kc.ct.r.handed', { no: v.no })
  await load()
}
onMounted(load)
// the low and the out first, then by name
const rank = (s?: string) => s === 'negative' || s === 'out' ? 0 : s === 'low' ? 1 : 2
const found = computed(() => {
  const w = q.value.trim().toLowerCase()
  return (ov.value?.items ?? []).filter(x => x.level?.status !== 'made' && (!w || x.name.toLowerCase().includes(w)))
    .sort((a, b) => rank(a.level?.status) - rank(b.level?.status) || a.name.localeCompare(b.name))
})
const shown = computed(() => found.value.slice(0, SHOW))
async function received(d: StockDoc) { receiving.value = false; notice.value = t('kc.rc.posted', { no: d.no }); await load() }
</script>

<template>
  <div v-if="ov?.settings.enabled || error" class="card stack wstock" data-testid="work-stock">
    <div class="row between">
      <b>📦 {{ t('kc.wk.title') }}</b>
      <button v-if="ov" class="btn small primary" data-testid="work-stock-receive" @click="receiving = true; notice = ''">＋ {{ t('kc.wk.receive') }}</button>
    </div>
    <div class="small muted">{{ t('kc.wk.hint') }}</div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-if="notice" class="banner ok small" data-testid="work-stock-notice">{{ notice }}</div>
    <template v-if="ov">
      <b class="small recent">{{ t('kc.wk.count') }}</b>
      <div v-for="s in sheets" :key="s.id" class="row between line" :data-sheet="s.name">
        <span>{{ s.name }} <span class="muted small">{{ t('kc.ct.items_n', { n: s.items }) }}</span></span>
        <span v-if="s.open?.status === 'submitted'" class="muted small">{{ t('kc.ct.status.submitted') }}</span>
        <button v-else class="btn small" :class="{ primary: !s.open }" data-act="count" @click="startCount(s)">
          {{ s.open ? t('kc.ct.continue') : t('kc.ct.start') }}</button>
      </div>
      <div v-if="!sheets.length" class="muted small">{{ t('kc.wk.count_none') }}</div>
      <input v-model="q" class="look" type="search" :placeholder="t('kc.wk.search')" data-testid="work-stock-search" />
      <div v-for="x in shown" :key="x.id" class="row between line" :data-stock="x.name" :data-status="x.level?.status">
        <span>{{ x.name }}</span>
        <span class="pill" :class="x.level?.status ?? 'out'" data-testid="work-stock-qty">{{ bookText(x, x.level?.qty ?? 0) }}</span>
      </div>
      <div v-if="!found.length" class="muted small">{{ ov.items.length ? t('kc.none_match') : t('kc.empty') }}</div>
      <div v-else-if="found.length > SHOW" class="muted small">{{ t('kc.wk.more', { n: found.length - SHOW }) }}</div>
      <template v-if="docs.length">
        <b class="small recent">{{ t('kc.wk.recent') }}</b>
        <div v-for="d in docs" :key="d.id" class="row between small" :data-doc="d.no">
          <span><span class="code">{{ d.no }}</span> {{ d.supplier_name }}</span>
          <span class="muted">{{ whenText(d.created_at) }} · {{ t('kc.rc.lines', { n: d.lines.length }) }}</span>
        </div>
      </template>
    </template>
    <ReceiveForm v-if="receiving && ov" :overview="ov" :base="base" :cur="cur" @close="receiving = false" @done="received" />
    <CountRun v-if="running" :base="base" :id="running" @close="running = 0; load()" @done="counted" />
  </div>
</template>

<style scoped>
.wstock { gap: 8px; }
.wstock input[type=search] { width: 100%; }
.line { border-top: 1px solid var(--line); padding-top: 6px; gap: 8px; }
.pill { font-size: 12.5px; padding: 1px 8px; border-radius: 999px; background: #e8f5ec; color: #1e7b3c; white-space: nowrap; }
.pill.low { background: #fff4e0; color: #9a5b00; }
.pill.out, .pill.negative { background: #fdecea; color: #b3261e; }
.recent { margin-top: 8px; }
.look { margin-top: 8px; }
.code { font-family: ui-monospace, monospace; font-size: 12px; }
</style>
