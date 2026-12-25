<script setup lang="ts">
// The currencies under the big card (HL5): the majors, the neighbours (in
// China, the money of the countries with the marketplace, HL12), or the
// customer's own list (HL14); each row "1 美元 = 64.17 比索" with the
// month's line and the change. A row opens its pair.
import { computed } from 'vue'
import { t } from '../../i18n'
import { ccyName, changeClass, changeText, flag, pairPath, sig, unitText, yearDay, type RateBoard, type RateRow } from '../../rates'
import RateSpark from './RateSpark.vue'

const props = defineProps<{ board: RateBoard; on?: string }>()
defineEmits<{ edit: [] }>()
const groups = computed(() => {
  const out: { key: string; title: string; rows: RateRow[] }[] = []
  for (const r of props.board.rows) {
    const g = r.group ?? ''
    let last = out[out.length - 1]
    if (!last || last.key !== g) {
      const title = g === 'major' ? t('xr.majors') : g === 'near' ? t(props.board.local === 'CNY' ? 'xr.overseas' : 'xr.near') : t('xr.mine')
      last = { key: g, title, rows: [] }
      out.push(last)
    }
    last.rows.push(r)
  }
  return out
})
const title = computed(() => groups.value[0]?.title ?? t('xr.majors'))
</script>

<template>
  <div class="xr-sech">{{ title }} <small>{{ t('xr.tap_row') }}</small>
    <button class="xr-link r" data-testid="rate-edit" @click="$emit('edit')">
      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4L19 9l-4-4L4 16zM14 6l4 4" /></svg>{{ t('xr.edit') }}</button>
  </div>
  <div class="xr-list" data-testid="rate-list">
    <template v-for="(g, gi) in groups" :key="g.key">
      <div v-if="gi > 0" class="xr-grp">{{ g.title }}</div>
      <router-link v-for="r in g.rows" :key="r.base" :to="pairPath(r.base, r.quote)" class="xr-row" :class="{ old: r.stale, on: on === r.base + '-' + r.quote }" :data-testid="'rate-row-' + r.base">
        <span class="fl" aria-hidden="true">{{ flag(r.base) }}</span>
        <span class="nm">{{ ccyName(r.base) }} <small>{{ r.base }}</small></span>
        <span class="rt">{{ unitText(r.unit) }} {{ ccyName(r.base) }} = <b>{{ sig(r.v * r.unit, 4) }}</b> {{ ccyName(r.quote) }}<template v-if="r.stale"> · {{ t('xr.stale', { day: yearDay(r.day) }) }}</template></span>
        <span class="sp" :class="changeClass(r.change)"><RateSpark :values="r.spark" /></span>
        <span class="cg xr-chg" :class="changeClass(r.change)">{{ changeText(r.change) }}</span>
      </router-link>
    </template>
    <div v-if="!board.rows.length" class="xr-empty">{{ t('xr.no_data') }}</div>
  </div>
</template>
