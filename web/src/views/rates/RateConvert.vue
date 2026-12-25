<script setup lang="ts">
// Converting (HL25): two boxes, each with its currency; the one typed in
// leads and the other follows; ⇄ swaps them. Worked out here in the
// browser at the day's reference rate: nothing is sent, nothing is changed.
import { computed, ref, watch } from 'vue'
import { intlTag, t } from '../../i18n'
import { ccyName, dayText, fixed, loadCurrencies, loadHistory, type RateCurrency } from '../../rates'

const props = defineProps<{ base: string; quote: string; v: number; unit: number; day: string; codes: string[] }>()
const a = ref(props.base), b = ref(props.quote)
const typed = ref(String(100 * (props.unit || 1)))
const side = ref<'a' | 'b'>('a')
watch(() => [props.base, props.quote], () => { a.value = props.base; b.value = props.quote; side.value = 'a'; typed.value = String(100 * (props.unit || 1)) })

const options = computed(() => [...new Set([props.base, props.quote, ...props.codes])])
const digits = ref<Record<string, number>>({})
loadCurrencies().then(r => { digits.value = Object.fromEntries(r.currencies.map((c: RateCurrency) => [c.code, c.digits])) }, () => {})
const dg = (c: string) => digits.value[c] ?? 2

// the rate between the two boxes: the page's pair, or the other way, or asked
const other = ref<{ k: string; v: number; day: string } | null>(null)
const pairKey = computed(() => `${a.value}-${b.value}`)
watch(pairKey, async k => {
  if (a.value === b.value || (a.value === props.base && b.value === props.quote) || (a.value === props.quote && b.value === props.base)) return
  try {
    const h = await loadHistory(a.value, b.value, '1w')
    if (pairKey.value === k && h.row) other.value = { k, v: h.row.v, day: h.row.day }
  } catch { /* the line under the boxes says nothing then */ }
}, { immediate: true })
const rate = computed<{ v: number; day: string } | null>(() => {
  if (a.value === b.value) return { v: 1, day: props.day }
  if (a.value === props.base && b.value === props.quote) return { v: props.v, day: props.day }
  if (a.value === props.quote && b.value === props.base) return { v: 1 / props.v, day: props.day }
  return other.value?.k === pairKey.value ? other.value : null
})

// what was typed, read the way the reader writes numbers (1,000.5 or 1 000,5)
const dec = computed(() => new Intl.NumberFormat(intlTag()).format(1.5).includes(',') ? ',' : '.')
function parse(s: string): number {
  let x = s.replace(/[\s\u00a0\u202f']/g, '')
  if (dec.value === ',') x = x.replace(/\./g, '').replace(',', '.')
  else x = x.replace(/,/g, '')
  const n = Number(x)
  return isFinite(n) && n >= 0 ? n : NaN
}
const textA = computed(() => side.value === 'a' ? typed.value : out(parse(typed.value) / (rate.value?.v ?? NaN), a.value))
const textB = computed(() => side.value === 'b' ? typed.value : out(parse(typed.value) * (rate.value?.v ?? NaN), b.value))
function out(n: number, c: string) { return isFinite(n) ? fixed(n, dg(c)) : '' }
function onInput(s: 'a' | 'b', e: Event) { side.value = s; typed.value = (e.target as HTMLInputElement).value.slice(0, 18) }
function swap() {
  const t0 = a.value
  a.value = b.value; b.value = t0
  side.value = side.value === 'a' ? 'b' : 'a'
}
</script>

<template>
  <section class="xr-card" data-testid="rate-convert">
    <h3>{{ t('xr.convert') }} <small>{{ t('xr.convert_hint') }}</small></h3>
    <div class="xr-conv">
      <label class="xr-in">
        <select v-model="a" :aria-label="t('xr.convert')" data-testid="conv-a-ccy"><option v-for="c in options" :key="c" :value="c">{{ ccyName(c) }} {{ c }}</option></select>
        <input :value="textA" inputmode="decimal" autocomplete="off" data-testid="conv-a" @input="onInput('a', $event)" />
      </label>
      <button class="xr-swp" :aria-label="t('xr.swap')" :title="t('xr.swap')" data-testid="conv-swap" @click="swap">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 9h15l-4-4M20 15H5l4 4" /></svg>
      </button>
      <label class="xr-in">
        <select v-model="b" :aria-label="t('xr.convert')" data-testid="conv-b-ccy"><option v-for="c in options" :key="c" :value="c">{{ ccyName(c) }} {{ c }}</option></select>
        <input :value="textB" inputmode="decimal" autocomplete="off" data-testid="conv-b" @input="onInput('b', $event)" />
      </label>
    </div>
    <p v-if="rate" class="xr-fine">{{ t('xr.convert_by', { day: dayText(rate.day) }) }}</p>
  </section>
</template>
