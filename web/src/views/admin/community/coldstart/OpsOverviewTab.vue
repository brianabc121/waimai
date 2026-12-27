<script setup lang="ts">
// 冷启动 › 总览 (docs/OPS_API_DESIGN.md YY98, mockup 09): city by city, the
// real posts beside the accounts' and their share, the cap of the day, what
// real people answered, who follows, reports and blocks them, how the checks
// went; and day by day for eight weeks, of one city or of all.
import '../../opsAdmin'
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '../../../../api'
import { t } from '../../../../i18n'
import type { OpsOverview } from '../../opsAdmin'

const data = ref<OpsOverview | null>(null), city = ref(0), error = ref('')
let asked = 0
async function load() {
  const n = ++asked
  try {
    const r = await get<{ overview: OpsOverview }>('/admin/ops/overview' + (city.value ? '?plaza_id=' + city.value : ''))
    if (n === asked) { data.value = r.overview; error.value = '' }
  } catch (e) { if (n === asked) error.value = (e as Error).message }
}
watch(city, () => { void load() })
onMounted(load)

const top = computed(() => Math.max(1, ...(data.value?.days ?? []).map(d => d.real + d.ops)))
const cityName = computed(() => city.value ? data.value?.cities.find(c => c.plaza_id === city.value)?.name ?? '' : t('ad.ops.ov.all'))
const dayLabel = (d: string) => d.slice(5).replace('-', '/')
const perMille = (b: number, v: number) => v ? (b * 1000 / v).toFixed(1) : '0'
</script>

<template>
  <div class="oov" data-testid="ocs-overview">
    <p class="small muted">{{ t('ad.ops.ov.hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <table class="data" data-testid="ocs-ov-cities">
        <thead><tr><th>{{ t('ad.ops.ov.city') }}</th><th class="right">{{ t('ad.ops.ov.accounts') }}</th><th class="right">{{ t('ad.ops.ov.today') }}</th>
          <th class="right">{{ t('ad.ops.ov.week') }}</th><th class="right">{{ t('ad.ops.ov.share') }}</th><th class="right">{{ t('ad.ops.ov.replies') }}</th>
          <th class="right">{{ t('ad.ops.ov.fans') }}</th><th class="right">{{ t('ad.ops.ov.watch') }}</th><th class="right">{{ t('ad.ops.ov.checks') }}</th></tr></thead>
        <tbody>
          <tr v-for="c in data?.cities ?? []" :key="c.plaza_id" class="click" :class="{ on: city === c.plaza_id }" :data-plaza="c.name"
            @click="city = city === c.plaza_id ? 0 : c.plaza_id">
            <td><b>{{ c.name }}</b><div class="muted small">{{ t('ad.ops.ov.real_avg', { n: c.real_avg }) }}</div></td>
            <td class="right num">{{ c.accounts }}</td>
            <td class="right num" :class="{ bad: c.today > c.cap }" data-testid="ocs-ov-today">{{ c.today }} / {{ c.cap }}
              <div v-if="c.info_only" class="tag warn">{{ t('ad.ops.ov.info_only') }}</div></td>
            <td class="right num">{{ c.real_7 }} / {{ c.ops_7 }}</td>
            <td class="right num" :class="{ warnc: c.share > 50 }" data-testid="ocs-ov-share">{{ c.share }}%</td>
            <td class="right num">{{ c.replies_7 }}</td>
            <td class="right num">{{ c.followers }}</td>
            <td class="right num" :title="t('ad.ops.a.watch_tip', { r: c.reporters_7, b: c.blocks_7, v: c.viewers_7, rate: perMille(c.blocks_7, c.viewers_7) })">
              {{ c.reporters_7 }} / {{ c.blocks_7 }}<div v-if="c.watched" class="tag bad">{{ t('ad.ops.ov.watched_n', { n: c.watched }) }}</div></td>
            <td class="right num">{{ c.removed_30 }} / {{ c.checked_30 }}</td>
          </tr>
          <tr v-if="data && !data.cities.length"><td colspan="9" class="muted">{{ t('ad.ops.ov.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <p v-if="data?.cities.some(c => c.share > 50)" class="small warnc">{{ t('ad.ops.ov.share_high') }}</p>

    <div v-if="data" class="card" data-testid="ocs-ov-days">
      <div class="head"><h3>{{ t('ad.ops.ov.days') }} · {{ cityName }}</h3>
        <button v-if="city" type="button" class="btn small" @click="city = 0">{{ t('ad.ops.ov.all') }}</button></div>
      <div class="bars" role="img" :aria-label="t('ad.ops.ov.days')">
        <div v-for="d in data.days" :key="d.day" class="bar" :title="t('ad.ops.ov.day_tip', { day: d.day, r: d.real, o: d.ops })">
          <span class="r" :style="{ height: (d.real * 100 / top) + '%' }"></span><span class="o" :style="{ height: (d.ops * 100 / top) + '%' }"></span>
        </div>
      </div>
      <div class="axis"><span>{{ dayLabel(data.days[0]?.day ?? '') }}</span>
        <span class="key"><i class="r"></i>{{ t('ad.ops.ov.real') }} <i class="o"></i>{{ t('ad.ops.ov.ops') }}</span>
        <span>{{ dayLabel(data.days[data.days.length - 1]?.day ?? '') }}</span></div>
    </div>
  </div>
</template>

<style scoped>
/* table.data td says start, which a td.right loses to */
.data td.right { text-align: end; }
.oov { display: grid; gap: 12px; }
.oov p { margin: 0; }
.oov tr.on td { background: #f5f7fa; }
.oov td .tag { margin-top: 2px; }
.bad { color: var(--bad); }
.warnc { color: var(--warn, #b26a00); }
.head { display: flex; gap: 8px; align-items: center; justify-content: space-between; }
h3 { margin: 0 0 8px; font-size: 15px; }
.bars { display: grid; grid-template-columns: repeat(56, minmax(0, 1fr)); gap: 2px; height: 140px; align-items: end; border-bottom: 1px solid var(--line); }
.bar { display: flex; flex-direction: column-reverse; height: 100%; justify-content: flex-start; }
.bar span { display: block; min-height: 0; }
.r { background: #3e8f73; }
.o { background: #7b5cc4; border-radius: 2px 2px 0 0; }
.axis { display: flex; justify-content: space-between; gap: 8px; font-size: 12px; color: var(--muted); margin-top: 4px; }
.key { display: inline-flex; gap: 6px; align-items: center; }
.key i { display: inline-block; width: 10px; height: 10px; border-radius: 2px; }
</style>
