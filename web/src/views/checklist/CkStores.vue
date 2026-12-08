<script setup lang="ts">
// "全部门店" (docs/CHECKLIST_DESIGN.md §9.5, mockup 11 right): today in every
// store where the person sees the checklists, a row a store; a row opens
// that store's "today".
import { onMounted, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { session, setBranch } from '../../session'
import { ckError, type CkStoreRow } from '../../checklist'
import './strings3'

const rows = ref<CkStoreRow[] | null>(null)
const error = ref('')
onMounted(async () => {
  try { rows.value = (await get<{ stores: CkStoreRow[] }>('/merchant/checklists/stores')).stores } catch (e) { error.value = ckError(e) }
})
function openStore(r: CkStoreRow) {
  if (r.id === session.branchId) return void emit('here')
  setBranch(r.id)
  location.assign('/merchant/checklists')
}
const emit = defineEmits<{ here: [] }>()
const rateClass = (v: number | null) => v === null ? '' : v >= 95 ? 'ok' : v >= 80 ? 'warn' : 'bad'
</script>

<template>
  <section class="ox-panel flush" data-testid="ck-stores">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-scroll">
      <table class="data">
        <thead><tr><th>{{ t('dk.st2.store') }}</th><th class="num">{{ t('dk.st2.rate') }}</th><th class="num">{{ t('dk.st2.done') }}</th>
          <th class="num">{{ t('dk.st.late') }}</th><th class="num">{{ t('dk.st.missed') }}</th><th class="num">{{ t('dk.st.abnormal') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="r in rows ?? []" :key="r.id" class="srow" :data-store="r.name" @click="openStore(r)">
            <td><b>{{ r.name }}</b><span v-if="r.id === session.branchId" class="small muted"> · {{ t('dk.st2.this') }}</span>
              <div v-if="r.day_off" class="small muted">{{ t('dk.st2.day_off') }}</div><div v-else-if="!r.any" class="small muted">{{ t('dk.st2.none') }}</div></td>
            <td class="num"><b class="rate" :class="rateClass(r.rate)">{{ r.rate === null ? '—' : r.rate + '%' }}</b></td>
            <td class="num">{{ r.counts.done }}/{{ r.counts.total - r.counts.skipped }}</td>
            <td class="num" :class="{ bad: r.counts.overdue }">{{ r.counts.overdue || '' }}</td>
            <td class="num" :class="{ bad: r.counts.missed }">{{ r.counts.missed || '' }}</td>
            <td class="num">{{ r.counts.abnormal || '' }}<span v-if="r.counts.unseen" class="small warn"> · {{ t('dk.k.unseen', { n: r.counts.unseen }) }}</span></td>
            <td class="right"><span class="op">{{ t('dk.st2.open') }} ›</span></td>
          </tr>
          <tr v-if="rows && !rows.length"><td colspan="7" class="ox-empty">{{ t('dk.st2.empty') }}</td></tr>
        </tbody>
      </table>
    </div>
    <p class="small muted foot">{{ t('dk.st2.hint') }}</p>
  </section>
</template>

<style scoped>
.srow { cursor: pointer; }
.srow:hover td { background: #fff6ec; }
.rate.ok { color: #2f7a2a; } .rate.warn { color: #a15c07; } .rate.bad { color: #b42318; }
td.bad { color: #b42318; font-weight: 700; }
.small.warn { color: #a15c07; }
.op { color: var(--brand); font-weight: 600; }
.foot { margin: 0; padding: 8px 14px 12px; }
</style>
