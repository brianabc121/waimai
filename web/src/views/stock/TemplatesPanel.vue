<script setup lang="ts">
// 库存 → 模板 (docs/INVENTORY_FORM_DESIGN.md §13.4, mockup 13): the store's
// templates by kind, who each is for, how many stock items, how their numbers
// are worked out and when it was last used. The count sheets are the counts'
// templates: listed here too, changed under 盘点 as before. One opens in the
// editor; a new one starts from its kind. Above, the documents written
// again and again with no template yet (存成模板？); each row copies to the
// other stores (复制到别的店, §13.7).
import { computed, onMounted, reactive, ref } from 'vue'
import { del, get, post } from '../../api'
import { has, t, whenText } from '../../i18n'
import { can } from '../../session'
import { reasonName, stockError, type CountSheet, type StockOverview, type WasteReason } from '../../stock'
import type { Supplier } from '../../stockBuy'
import type { StockStore, TransferList } from '../../stockTransfer'
import { TPL_KINDS, tplKindName, type StockTemplate, type TemplateCopy, type TemplateHQ, type TemplateSuggestion, type TplHow, type TplKind } from '../../stockTemplates'
import TemplateEditor from './TemplateEditor.vue'

const props = defineProps<{ base: string; cur: string; overview: StockOverview }>()
const emit = defineEmits<{ count: [] }>()

const list = ref<StockTemplate[]>([])
const sheets = ref<CountSheet[]>([])
const suppliers = ref<Supplier[]>([])
const stores = ref<StockStore[]>([])
const reasons = ref<WasteReason[]>([])
const error = ref('')
const notice = ref('')
const loaded = ref(false)
// the head office's templates, to who keeps them (§13.7)
const hqInfo = ref<TemplateHQ | null>(null)
const branchID = Number(props.base.split('/').pop())
async function load() {
  try {
    const [l, s, r, sp] = await Promise.all([
      get<{ templates: StockTemplate[]; hq?: TemplateHQ | null }>(`${props.base}/stock/templates?manage=1`),
      get<{ sheets: CountSheet[] }>(`${props.base}/stock/count-sheets`),
      get<{ reasons: WasteReason[] }>(`${props.base}/stock/waste-reasons`),
      get<{ suppliers: Supplier[] }>(`${props.base}/stock/suppliers`),
    ])
    list.value = l.templates; hqInfo.value = l.hq ?? null; sheets.value = s.sheets; reasons.value = r.reasons.filter(x => !x.archived); suppliers.value = sp.suppliers
    if (props.overview.stores) stores.value = (await get<TransferList>(`${props.base}/stock/transfers`)).stores
    error.value = ''
    // only who keeps templates is asked
    if (can('inventory.manage')) {
      try { suggestions.value = (await get<{ suggestions: TemplateSuggestion[] }>(`${props.base}/stock/template-suggestions`)).suggestions } catch { suggestions.value = [] }
    }
  } catch (e) { error.value = stockError(e) } finally { loaded.value = true }
}
onMounted(load)

// what may be made here: orders by who buys, requests and transfers once there is another store
const kinds = computed<TplKind[]>(() => TPL_KINDS.filter(k => k === 'order' ? can('inventory.purchase')
  : k === 'request' || k === 'transfer' ? !!props.overview.stores : true))
const editable = (x: StockTemplate) => x.edit ?? (x.kind !== 'order' || can('inventory.purchase'))
const copyable = (x: StockTemplate) => !x.hq && editable(x) && can('inventory.manage') && copyStores(x).length > 0
// a head office's the store cannot change: 复制一份
const ownable = (x: StockTemplate) => !!x.hq && !editable(x) && x.here !== false && can('inventory.manage') && (x.kind !== 'order' || can('inventory.purchase'))
const placeName = (list: { id: number; name: string }[] | undefined, id: number) => list?.find(p => p.id === id)?.name ?? ''
const scopeText = (x: StockTemplate) => !x.scope || !hqInfo.value ? '' : x.scope.all ? t('kc.tp.hq.all')
  : [...x.scope.groups.map(g => placeName(hqInfo.value?.groups, g)), ...x.scope.branches.map(b => placeName(hqInfo.value?.stores, b))].filter(Boolean).join('、')
async function ownCopy(x: StockTemplate) {
  notice.value = ''
  try {
    const r = await post<{ copies: TemplateCopy[] }>(`${props.base}/stock/templates/${x.id}/copy`, { branches: [branchID] })
    const c = r.copies[0]
    if (c?.code) { error.value = t('kc.tp.cp.failed', { name: c.name, why: whyText(c.code) }); return }
    error.value = ''; notice.value = t('kc.tp.hq.copied'); await load()
  } catch (e) { error.value = stockError(e) }
}

const FILTERS = ['all', 'order', 'receive', 'move', 'waste', 'count'] as const
type Filter = (typeof FILTERS)[number]
const filter = ref<Filter>('all')
const inFilter = (x: StockTemplate, f: Filter) => f === 'all' || f === x.kind || f === 'move' && (x.kind === 'request' || x.kind === 'transfer')
const countOf = (f: Filter) => f === 'count' ? sheets.value.length : list.value.filter(x => inFilter(x, f)).length + (f === 'all' ? sheets.value.length : 0)
const shown = computed(() => filter.value === 'count' ? [] : list.value.filter(x => inFilter(x, filter.value))
  .sort((a, b) => TPL_KINDS.indexOf(a.kind) - TPL_KINDS.indexOf(b.kind)))
const showSheets = computed(() => filter.value === 'all' || filter.value === 'count')

const forText = (x: StockTemplate) => x.kind === 'order' || x.kind === 'receive' ? x.supplier_name
  : x.kind === 'request' || x.kind === 'transfer' ? x.other_name
  : x.reason_id ? reasonName(reasons.value.find(r => r.id === x.reason_id) ?? { code: '', name: '' }) : t('kc.tp.no_reason')
const hows = (x: StockTemplate) => [...new Set(x.lines.filter(l => !l.off).map(l => l.how))] as TplHow[]
const offN = (x: StockTemplate) => x.lines.filter(l => l.off).length
const usedText = (x: StockTemplate) => x.used_at ? `${whenText(x.used_at)} · ${t('kc.tp.uses', { n: x.uses })}` : t('kc.tp.never')

// ---- the editor ----
const editing = ref<StockTemplate | null>(null)
const creating = ref(false)
const newKind = computed<TplKind | undefined>(() => {
  const f = filter.value
  return f === 'move' ? kinds.value.find(k => k === 'request' || k === 'transfer') : kinds.value.find(k => k === f)
})
function open(x: StockTemplate | null) { notice.value = ''; seed.value = null; editing.value = x; creating.value = !x }
async function saved() { editing.value = null; creating.value = false; seed.value = null; notice.value = t('kc.tp.saved'); await load() }
async function drop(x: StockTemplate) {
  if (!confirm(t('kc.tp.drop_confirm', { name: x.name }))) return
  try { await del(`${props.base}/stock/templates/${x.id}`); notice.value = t('kc.tp.dropped'); await load() } catch (e) { error.value = stockError(e) }
}
defineExpose({ create: () => open(null) })

// ---- 存成模板？ (§13.4): the latest as 照上次 fills it, a write-off's blank ----
const suggestions = ref<TemplateSuggestion[]>([])
const seed = ref<StockTemplate | null>(null)
const whoOf = (x: { kind: TplKind; supplier_name: string; other_name: string; reason_id: number | null }) => forText(x as StockTemplate)
const itemsText = (s: TemplateSuggestion) => {
  const names = s.lines.map(l => props.overview.items.find(i => i.id === l.stock_item_id)?.name ?? '').filter(Boolean)
  return names.slice(0, 4).join('、') + (names.length > 4 ? ' … ' + t('kc.tp.lines', { n: names.length }) : '')
}
function keep(s: TemplateSuggestion) {
  notice.value = ''; editing.value = null
  const who = whoOf(s)
  seed.value = { id: 0, kind: s.kind, name: `${who} · ${tplKindName(s.kind)}`.slice(0, 40), supplier_id: s.supplier_id, supplier_name: s.supplier_name,
    other_branch: s.other_branch, other_name: s.other_name, reason_id: s.reason_id, uses: 0, used_at: null, updated_at: '',
    lines: s.lines.map(l => ({ ...l, unit_name: '' })) } as unknown as StockTemplate
  creating.value = true
}
async function dismiss(s: TemplateSuggestion) {
  try {
    await post(`${props.base}/stock/template-suggestions/dismiss`, { kind: s.kind, target: s.target })
    suggestions.value = suggestions.value.filter(x => x !== s); notice.value = t('kc.tp.sg.dropped')
  } catch (e) { error.value = stockError(e) }
}

// ---- 复制到别的店 (§13.7) ----
// the stores it can go to: not a request's or a transfer's other store itself
const copyStores = (x: StockTemplate) => stores.value.filter(s => s.id !== x.other_branch)
const copying = ref<StockTemplate | null>(null)
const picked = reactive(new Set<number>())
const copyBusy = ref(false)
const copyError = ref('')
function startCopy(x: StockTemplate) { copying.value = x; picked.clear(); copyError.value = ''; notice.value = '' }
function toggle(id: number) { if (picked.has(id)) picked.delete(id); else picked.add(id); copyError.value = '' }
const whyText = (code: string) => has('kc.err.' + code) && code !== 'VALIDATION' ? t('kc.err.' + code) : t('kc.tp.cp.why')
async function doCopy() {
  const x = copying.value
  if (!x) return
  if (!picked.size) { copyError.value = t('kc.tp.cp.pick'); return }
  copyBusy.value = true; copyError.value = ''
  try {
    const r = await post<{ copies: TemplateCopy[] }>(`${props.base}/stock/templates/${x.id}/copy`, { branches: [...picked] })
    notice.value = r.copies.map(c => c.code ? t('kc.tp.cp.failed', { name: c.name, why: whyText(c.code) })
      : c.blank ? t('kc.tp.cp.blank', { name: c.name, n: c.blank }) : t('kc.tp.cp.done', { name: c.name })).join('；')
    copying.value = null
  } catch (e) { copyError.value = stockError(e) } finally { copyBusy.value = false }
}
</script>

<template>
  <div class="tpls" data-testid="tpl-panel">
    <nav class="ox-tabs sub">
      <button v-for="f in FILTERS" :key="f" :class="{ on: filter === f }" :data-filter="f" @click="filter = f">{{ t('kc.tp.f.' + f) }}
        <span class="n muted">{{ countOf(f) }}</span></button>
    </nav>
    <div v-for="s in suggestions.slice(0, 3)" :key="s.kind + s.target" class="ox-panel suggest" data-testid="tpl-suggest" :data-kind="s.kind" :data-target="s.target">
      <div class="grow">
        <b>💡 {{ t('kc.tp.sg.title') }}</b>
        <div>{{ t('kc.tp.sg.line', { kind: tplKindName(s.kind), who: whoOf(s), n: s.docs }) }}</div>
        <div class="small muted">{{ t('kc.tp.sg.items', { items: itemsText(s) }) }}</div>
      </div>
      <button class="btn small" data-testid="tpl-suggest-save" @click="keep(s)">{{ t('kc.tp.sg.save') }}</button>
      <button class="btn small ghost" data-testid="tpl-suggest-no" @click="dismiss(s)">{{ t('kc.tp.sg.no') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="tpl-panel-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="tpl-notice">{{ notice }}</div>
    <p v-if="loaded && !list.length && filter !== 'count'" class="ox-panel empty muted" data-testid="tpl-empty">{{ t('kc.tp.empty') }}</p>
    <div v-if="shown.length || showSheets && sheets.length" class="ox-panel ox-scroll">
      <table class="data">
        <thead><tr><th>{{ t('kc.tp.col.name') }}</th><th>{{ t('kc.tp.kind') }}</th><th>{{ t('kc.tp.col.for') }}</th>
          <th class="right">{{ t('kc.tp.col.n') }}</th><th>{{ t('kc.tp.col.how') }}</th><th>{{ t('kc.tp.col.last') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="x in shown" :key="x.id" class="click" data-testid="tpl-row" :data-name="x.name" :data-kind="x.kind" @click="editable(x) && open(x)">
            <td><b>{{ x.name }}</b> <span v-if="x.hq" class="ox-pill k-hq" data-testid="tpl-hq" :title="scopeText(x)">{{ t('kc.tp.hq.pill') }}</span>
              <span v-if="x.remind" class="pill info small" data-testid="tpl-reminds" :title="t('kc.tp.remind_hint')">⏰ {{ t('kc.tp.remind_on') }}</span>
              <div v-if="x.hq && (scopeText(x) || x.here === false)" class="small muted" data-testid="tpl-scope">{{ scopeText(x) }}<template v-if="x.here === false"> · {{ t('kc.tp.hq.not_here') }}</template></div></td>
            <td :data-label="t('kc.tp.kind')"><span class="ox-pill" :class="'k-' + x.kind">{{ t('kc.tp.ks.' + x.kind) }}</span></td>
            <td :data-label="t('kc.tp.col.for')">{{ forText(x) }}</td>
            <td class="right" :data-label="t('kc.tp.col.n')">{{ x.lines.length - offN(x) }}<small v-if="offN(x)" class="muted" data-testid="tpl-row-off"> ({{ t('kc.tp.off', { n: offN(x) }) }})</small></td>
            <td :data-label="t('kc.tp.col.how')"><span v-for="h in hows(x)" :key="h" class="how" :class="h">{{ t('kc.tp.how.' + h) }}</span></td>
            <td class="small muted" :data-label="t('kc.tp.col.last')">{{ usedText(x) }}</td>
            <td class="right" @click.stop>
              <template v-if="editable(x)">
                <button class="btn small link" data-testid="tpl-edit" @click="open(x)">{{ t('edit') }}</button>
                <button v-if="copyable(x)" class="btn small link" data-testid="tpl-copy" @click="startCopy(x)">{{ t('kc.tp.cp.btn') }}</button>
                <button class="btn small link danger" data-testid="tpl-drop" @click="drop(x)">{{ t('delete') }}</button></template>
              <button v-else-if="ownable(x)" class="btn small link" data-testid="tpl-own" :title="t('kc.tp.hq.own_copy_hint')" @click="ownCopy(x)">{{ t('kc.tp.hq.own_copy') }}</button></td>
          </tr>
          <template v-if="showSheets">
            <tr v-for="s in sheets" :key="'s' + s.id" data-testid="tpl-sheet" :data-name="s.name">
              <td><b>{{ s.name }}</b></td>
              <td :data-label="t('kc.tp.kind')"><span class="ox-pill k-count">{{ t('kc.tp.ks.count') }}</span></td>
              <td>—</td>
              <td class="right" :data-label="t('kc.tp.col.n')">{{ s.items }}</td>
              <td>—</td>
              <td class="small muted" :data-label="t('kc.tp.col.last')">{{ s.last_done ? whenText(s.last_done) : t('kc.tp.never') }}</td>
              <td class="right"><button class="btn small link" data-testid="tpl-sheet-go" @click="emit('count')">{{ t('kc.tp.count_go') }}</button></td>
            </tr>
          </template>
        </tbody>
      </table>
      <p v-if="showSheets" class="small muted note">{{ t('kc.tp.count_note') }}</p>
    </div>
    <TemplateEditor v-if="editing || creating" :base="base" :cur="cur" :overview="overview" :template="editing" :kind="newKind" :seed="seed" :hq-info="hqInfo" :branch="branchID"
      :suppliers="suppliers" :stores="stores" :reasons="reasons" :kinds="kinds" @close="editing = null; creating = false; seed = null" @saved="saved" />
    <div v-if="copying" class="sheet-mask" @click.self="copying = null">
      <form class="sheet center" data-testid="tpl-copy-sheet" @submit.prevent="doCopy">
        <div class="sheet-head"><h2>{{ t('kc.tp.cp.title', { name: copying.name }) }}</h2></div>
        <div class="sheet-body stack">
          <p class="small muted">{{ t('kc.tp.cp.hint') }}</p>
          <label v-for="st in copyStores(copying)" :key="st.id" class="row gap pick" :class="{ muted: !st.enabled }" data-testid="tpl-copy-store" :data-name="st.name">
            <input type="checkbox" :disabled="!st.enabled" :checked="picked.has(st.id)" @change="toggle(st.id)" />
            {{ st.name }} <small v-if="!st.enabled">（{{ t('kc.tp.cp.off') }}）</small></label>
          <div v-if="copyError" class="banner bad" data-testid="tpl-copy-error">{{ copyError }}</div>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="copying = null">{{ t('cancel') }}</button>
          <button class="btn primary grow" data-testid="tpl-copy-go" :disabled="copyBusy">{{ t('kc.tp.cp.go') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.tpls { display: grid; gap: 12px; }
.ox-tabs.sub { margin-bottom: 0; }
.ox-tabs.sub .n { margin-inline-start: 4px; font-size: 12px; }
.empty { padding: 16px; margin: 0; }
tr.click { cursor: pointer; }
.how { display: inline-block; margin: 1px 4px 1px 0; padding: 0 6px; border-radius: 4px; font-size: 12px; background: #e8f0fd; color: #1a56b0; }
.how.fixed { background: #fdf3e1; color: #9a5b00; }
.how.blank { background: #eee; color: #666; }
.k-waste { background: #fdecea; color: #b3261e; }
.k-count { background: #fdf3e1; color: #9a5b00; }
.k-hq { background: #1f2937; color: #f5d27a; font-size: 11px; padding: 1px 6px; }
.note { margin: 8px 12px; }
.suggest { display: flex; gap: 10px; align-items: center; padding: 12px 14px; border-inline-start: 4px solid #e0a100; background: #fffbea; }
.suggest .grow { flex: 1; display: grid; gap: 2px; }
.pick { padding: 6px 0; cursor: pointer; align-items: center; }
.stack { display: grid; gap: 8px; }
</style>
