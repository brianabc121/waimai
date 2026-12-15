<script setup lang="ts">
// What an option template's choices take (docs/INVENTORY_DESIGN.md §6.2):
// a choice adds a stock item per portion (加珍珠 +40 g), or changes a line
// of the recipe by a percentage (少糖: 果糖 −50%). Written once here, it
// holds for every item that uses the template.
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../../retry'
import { get, put } from '../../api'
import { t } from '../../i18n'
import { qtyNum, qtyText, stockError, toMilli, type Channel, type TemplateStockChoice, unitLabel } from '../../stock'

interface Pick { id: number; name: string; unit: string }
interface Row { stock_item_id: number; mode: 'add' | 'adjust'; qty: string; pct: string; only: Channel }
const props = defineProps<{ base: string; templateId: number; canEdit: boolean }>()

const choices = ref<TemplateStockChoice[]>([])
const items = ref<Pick[]>([])
const enabled = ref(false)
const editing = ref(false)
const rows = ref<Record<number, Row[]>>({})
const error = ref('')
const notice = ref('')
function take(r: { choices: TemplateStockChoice[]; items: Pick[]; enabled: boolean }) {
  choices.value = r.choices; items.value = r.items; enabled.value = r.enabled
  rows.value = Object.fromEntries(r.choices.map(c => [c.id, c.lines.map(l => ({ stock_item_id: l.stock_item_id, mode: l.mode, qty: l.qty ? qtyNum(l.qty) : '',
    pct: l.pct ? String(l.pct) : '', only: l.only }))]))
}
// an answer for a template no longer shown is dropped (review 5b80f72 F05b-15)
const loadTurn = latest()
async function load() {
  const mine = loadTurn.next()
  try {
    const r = await get<Parameters<typeof take>[0]>(`${props.base}/option-templates/${props.templateId}/stock`)
    if (!mine()) return
    take(r); error.value = ''
  } catch (e) { if (mine()) error.value = stockError(e) }
}
onMounted(load)
watch(() => props.templateId, () => { editing.value = false; notice.value = ''; void load() })
const unitOf = (id: number) => unitLabel(items.value.find(x => x.id === id)?.unit)
const any = computed(() => choices.value.some(c => c.lines.length))
const text = (c: TemplateStockChoice) => c.lines.map(l => l.mode === 'add' ? `+${qtyText(l.qty, l.unit ?? '')} ${l.name}` : `${l.name} ${l.pct > 0 ? '+' : ''}${l.pct}%`).join('；')

async function save() {
  error.value = ''
  const body = { choices: choices.value.map(c => ({ id: c.id, lines: (rows.value[c.id] ?? []).filter(r => r.stock_item_id && (r.mode === 'add' ? Number(r.qty) > 0 : Number(r.pct) !== 0))
    .map(r => ({ stock_item_id: r.stock_item_id, mode: r.mode, qty: r.mode === 'add' ? toMilli(r.qty) : 0, pct: r.mode === 'adjust' ? Math.round(Number(r.pct)) : 0, only: r.only })) })) }
  try { take(await put(`${props.base}/option-templates/${props.templateId}/stock`, body)); editing.value = false; notice.value = t('kc.ts.saved') }
  catch (e) { error.value = stockError(e) }
}
</script>

<template>
  <div class="tp-use" data-testid="ot-stock">
    <div class="tp-sec"><h3>{{ t('kc.ts.btn') }}</h3><span class="grow"></span>
      <button v-if="canEdit && enabled && !editing" class="btn link" data-testid="ot-stock-edit" @click="editing = true; notice = ''">{{ t('edit') }}</button></div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-if="notice" class="banner ok small" data-testid="ot-stock-notice">{{ notice }}</div>
    <p v-if="!enabled" class="small muted">{{ t('kc.ts.off') }}</p>
    <template v-else-if="!editing">
      <p v-if="!any" class="small muted">{{ t('kc.ts.hint') }}</p>
      <div v-for="c in choices.filter(c => c.lines.length)" :key="c.id" class="small" :data-choice="c.name"><b>{{ c.name }}</b>：{{ text(c) }}</div>
    </template>
    <template v-else>
      <p class="small muted">{{ t('kc.ts.hint') }}</p>
      <div v-for="c in choices" :key="c.id" class="ch" :data-choice="c.name">
        <b>{{ c.name }}</b>
        <div v-for="(r, i) in rows[c.id]" :key="i" class="rrow" data-testid="ot-stock-row">
          <select v-model="r.mode" data-testid="ot-stock-mode"><option value="add">{{ t('kc.ts.add') }}</option><option value="adjust">{{ t('kc.ts.adjust') }}</option></select>
          <select v-model="r.stock_item_id" data-testid="ot-stock-item"><option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <span v-if="r.mode === 'add'" class="q"><input v-model="r.qty" type="number" min="0" step="any" :aria-label="t('kc.us.per')" data-testid="ot-stock-qty" /> {{ unitOf(r.stock_item_id) }}</span>
          <span v-else class="q"><input v-model="r.pct" type="number" min="-100" max="500" step="1" :aria-label="t('kc.ts.adjust')" data-testid="ot-stock-pct" /> %</span>
          <select v-model="r.only"><option v-for="o in (['', 'takeout', 'dine_in'] as const)" :key="o" :value="o">{{ t('kc.us.only.' + o) }}</option></select>
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="rows[c.id].splice(i, 1)">×</button>
        </div>
        <button type="button" class="btn small link" data-testid="ot-stock-add" @click="(rows[c.id] ??= []).push({ stock_item_id: 0, mode: 'add', qty: '', pct: '', only: '' })">＋ {{ t('kc.us.add_row') }}</button>
      </div>
      <div class="row"><button class="btn" @click="editing = false; load()">{{ t('cancel') }}</button>
        <button class="btn primary" data-testid="ot-stock-save" @click="save">{{ t('save') }}</button></div>
    </template>
  </div>
</template>

<style scoped>
.ch { display: grid; gap: 4px; padding: 6px 0; border-top: 1px dashed var(--line); }
.rrow { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.rrow select { flex: 1 1 120px; min-width: 0; }
.q { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
.q input { width: 80px; }
.row { gap: 8px; margin-top: 6px; }
</style>
