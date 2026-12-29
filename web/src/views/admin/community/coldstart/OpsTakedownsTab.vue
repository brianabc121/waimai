<script setup lang="ts">
// 冷启动 › 删除请求 (docs/OPS_API_DESIGN.md YY92): what people asked to be
// taken down of what the accounts wrote — their information or their work.
// Each waits first in the community's queue; deciding the case emails them.
import '../../opsAdmin'
import { onMounted, ref, watch } from 'vue'
import { get } from '../../../../api'
import { t } from '../../../../i18n'
import { opsAccountName, type OpsTakedown } from '../../opsAdmin'
import { fmtDateTime } from '../../util'

const list = ref<OpsTakedown[]>([]), which = ref<'open' | 'done'>('open'), error = ref('')
let asked = 0
async function load() {
  const n = ++asked
  try {
    const l = (await get<{ takedowns: OpsTakedown[] }>('/admin/ops/takedowns?status=' + which.value)).takedowns
    if (n === asked) { list.value = l; error.value = '' } // else the other list was picked meanwhile
  } catch (e) { if (n === asked) error.value = (e as Error).message }
}
watch(which, () => { void load() })
onMounted(load)
const tone = (s: string) => ({ open: 'warn', removed: 'ok', rejected: '' }[s] ?? '')
const where = (x: OpsTakedown) => x.kind === 'post' ? '/p/' + x.target_id : ''
</script>

<template>
  <div class="otd" data-testid="ocs-takedowns">
    <p class="small muted">{{ t('ad.ops.t.hint') }}</p>
    <div class="row"><div class="tabs">
      <button v-for="w in (['open', 'done'] as const)" :key="w" type="button" :class="{ on: which === w }" :data-which="w" @click="which = w">{{ t('ad.ops.t.' + w) }}</button></div>
      <span class="grow"></span>
      <router-link :to="{ path: '/admin/community', query: { source: 'ops_takedown' } }" class="btn small">{{ t('ad.ops.t.go') }} ›</router-link></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <table class="data" data-testid="ocs-takedown-list">
        <thead><tr><th>{{ t('ad.ops.t.what') }}</th><th>{{ t('ad.ops.a.account') }}</th><th>{{ t('ad.ops.t.reason') }}</th><th>{{ t('ad.ops.t.body') }}</th>
          <th>{{ t('ad.ops.t.email') }}</th><th>{{ t('ad.ops.t.when') }}</th><th>{{ t('ad.ops.t.state') }}</th></tr></thead>
        <tbody>
          <tr v-for="x in list" :key="x.id" :data-takedown="x.id">
            <td class="small"><a v-if="where(x)" :href="where(x)" target="_blank" rel="noopener">{{ t('ad.ops.t.k.' + x.kind, { id: x.target_id }) }}</a>
              <template v-else>{{ t('ad.ops.t.k.' + x.kind, { id: x.target_id }) }}</template></td>
            <td class="small">{{ opsAccountName(x.account_id, x.account) }}</td>
            <td class="small">{{ t('ad.ops.t.r.' + x.reason) }}</td>
            <td class="body small">{{ x.body }}</td>
            <td class="small mono">{{ x.email }}</td>
            <td class="small">{{ fmtDateTime(x.created_at) }}<div v-if="x.overdue" class="tag bad">{{ t('ad.ops.t.overdue') }}</div></td>
            <td><span class="tag" :class="tone(x.status)" data-testid="ocs-t-state">{{ t('ad.ops.t.st.' + x.status) }}</span>
              <div v-if="x.status === 'open' && x.case_id" class="small">
                <router-link :to="{ path: '/admin/community', query: { case: String(x.case_id) } }">{{ t('ad.ops.t.go') }} ›</router-link></div>
              <div v-else-if="x.handled_at" class="muted small">{{ fmtDateTime(x.handled_at) }}</div></td>
          </tr>
          <tr v-if="!list.length"><td colspan="7" class="muted">{{ t('ad.ops.t.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.otd { display: grid; gap: 10px; }
.otd p { margin: 0; }
.row { display: flex; gap: 8px; align-items: center; }
.body { max-width: 360px; white-space: pre-line; overflow-wrap: anywhere; }
</style>
