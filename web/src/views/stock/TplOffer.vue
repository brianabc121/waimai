<script setup lang="ts">
// 存成模板？ (docs/INVENTORY_FORM_DESIGN.md §13.4, mockup 14 right): once a
// document is sent with no template, who keeps templates is asked whether to
// keep it as one: its name (the supplier, the store, the reason), its
// quantities as this time, blank, or up to the usual level (those with none
// as this time). It sits at the top of the stock page, under what was sent,
// covering nothing; 不用 is kept on this computer for that kind and who it
// is for.
import { computed, onUnmounted, ref, watch } from 'vue'
import { post } from '../../api'
import { t } from '../../i18n'
import { stockError, toMilli } from '../../stock'
import { hasPar, offerNoKey, tplOffer } from '../../stockTemplates'

const name = ref('')
const qty = ref<'same' | 'blank' | 'par'>('same')
const busy = ref(false)
const error = ref('')
const done = ref('')
const o = computed(() => tplOffer.value)
const anyPar = computed(() => !!o.value && o.value.kind !== 'waste' && o.value.lines.some(l => hasPar(o.value!.items.find(x => x.id === l.stock_item_id))))
// 补到标准量 is the first choice only where it shows: none of the lines has
// a standard (and not a transfer) starts at 和这次一样 (review 5b80f72 F05b-19)
watch(o, x => {
  if (!x) return
  name.value = x.name.slice(0, 40)
  qty.value = x.kind === 'waste' ? 'blank' : x.kind === 'receive' ? 'same' : x.kind === 'transfer' || anyPar.value ? 'par' : 'same'
  error.value = ''; done.value = ''
}, { immediate: true })
function close() { tplOffer.value = null }
// not asked again on another page later
onUnmounted(close)
function no() {
  if (o.value) try { localStorage.setItem(offerNoKey(o.value), '1') } catch { /* asked again */ }
  close()
}
async function save() {
  const x = o.value
  if (!x || busy.value) return
  if (!name.value.trim()) { error.value = t('kc.tp.need'); return }
  busy.value = true; error.value = ''
  const seen = new Set<number>()
  const lines = x.lines.filter(l => l.stock_item_id && !seen.has(l.stock_item_id) && seen.add(l.stock_item_id)).map(l => {
    const it = x.items.find(i => i.id === l.stock_item_id)
    const n = toMilli(l.qty)
    const how = qty.value === 'par' && (hasPar(it) || x.kind === 'transfer') ? 'par' : qty.value === 'blank' || !(n > 0) ? 'blank' : 'fixed'
    return { stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, how, unit_qty: how === 'fixed' ? n : null }
  })
  try {
    await post(`${x.base}/stock/templates`, { kind: x.kind, name: name.value.trim(), supplier_id: x.supplier_id ?? null, supplier_name: x.supplier_name ?? '',
      other_branch: x.other_branch ?? null, reason_id: x.reason_id ?? null, lines })
    done.value = t('kc.tp.offer_done')
    setTimeout(() => { if (tplOffer.value === x) close() }, 2500)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div v-if="o" class="tploffer" data-testid="tpl-offer" :data-kind="o.kind">
    <template v-if="!done">
      <b>{{ t('kc.tp.offer') }}</b>
      <label class="field"><span>{{ t('kc.tp.name') }}</span><input v-model="name" maxlength="40" data-testid="tpl-offer-name" /></label>
      <div class="field"><span>{{ t('kc.tp.offer_qty') }}</span>
        <div class="seg">
          <button type="button" :class="{ on: qty === 'same' }" data-testid="tpl-offer-same" @click="qty = 'same'">{{ t('kc.tp.offer_same') }}</button>
          <button type="button" :class="{ on: qty === 'blank' }" data-testid="tpl-offer-blank" @click="qty = 'blank'">{{ t('kc.tp.offer_blank') }}</button>
          <button v-if="anyPar || o.kind === 'transfer'" type="button" :class="{ on: qty === 'par' }" data-testid="tpl-offer-par" @click="qty = 'par'">{{ t('kc.tp.offer_par') }}</button>
        </div>
        <small v-if="qty === 'par'" class="muted">{{ t('kc.tp.offer_par_hint') }}</small>
      </div>
      <div v-if="error" class="banner bad small" data-testid="tpl-offer-error">{{ error }}</div>
      <div class="row acts">
        <button type="button" class="btn small" data-testid="tpl-offer-no" @click="no">{{ t('kc.tp.offer_no') }}</button>
        <button type="button" class="btn small primary" :disabled="busy" data-testid="tpl-offer-save" @click="save">{{ t('kc.tp.offer_save') }}</button>
      </div>
    </template>
    <span v-else class="ok" data-testid="tpl-offer-done">✓ {{ done }}</span>
  </div>
</template>

<style scoped>
.tploffer { background: #fffaf0; border: 1px solid #f0d9a8; border-radius: 12px; padding: 12px 14px; display: grid; gap: 8px; margin-bottom: 14px;
  grid-template-columns: minmax(0, 1fr); max-width: 720px; }
.tploffer .field { display: grid; gap: 4px; margin: 0; }
.seg { display: flex; gap: 4px; flex-wrap: wrap; }
.seg button { border: 1px solid var(--line); background: #fff; color: inherit; border-radius: 8px; padding: 4px 10px; font: inherit; font-size: 13px; cursor: pointer; }
.seg button.on { border-color: var(--brand, #b3261e); color: var(--brand, #b3261e); font-weight: 600; }
.acts { justify-content: flex-end; gap: 6px; }
.ok { color: #1a7f37; }
@media print { .tploffer { display: none; } }
</style>
