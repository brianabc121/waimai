<script setup lang="ts">
// An expense claim (docs/STAFF_REQUEST_DESIGN.md §7.2, effect picture 06):
// one or more receipts, each with its amount, day, shop, category and a
// photo taken there and then (stamped with the store, the person and the
// time). The photos go up once the claim is sent; one sent again keeps the
// photos it has.
import { computed, onBeforeUnmount } from 'vue'
import { currencySymbol, money, t } from '../../i18n'
import { receiptCats, type ReceiptDraft } from '../../requests'
import { session } from '../../session'
import { watermark } from '../work/proofPhoto'
import './moneyStrings'

// bare: a purchase's receipts, without the claim's words
const props = defineProps<{ currency: string; today: string; max?: number; bare?: boolean }>()
const list = defineModel<ReceiptDraft[]>({ required: true })
const total = computed(() => list.value.reduce((s, x) => s + (x.amount || 0), 0))
const earliest = computed(() => {
  if (!props.today) return ''
  const d = new Date(props.today + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() - 90)
  return d.toISOString().slice(0, 10)
})
const major = (v: number) => v ? String(v / 100) : ''
const minor = (s: string) => Math.max(0, Math.round(Number(s || 0) * 100))
const val = (e: Event) => (e.target as HTMLInputElement).value
const add = () => list.value.push({ amount: 0, day: props.today, vendor: '', category: 'food', file: null, url: '', photo: false })
function drop(i: number) {
  const x = list.value[i]
  if (x.url) URL.revokeObjectURL(x.url)
  list.value.splice(i, 1)
}
async function shoot(i: number, e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  const x = list.value[i]
  const { photo } = await watermark(f, [`${session.user?.display_name ?? ''}`, new Date().toLocaleString()])
  if (x.url) URL.revokeObjectURL(x.url)
  x.file = photo; x.url = URL.createObjectURL(photo)
}
onBeforeUnmount(() => { for (const x of list.value) if (x.url) URL.revokeObjectURL(x.url) })
</script>

<template>
  <div class="stack ef" data-testid="exp-form">
    <div v-for="(x, i) in list" :key="i" class="ef-r" :data-receipt="i">
      <div class="row between"><b>{{ t('jc.f.receipt_n', { n: i + 1 }) }}</b>
        <button v-if="list.length > 1" type="button" class="btn link small" @click="drop(i)">{{ t('jc.f.remove') }}</button></div>
      <div class="ef-grid">
        <label class="ef-l">{{ t('jc.f.amount') }}<span class="ef-amt"><span>{{ currencySymbol(currency) }}</span>
          <input :value="major(x.amount)" type="number" min="0" step="0.01" inputmode="decimal" data-testid="exp-amount" @input="x.amount = minor(val($event))" /></span></label>
        <label class="ef-l">{{ t('jc.f.day') }}<input v-model="x.day" type="date" :min="earliest" :max="today" data-testid="exp-day" /></label>
        <label class="ef-l">{{ t('jc.f.vendor') }}<input v-model="x.vendor" maxlength="60" :placeholder="t('jc.f.vendor_ph')" data-testid="exp-vendor" /></label>
        <label class="ef-l">{{ t('jc.f.category') }}<select v-model="x.category" data-testid="exp-cat">
          <option v-for="c in receiptCats" :key="c" :value="c">{{ t('jc.cat.' + c) }}</option></select></label>
      </div>
      <div class="row ef-photo">
        <img v-if="x.url" :src="x.url" alt="" class="ef-thumb" />
        <span v-else-if="x.photo" class="small ok">✓ {{ t('jc.f.photo_kept') }}</span>
        <label class="btn small" data-testid="exp-photo">📷 {{ t(x.url || x.photo ? 'jc.f.photo_again' : 'jc.f.photo') }}
          <input type="file" accept="image/*" capture="environment" hidden @change="shoot(i, $event)" /></label>
        <span v-if="!x.url && !x.photo" class="small muted">{{ t('jc.f.photo_need') }}</span>
      </div>
    </div>
    <button v-if="list.length < (max ?? 10)" type="button" class="btn" data-testid="exp-add" @click="add">＋ {{ t('jc.f.add_receipt') }}</button>
    <p class="ef-total" data-testid="exp-total">{{ t('jc.f.total', { n: list.length, sum: money(total, currency) }) }}</p>
    <p v-if="!bare" class="small muted">{{ t('jc.f.claim_hint') }}</p>
  </div>
</template>

<style scoped>
.ef-r { display: grid; gap: 8px; border: 1px solid var(--line); border-radius: 12px; padding: 10px; background: #fff; }
.ef-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.ef-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); min-width: 0; }
.ef-l input, .ef-l select { color: var(--ink); min-width: 0; }
.ef-amt { display: flex; align-items: center; gap: 4px; color: var(--ink); font-weight: 700; }
.ef-amt input { flex: 1; min-width: 0; }
.ef-photo { gap: 8px; align-items: center; flex-wrap: wrap; }
.ef-thumb { width: 56px; height: 56px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); }
.ef-total { font-weight: 700; margin: 0; }
.ok { color: var(--ok); }
</style>
