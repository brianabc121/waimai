<script setup lang="ts">
// Common amounts both ways (HL26): the left money's usual amounts, and the
// right money's by its size (比索 100…50,000; 越南盾 10 万…5000 万). The
// platform sets the amounts per currency in the back office.
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { amountText, ccyName, dayText, fixed, loadCurrencies, type RateCurrency } from '../../rates'

const props = defineProps<{ base: string; quote: string; v: number; day: string }>()
const curs = ref<Record<string, RateCurrency>>({})
loadCurrencies().then(r => { curs.value = Object.fromEntries(r.currencies.map(c => [c.code, c])) }, () => {})
const fwd = computed(() => (curs.value[props.base]?.out ?? []).map(x => [x, x * props.v]))
const back = computed(() => (curs.value[props.quote]?.in ?? []).map(x => [x, x / props.v]))
const dg = (c: string) => curs.value[c]?.digits ?? 2
</script>

<template>
  <section v-if="fwd.length || back.length" class="xr-card" data-testid="rate-amounts">
    <h3>{{ t('xr.amounts') }} <small>{{ t('xr.amounts_by', { day: dayText(day) }) }}</small></h3>
    <div class="xr-amts">
      <table v-if="fwd.length" class="xr-table">
        <thead><tr><th>{{ ccyName(base) }} {{ base }}</th><th>{{ ccyName(quote) }} {{ quote }}</th></tr></thead>
        <tbody><tr v-for="[x, y] in fwd" :key="x"><td>{{ amountText(x) }}</td><td><b>{{ fixed(y, dg(quote)) }}</b></td></tr></tbody>
      </table>
      <table v-if="back.length" class="xr-table">
        <thead><tr><th>{{ ccyName(quote) }} {{ quote }}</th><th>{{ ccyName(base) }} {{ base }}</th></tr></thead>
        <tbody><tr v-for="[x, y] in back" :key="x"><td>{{ amountText(x) }}</td><td><b>{{ fixed(y, dg(base)) }}</b></td></tr></tbody>
      </table>
    </div>
  </section>
</template>
