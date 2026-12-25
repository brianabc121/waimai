<script setup lang="ts">
// The months of the merchant's fee book (docs/PLATFORM_FEE_DESIGN.md §4.5):
// what it opened with, what was charged, given back, paid, set against
// coupon statements, taken off and corrected, and what it closed with. For
// checking: every number is the server's, from the book (FW10).
import { onMounted, ref } from 'vue'
import { get } from '../api'
import { type FeeStatement, feeSourceName, signedMoney } from '../fees'
import { money, t } from '../i18n'
import { session } from '../session'

// path: where the months are read; the store's own when not given (the platform gives a merchant's)
const props = defineProps<{ currency: string; path?: string }>()
const list = ref<FeeStatement[] | null>(null), error = ref('')
const signed = (v: number, cur: string) => signedMoney(v, cur, money)
// what took off what is owed is written with a minus; nothing with a dash
const off = (v: number, cur: string) => v ? signed(-v, cur) : '—'
// not read is not "no statements yet": it says so and can be tried again
async function load() {
  error.value = ''
  try {
    const path = props.path ?? `/merchant/branches/${session.branchId!}/fees/statements`
    list.value = (await get<{ statements: FeeStatement[] }>(`${path}?currency=${props.currency}`)).statements
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
</script>

<template>
  <div>
    <p class="muted small" style="margin:0 0 8px">{{ t('fw.st.hint') }}</p>
    <div v-if="error" class="banner bad row" style="gap:10px;align-items:center" data-testid="fee-statements-failed"><span class="grow">{{ error }}</span>
      <button type="button" class="btn small" data-testid="fee-statements-retry" @click="load">{{ t('retry') }}</button></div>
    <div class="ox-scroll">
      <table class="data" data-testid="fee-statements">
        <thead><tr><th>{{ t('fw.st.c.month') }}</th><th class="r">{{ t('fw.st.c.opening') }}</th><th class="r">{{ t('fw.st.c.charged') }}</th><th class="r">{{ t('fw.st.c.returned') }}</th>
          <th class="r">{{ t('fw.st.c.paid') }}</th><th class="r">{{ t('fw.st.c.offset') }}</th><th class="r">{{ t('fw.st.c.waived') }}</th><th class="r">{{ t('fw.st.c.adjusted') }}</th>
          <th class="r">{{ t('fw.st.c.closing') }}</th></tr></thead>
        <tbody>
          <tr v-for="s in list ?? []" :key="s.month" data-testid="fee-statement" :data-month="s.month">
            <td><b>{{ s.month }}</b><div v-if="s.open" class="small muted">{{ t('fw.st.open') }}</div></td>
            <td class="r">{{ signed(s.opening, s.currency) }}</td>
            <td class="r">{{ money(s.charged, s.currency) }}
              <div v-for="m in s.sources" :key="m.source" class="small muted">{{ t('fw.month_src', { s: feeSourceName(m.source), n: m.orders, v: money(m.fee, s.currency) }) }}</div></td>
            <td class="r">{{ off(s.returned, s.currency) }}</td>
            <td class="r">{{ off(s.paid, s.currency) }}</td>
            <td class="r">{{ off(s.offset, s.currency) }}</td>
            <td class="r">{{ off(s.waived, s.currency) }}</td>
            <td class="r">{{ s.adjusted ? signed(s.adjusted, s.currency) : '—' }}</td>
            <td class="r"><b>{{ signed(s.closing, s.currency) }}</b></td>
          </tr>
          <tr v-if="list && !list.length"><td colspan="9" class="ox-empty">{{ t('fw.st.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
td { vertical-align: top; }
</style>
