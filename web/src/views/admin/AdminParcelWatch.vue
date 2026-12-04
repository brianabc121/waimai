<script setup lang="ts">
// 集运巡检 (docs/PARCEL_DESIGN.md §6.3, §18): the platform watching its
// parcel stores. For each: what customers hold there (the risk of a store
// that runs away with prepaid money), parcels kept long, claims, asks and
// paid returns nobody answers, the lost share of 90 days, and the lines
// much slower than they promise, which the platform can take off sale.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import type { ParcelWatchRow, WatchLine } from '../../parcel'

const rows = ref<ParcelWatchRow[]>([]), error = ref(''), busy = ref(false), flagged = ref(true)
async function load() {
  try { rows.value = (await get<{ stores: ParcelWatchRow[] }>('/admin/parcel-watch')).stores; error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
const shown = computed(() => rows.value.filter(r => !flagged.value || r.flags.length))
async function stop(l: WatchLine) {
  const reason = prompt(t('ad.jw.stop_reason'), '')
  if (!reason?.trim()) return
  busy.value = true; error.value = ''
  try { await post(`/admin/parcel-lines/${l.id}/stop`, { reason: reason.trim() }); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
</script>

<template>
  <div class="stack" data-testid="admin-parcel-watch">
    <h2>{{ t('ad.jw.nav') }}</h2>
    <p class="muted small">{{ t('ad.jw.sub') }}</p>
    <label class="check"><input v-model="flagged" type="checkbox" data-testid="jw-flagged" />{{ t('ad.jw.only_flagged') }}</label>
    <div v-if="error" class="banner bad" @click="error = ''">{{ error }}</div>
    <div class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('ad.jw.store') }}</th><th class="right">{{ t('ad.jw.balances') }}</th><th>{{ t('ad.jw.stored') }}</th><th>{{ t('ad.jw.waiting') }}</th><th>{{ t('ad.jw.lost') }}</th><th>{{ t('ad.jw.slow') }}</th></tr></thead>
        <tbody>
          <tr v-for="r in shown" :key="r.branch_id" data-testid="jw-row" :data-name="r.name">
            <td><b>{{ r.name }}</b> <span class="muted small">{{ r.country }}</span>
              <div class="small"><span class="pill" :class="r.checked ? 'ok' : 'warn'">{{ t(r.checked ? 'ad.jw.checked' : 'ad.jw.unchecked') }}</span></div>
              <div v-if="r.flags.length" class="flags"><span v-for="f in r.flags" :key="f" class="pill bad" :data-flag="f">{{ t('ad.jw.f.' + f) }}</span></div>
              <div v-if="r.noted" class="muted small">{{ t('ad.jw.noted', { time: whenText(r.noted) }) }}</div></td>
            <td class="right">{{ money(r.balances, r.currency) }}</td>
            <td>{{ r.stored }}<div v-if="r.long_stored" class="small" :class="{ red: r.flags.includes('long') }">{{ t('ad.jw.long', { n: r.long_stored }) }}</div></td>
            <td class="small">
              <div v-if="r.problems">{{ t('ad.jw.problems', { n: r.problems }) }}</div>
              <div v-if="r.stale_claims" class="red">{{ t('ad.jw.stale_claims', { n: r.stale_claims }) }}</div>
              <div v-if="r.stale_asks" class="red">{{ t('ad.jw.stale_asks', { n: r.stale_asks }) }}</div>
              <div v-if="r.stale_returns" class="red">{{ t('ad.jw.stale_returns', { n: r.stale_returns }) }}</div>
            </td>
            <td class="small" :class="{ red: r.flags.includes('lost') }">{{ t('ad.jw.lost_of', { lost: r.lost, shipped: r.shipped }) }}</td>
            <td class="small">
              <div v-for="l in r.slow_lines" :key="l.id" class="line" data-testid="jw-slow">
                <span>{{ t('ad.jw.slow_line', { name: l.name, days: l.days_max, median: Math.round(l.median * 10) / 10, pct: l.on_time }) }}</span>
                <button v-if="l.active" class="btn small" :disabled="busy" data-testid="jw-stop" @click="stop(l)">{{ t('ad.jw.stop') }}</button>
                <span v-else class="muted">{{ t('ad.jw.stopped') }}</span>
              </div>
            </td>
          </tr>
          <tr v-if="!shown.length"><td colspan="6" class="muted">{{ t(flagged && rows.length ? 'ad.jw.none_flagged' : 'ad.jw.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.flags { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 4px; }
.line { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.red { color: var(--bad, #c0392b); }
</style>
