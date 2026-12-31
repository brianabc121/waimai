<script setup lang="ts">
// 广场子页面限流 on the API monitor (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP15):
// who read faster than the limit in the last seven days, and whether they
// are refused yet or only written down.
import { onMounted, ref } from 'vue'
import { get, put } from '../../api'
import { t } from '../../i18n'
import { count, fmtDateTime } from './util'

interface Who { customer_id?: number; name?: string; ip?: string; n: number; days: number; last_at: string }
interface Limit { block_from: string; blocking: boolean; accounts: number; addresses: number; n: number; most: Who[] }
const v = ref<Limit | null>(null), error = ref(''), busy = ref(false)
async function run(f: () => Promise<Limit>) {
  busy.value = true
  try { v.value = await f(); error.value = '' } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
onMounted(() => run(() => get<Limit>('/admin/browse-limit')))
function set(blocking: boolean) {
  if (confirm(t(blocking ? 'ad.bl.on_ask' : 'ad.bl.off_ask'))) void run(() => put<Limit>('/admin/browse-limit', { blocking }))
}
</script>

<template>
  <div class="card flush" data-testid="browse-limit">
    <div class="head"><h2>{{ t('ad.bl.title') }}</h2>
      <div v-if="v" class="row">
        <span class="tag" :class="v.blocking ? 'ok' : 'warn'" data-testid="browse-state">{{ v.blocking ? t('ad.bl.on', { at: fmtDateTime(v.block_from) }) : t('ad.bl.trial', { at: fmtDateTime(v.block_from) }) }}</span>
        <button v-if="v.blocking" type="button" class="btn small" :disabled="busy" data-testid="browse-off" @click="set(false)">{{ t('ad.bl.off_btn') }}</button>
        <button v-else type="button" class="btn small" :disabled="busy" data-testid="browse-on" @click="set(true)">{{ t('ad.bl.on_btn') }}</button>
      </div>
    </div>
    <p class="small muted bl-sub">{{ t('ad.bl.sub') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="v">
      <p class="bl-sub" data-testid="browse-sum">{{ v.n ? t('ad.bl.sum', { a: count(v.accounts), i: count(v.addresses), n: count(v.n) }) : t('ad.bl.none') }}</p>
      <table v-if="v.most.length" class="data">
        <thead><tr><th>{{ t('ad.bl.who') }}</th><th class="right">{{ t('ad.bl.n') }}</th><th class="right">{{ t('ad.bl.days') }}</th><th>{{ t('ad.bl.last') }}</th></tr></thead>
        <tbody>
          <tr v-for="w in v.most" :key="w.customer_id ?? w.ip" data-testid="browse-who">
            <td><template v-if="w.customer_id">{{ t('ad.bl.account', { id: w.customer_id }) }} {{ w.name }}</template><span v-else class="mono">{{ w.ip }}</span></td>
            <td class="right num">{{ count(w.n) }}</td>
            <td class="right num">{{ w.days }}</td>
            <td class="num">{{ fmtDateTime(w.last_at) }}</td>
          </tr>
        </tbody>
      </table>
    </template>
  </div>
</template>

<style scoped>
.bl-sub { margin: 0; padding: 10px 16px 0; }
.card > .bl-sub:last-child { padding-bottom: 12px; }
.bl-sub + .data { margin-top: 10px; }
.data td.right { text-align: end; }
</style>
