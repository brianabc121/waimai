<script setup lang="ts">
// "30 天 2 次送失败" on a customer the store sees (docs/DELIVERY_FAIL_DESIGN.md
// §4.6, mockup 06): the customer's failed deliveries on their side, by phone
// or member. Tapped, it lists them; only a hint, nothing is stopped. The
// customer never sees it.
import { ref } from 'vue'
import { get } from '../api'
import { money, reasonText, t, whenText } from '../i18n'
import { codeText } from '../deliveryFail'
import type { FailRecord } from '../types'

const props = defineProps<{ record?: FailRecord | null; orderId?: number; tz?: string }>()
const open = ref(false)
const lines = ref<FailRecord['orders'] | null>(null)
const error = ref('')

async function toggle() {
  open.value = !open.value
  if (!open.value || lines.value) return
  if (props.record?.orders) { lines.value = props.record.orders; return }
  if (!props.orderId) return
  error.value = ''
  try { lines.value = (await get<FailRecord>(`/merchant/orders/${props.orderId}/fail-record`)).orders ?? [] }
  catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <span v-if="record?.n" class="frt" data-testid="fail-record">
    <button type="button" class="tag bad frt-tag" :aria-expanded="open" @click.stop="toggle">⚠ {{ t('sb.d.record', { n: record.n }) }}</button>
    <span v-if="open" class="frt-pop" role="dialog" data-testid="fail-record-list" @click.stop>
      <b>{{ t('sb.d.record_title') }}</b>
      <span v-if="error" class="small" style="color: var(--bad)">{{ error }}</span>
      <span v-else-if="!lines" class="small muted">{{ t('loading') }}</span>
      <span v-for="l in lines ?? []" :key="l.public_no" class="frt-line small">
        <b>{{ l.public_no }}</b> · {{ whenText(l.created_at, tz) }} · {{ l.close_reason ? reasonText(l.close_reason) : codeText(l.code, l.reason) }}
        <template v-if="l.kept"> · {{ t('sb.d.record_kept', { s: money(l.kept, l.currency) }) }}</template>
        <i class="tag" :class="l.closed ? '' : 'warn'">{{ t(l.closed ? 'sb.d.record_closed' : 'sb.d.record_open') }}</i></span>
      <span class="small muted">{{ t('sb.d.record_hint') }}</span>
    </span>
  </span>
</template>

<style scoped>
.frt { position: relative; display: inline-block; }
.frt-tag { cursor: pointer; font: inherit; font-size: 12px; }
.frt-pop { position: absolute; z-index: 30; top: calc(100% + 4px); inset-inline-start: 0; width: min(320px, 80vw); display: grid; gap: 6px;
  background: #fff; border: 1px solid #f0c6c0; border-radius: 10px; padding: 10px 12px; box-shadow: 0 8px 24px rgba(0, 0, 0, .12); text-align: start; white-space: normal; }
.frt-line { display: block; line-height: 1.5; }
.frt-line .tag { font-style: normal; margin-inline-start: 4px; }
</style>
