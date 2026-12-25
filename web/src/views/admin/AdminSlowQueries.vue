<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { fmtDate, fmtDateTime, qs } from './util'

// What the database spends its time on (docs/PERFORMANCE_DESIGN.md P5).
interface SlowQuery { query: string; calls: number; mean_ms: number; max_ms: number; total_ms: number; share: number; rows: number; compile_ms: number }
interface SlowQueries { on: boolean; jit: boolean; since: string | null; items: SlowQuery[] }

const lists = ['total', 'mean', 'compile'] as const
const by = ref<typeof lists[number]>('total')
const data = ref<SlowQueries | null>(null)
const open = ref<string>('')
const error = ref('')

async function load() {
  try { data.value = await get<SlowQueries>('/admin/slow-queries' + qs({ by: by.value })); error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
function pick(b: typeof lists[number]) { by.value = b; open.value = ''; void load() }

// "0.4 ms", "12 ms", "3.2 s", "1.5 h": what is read at a glance
function took(ms: number): string {
  if (ms < 10) return ms.toFixed(1) + ' ms'
  if (ms < 1000) return Math.round(ms) + ' ms'
  if (ms < 60000) return (ms / 1000).toFixed(1) + ' s'
  if (ms < 3600000) return (ms / 60000).toFixed(1) + ' min'
  return (ms / 3600000).toFixed(1) + ' h'
}
const number = (n: number) => n.toLocaleString('en-US', { maximumFractionDigits: n < 10 ? 1 : 0 })
</script>

<template>
  <div class="adm-page">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <p class="small muted">{{ t('ad.sq.intro') }}</p>
    <template v-if="data">
      <div v-if="!data.jit" class="banner" data-testid="sq-jit">{{ t('ad.sq.jit') }}</div>
      <div v-if="!data.on" class="banner" data-testid="sq-off">{{ t('ad.sq.off') }}</div>
      <div v-else class="card flush">
        <div class="head">
          <div class="tabs">
            <button v-for="b in lists" :key="b" :class="{ on: by === b }" :data-by="b" @click="pick(b)">{{ t('ad.sq.by_' + b) }}</button>
          </div>
          <span v-if="data.since" class="small muted">{{ t('ad.sq.since', { time: fmtDate(data.since) + ' ' + fmtDateTime(data.since).slice(6) }) }}</span>
        </div>
        <p v-if="by === 'compile'" class="small muted note">{{ t('ad.sq.compile_note') }}</p>
        <table class="data">
          <thead><tr><th>{{ t('ad.sq.query') }}</th><th class="right">{{ t('ad.sq.share') }}</th><th class="right">{{ t('ad.sq.total') }}</th><th class="right">{{ t('ad.sq.calls') }}</th>
            <th class="right">{{ t('ad.sq.mean') }}</th><th class="right">{{ t('ad.sq.compile') }}</th><th class="right">{{ t('ad.sq.max') }}</th><th class="right">{{ t('ad.sq.rows') }}</th></tr></thead>
          <tbody>
            <tr v-for="q in data.items" :key="q.query" data-testid="sq-row">
              <td><button class="sq" :class="{ whole: open === q.query }" :aria-expanded="open === q.query" @click="open = open === q.query ? '' : q.query">{{ q.query }}</button></td>
              <td class="right num">{{ (q.share * 100).toFixed(1) }}%</td>
              <td class="right num">{{ took(q.total_ms) }}</td>
              <td class="right num">{{ number(q.calls) }}</td>
              <td class="right num">{{ took(q.mean_ms) }}</td>
              <td class="right num">{{ q.compile_ms ? took(q.compile_ms) : '–' }}</td>
              <td class="right num">{{ took(q.max_ms) }}</td>
              <td class="right num">{{ number(q.rows) }}</td>
            </tr>
            <tr v-if="!data.items.length"><td colspan="8" class="muted">{{ t(by === 'compile' ? 'ad.sq.nocompile' : 'ad.empty') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>

<style scoped>
td.right { text-align: end; white-space: nowrap; }
.note { margin: 10px 16px; }
/* two lines of the query; a click shows it all */
.sq { all: unset; cursor: pointer; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; max-width: 640px; font: 12px/1.5 ui-monospace, monospace; overflow-wrap: anywhere; }
.sq.whole { display: block; }
.sq:focus-visible { outline: 2px solid currentColor; outline-offset: 2px; }
</style>
