<script setup lang="ts">
// Where you are (HL10): "use where I am" (the marketplace's place, then the
// plaza city, then the network's country), then the countries — those with
// the marketplace first — each with its money; a search box. The choice is
// kept on this phone (HL2 ①) and does not move the marketplace's place.
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { ccyName, countryFlag, loadCurrencies, pickCountry, rates, regionName, type RateCountry } from '../../rates'

const props = defineProps<{ country: string }>()
const emit = defineEmits<{ close: []; picked: [] }>()
const list = ref<RateCountry[]>([])
const failed = ref(false)
loadCurrencies().then(r => { list.value = r.countries }, () => { failed.value = true })
const q = ref('')
const named = computed(() => list.value.map(c => ({ ...c, name: regionName(c.country), money: ccyName(c.local) })))
const shown = computed(() => {
  const s = q.value.trim().toLowerCase()
  const hit = s ? named.value.filter(c => [c.name, c.money, c.country, c.local].some(x => x.toLowerCase().includes(s))) : named.value
  return {
    mall: hit.filter(c => c.mall),
    rest: hit.filter(c => !c.mall).sort((a, b) => a.name.localeCompare(b.name)),
  }
})
function pick(cc: string) { pickCountry(cc); emit('picked') }
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet xr-sheet picker" role="dialog" aria-modal="true" :aria-label="t('xr.country_t')" data-testid="rate-country-sheet">
      <div class="sheet-head"><b>{{ t('xr.country_t') }}</b>
        <button class="xr-ib" :aria-label="t('close')" @click="emit('close')"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
      </div>
      <div class="sheet-body">
        <button class="xr-pick" :class="{ on: !rates.country }" data-testid="rate-country-here" @click="pick('')">
          <span class="fl" aria-hidden="true">📍</span><span class="nm">{{ t('xr.use_here') }}</span></button>
        <input v-model="q" type="search" :placeholder="t('xr.search_country')" data-testid="rate-country-search" />
        <div v-if="failed" class="xr-empty">{{ t('xr.load_failed') }}</div>
        <template v-if="shown.mall.length">
          <div class="xr-subh">{{ t('xr.mall_countries') }}</div>
          <button v-for="c in shown.mall" :key="c.country" class="xr-pick" :class="{ on: c.country === props.country }" :data-testid="'rate-country-' + c.country" @click="pick(c.country)">
            <span class="fl" aria-hidden="true">{{ countryFlag(c.country) }}</span><span class="nm">{{ c.name }}</span><small>{{ c.money }} {{ c.local }}</small></button>
        </template>
        <template v-if="shown.rest.length">
          <div class="xr-subh">{{ t('xr.all_countries') }}</div>
          <button v-for="c in shown.rest" :key="c.country" class="xr-pick" :class="{ on: c.country === props.country }" :data-testid="'rate-country-' + c.country" @click="pick(c.country)">
            <span class="fl" aria-hidden="true">{{ countryFlag(c.country) }}</span><span class="nm">{{ c.name }}</span><small>{{ c.money }} {{ c.local }}</small></button>
        </template>
      </div>
    </div>
  </div>
</template>
