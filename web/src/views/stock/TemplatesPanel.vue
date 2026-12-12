<script setup lang="ts">
// 库存 → 模板 (docs/INVENTORY_FORM_DESIGN.md §13.4, mockup 13): the store's
// templates by kind, who each is for, how many stock items, how their numbers
// are worked out and when it was last used. The count sheets are the counts'
// templates: listed here too, changed under 盘点 as before. One opens in the
// editor; a new one starts from its kind.
import { computed, onMounted, ref } from 'vue'
import { del, get } from '../../api'
import { t, whenText } from '../../i18n'
import { can } from '../../session'
import { reasonName, stockError, type CountSheet, type StockOverview, type WasteReason } from '../../stock'
import type { Supplier } from '../../stockBuy'
import type { StockStore, TransferList } from '../../stockTransfer'
import { TPL_KINDS, type StockTemplate, type TplHow, type TplKind } from '../../stockTemplates'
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
async function load() {
  try {
    const [l, s, r, sp] = await Promise.all([
      get<{ templates: StockTemplate[] }>(`${props.base}/stock/templates`),
      get<{ sheets: CountSheet[] }>(`${props.base}/stock/count-sheets`),
      get<{ reasons: WasteReason[] }>(`${props.base}/stock/waste-reasons`),
      get<{ suppliers: Supplier[] }>(`${props.base}/stock/suppliers`),
    ])
    list.value = l.templates; sheets.value = s.sheets; reasons.value = r.reasons.filter(x => !x.archived); suppliers.value = sp.suppliers
    if (props.overview.stores) stores.value = (await get<TransferList>(`${props.base}/stock/transfers`)).stores
    error.value = ''
  } catch (e) { error.value = stockError(e) } finally { loaded.value = true }
}
onMounted(load)

// what may be made here: orders by who buys, requests and transfers once there is another store
const kinds = computed<TplKind[]>(() => TPL_KINDS.filter(k => k === 'order' ? can('inventory.purchase')
  : k === 'request' || k === 'transfer' ? !!props.overview.stores : true))
const editable = (x: StockTemplate) => x.kind !== 'order' || can('inventory.purchase')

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
function open(x: StockTemplate | null) { notice.value = ''; editing.value = x; creating.value = !x }
async function saved() { editing.value = null; creating.value = false; notice.value = t('kc.tp.saved'); await load() }
async function drop(x: StockTemplate) {
  if (!confirm(t('kc.tp.drop_confirm', { name: x.name }))) return
  try { await del(`${props.base}/stock/templates/${x.id}`); notice.value = t('kc.tp.dropped'); await load() } catch (e) { error.value = stockError(e) }
}
defineExpose({ create: () => open(null) })
</script>

<template>
  <div class="tpls" data-testid="tpl-panel">
    <nav class="ox-tabs sub">
      <button v-for="f in FILTERS" :key="f" :class="{ on: filter === f }" :data-filter="f" @click="filter = f">{{ t('kc.tp.f.' + f) }}
        <span class="n muted">{{ countOf(f) }}</span></button>
    </nav>
    <div v-if="error" class="banner bad" data-testid="tpl-panel-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="tpl-notice">{{ notice }}</div>
    <p v-if="loaded && !list.length && filter !== 'count'" class="ox-panel empty muted" data-testid="tpl-empty">{{ t('kc.tp.empty') }}</p>
    <div v-if="shown.length || showSheets && sheets.length" class="ox-panel ox-scroll">
      <table class="data">
        <thead><tr><th>{{ t('kc.tp.col.name') }}</th><th>{{ t('kc.tp.kind') }}</th><th>{{ t('kc.tp.col.for') }}</th>
          <th class="right">{{ t('kc.tp.col.n') }}</th><th>{{ t('kc.tp.col.how') }}</th><th>{{ t('kc.tp.col.last') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="x in shown" :key="x.id" class="click" data-testid="tpl-row" :data-name="x.name" :data-kind="x.kind" @click="editable(x) && open(x)">
            <td><b>{{ x.name }}</b> <span v-if="x.remind" class="pill info small" data-testid="tpl-reminds" :title="t('kc.tp.remind_hint')">⏰ {{ t('kc.tp.remind_on') }}</span></td>
            <td :data-label="t('kc.tp.kind')"><span class="ox-pill" :class="'k-' + x.kind">{{ t('kc.tp.ks.' + x.kind) }}</span></td>
            <td :data-label="t('kc.tp.col.for')">{{ forText(x) }}</td>
            <td class="right" :data-label="t('kc.tp.col.n')">{{ x.lines.length - offN(x) }}<small v-if="offN(x)" class="muted" data-testid="tpl-row-off"> ({{ t('kc.tp.off', { n: offN(x) }) }})</small></td>
            <td :data-label="t('kc.tp.col.how')"><span v-for="h in hows(x)" :key="h" class="how" :class="h">{{ t('kc.tp.how.' + h) }}</span></td>
            <td class="small muted" :data-label="t('kc.tp.col.last')">{{ usedText(x) }}</td>
            <td class="right" @click.stop>
              <template v-if="editable(x)">
                <button class="btn small link" data-testid="tpl-edit" @click="open(x)">{{ t('edit') }}</button>
                <button class="btn small link danger" data-testid="tpl-drop" @click="drop(x)">{{ t('delete') }}</button></template></td>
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
    <TemplateEditor v-if="editing || creating" :base="base" :cur="cur" :overview="overview" :template="editing" :kind="newKind"
      :suppliers="suppliers" :stores="stores" :reasons="reasons" :kinds="kinds" @close="editing = null; creating = false" @saved="saved" />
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
.note { margin: 8px 12px; }
</style>
