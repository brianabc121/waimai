<script setup lang="ts">
// 等级券 (docs/USER_LEVEL_DESIGN.md §8.2, DJ35), a card of the first tab: by
// country, what going up to a level gives once and what each month at a
// level gives. They are platform coupons, so a country is one with stores,
// and its money is its stores'. Saved with the rules ("先试算" shows what
// they would come to).
import { computed, ref, watch } from 'vue'
import { countryName, couponTitle } from '../../../coupons'
import { t, toMajor, toMinor } from '../../../i18n'
import { count } from '../util'
import { LV_COUPON_REF, blankCoupons, lv, type LvCoupon } from './levels'

const r = computed(() => lv.r!), page = computed(() => lv.page!)
// the countries with stores, and those set before whose stores are gone
const countries = computed(() => {
  const list = page.value.countries.map(c => ({ code: c.country_code, name: countryName(c.country_code, c.country), currency: c.currency, gone: false }))
  for (const cc of Object.keys(r.value.coupons).sort()) {
    if (!list.some(c => c.code === cc)) list.push({ code: cc, name: countryName(cc, cc), currency: '', gone: true })
  }
  return list
})
const cc = ref('')
watch(countries, list => {
  if (!list.some(c => c.code === cc.value)) cc.value = (list.find(c => r.value.coupons[c.code]) ?? list[0])?.code ?? ''
}, { immediate: true })
const country = computed(() => countries.value.find(c => c.code === cc.value))
const set = computed(() => (cc.value ? r.value.coupons[cc.value] : undefined))
const state = (code: string, gone: boolean) => {
  const c = r.value.coupons[code]
  return gone ? 'gone' : !c ? 'unset' : c.on ? 'on' : 'off'
}

function start() { r.value.coupons[cc.value] = blankCoupons(r.value.levels.length) }
function drop() { delete r.value.coupons[cc.value] }
const ref0 = computed(() => LV_COUPON_REF[country.value?.currency ?? ''])
function fillRef() {
  const c = set.value, v = ref0.value
  if (!c || !v) return
  const put = (list: LvCoupon[], rows: number[][]) => {
    for (const x of list) { x.value = 0; x.min = 0 }
    for (const [n, off, over] of rows) if (list[n - 1]) { list[n - 1].value = toMinor(off); list[n - 1].min = toMinor(over) }
  }
  put(c.up, v.up); put(c.month, v.month)
}
// a box shows the amount in the currency's own unit; emptied, it is 0
const shown = (v: number) => (v ? String(toMajor(v)) : '')
const typed = (x: LvCoupon, k: 'value' | 'min', e: Event) => { x[k] = Math.max(0, toMinor((e.target as HTMLInputElement).value)) }
const bad = (x: LvCoupon) => (x.min > 0 && x.value <= 0) || (x.min > 0 && x.min < x.value)
const last = computed(() => page.value.last_coupons)
</script>

<template>
  <div class="card" data-testid="lv-coupons">
    <h3>{{ t('ad.lv.coupons') }} <small class="muted">{{ t('ad.lv.cp_hint') }}</small></h3>
    <p class="small muted intro">{{ t('ad.lv.cp_intro') }}</p>
    <p v-if="!countries.length" class="note small" data-testid="lv-cp-none">{{ t('ad.lv.cp_none') }}</p>
    <template v-else>
      <div class="bar cps">
        <button v-for="c in countries" :key="c.code" type="button" class="cpc" :class="[{ on: c.code === cc }, state(c.code, c.gone)]"
          :data-testid="'lv-cp-country-' + c.code" :data-state="state(c.code, c.gone)" @click="cc = c.code">
          <b>{{ c.name }}</b><em>{{ t('ad.lv.cp_st_' + state(c.code, c.gone)) }}</em></button>
        <span class="grow"></span>
        <span class="small muted" data-testid="lv-cp-last" :data-n="last?.coupons ?? 0">{{ last ? t('ad.lv.cp_last', { month: last.day.slice(0, 7), n: count(last.coupons) }) : t('ad.lv.cp_never') }}</span>
      </div>
      <template v-if="country">
        <div v-if="!set" class="bar">
          <span class="small muted" data-testid="lv-cp-unset">{{ t('ad.lv.cp_unset', { country: country.name }) }}</span>
          <button v-if="!country.gone" type="button" class="btn small primary" data-testid="lv-cp-start" @click="start">{{ t('ad.lv.cp_set', { country: country.name }) }}</button>
        </div>
        <template v-else>
          <div class="bar">
            <label class="chk"><input v-model="set.on" type="checkbox" data-testid="lv-cp-on" /> <b>{{ t('ad.lv.cp_on') }}</b></label>
            <label class="inline">{{ t('ad.lv.cp_days') }}<input v-model.number="set.days" type="number" min="1" max="365" data-testid="lv-cp-days" /><em>{{ t('ad.lv.days') }}</em></label>
            <span class="small muted">{{ t('ad.lv.cp_days_hint') }}<template v-if="country.currency"> · {{ t('ad.lv.cp_money', { c: country.currency }) }}</template></span>
            <span class="grow"></span>
            <button v-if="ref0" type="button" class="btn small" data-testid="lv-cp-ref" @click="fillRef">{{ t('ad.lv.cp_ref') }}</button>
            <button type="button" class="btn small" data-testid="lv-cp-drop" @click="drop">{{ t('ad.lv.cp_drop') }}</button>
            <p v-if="set.on && r.mode !== 'on'" class="small unsaved wide" data-testid="lv-cp-mode">{{ t('ad.lv.cp_mode') }}</p>
          </div>
          <div class="scroll">
            <table class="tbl" data-testid="lv-cp-table">
              <thead>
                <tr><th rowspan="2"></th><th colspan="2">{{ t('ad.lv.cp_h_up') }}</th><th colspan="2">{{ t('ad.lv.cp_h_month') }}</th></tr>
                <tr><th>{{ t('ad.lv.cp_value') }}</th><th>{{ t('ad.lv.cp_min') }}</th><th>{{ t('ad.lv.cp_value') }}</th><th>{{ t('ad.lv.cp_min') }}</th></tr>
              </thead>
              <tbody>
                <tr v-for="(l, i) in r.levels" :key="i" :data-n="i + 1">
                  <td><span class="lvb" :style="{ background: l.color }">Lv{{ i + 1 }}</span></td>
                  <template v-if="i === 0"><td class="muted">—</td><td class="muted">—</td><td class="muted">—</td><td class="muted">—</td></template>
                  <template v-else>
                    <template v-for="k in (['up', 'month'] as const)" :key="k">
                      <td><input type="number" min="0" step="0.01" :class="{ bad: bad(set[k][i]) }" :value="shown(set[k][i].value)" :data-testid="`lv-cp-${k}-${i + 1}`"
                        :aria-label="`Lv${i + 1} ${t('ad.lv.cp_h_' + k)} ${t('ad.lv.cp_value')}`" @input="typed(set[k][i], 'value', $event)" /></td>
                      <td><input type="number" min="0" step="0.01" :class="{ bad: bad(set[k][i]) }" :value="shown(set[k][i].min)" :data-testid="`lv-cp-${k}-min-${i + 1}`"
                        :aria-label="`Lv${i + 1} ${t('ad.lv.cp_h_' + k)} ${t('ad.lv.cp_min')}`" @input="typed(set[k][i], 'min', $event)" />
                        <small v-if="set[k][i].value > 0 && country.currency && !bad(set[k][i])" class="muted" :data-testid="`lv-cp-${k}-text-${i + 1}`">{{ couponTitle({ kind: 'platform_free', value: set[k][i].value, threshold: set[k][i].min }, country.currency) }}</small></td>
                    </template>
                  </template>
                </tr>
              </tbody>
            </table>
          </div>
          <p class="note small">{{ t('ad.lv.cp_fill_hint') }}</p>
        </template>
      </template>
    </template>
  </div>
</template>
